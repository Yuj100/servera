package server

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/dbengine"
)

// A read-only query is run by a login that can only read (ADR 0119): what a query may do is the
// database's own decision, whatever the text looks like. Servera makes the login in the database with
// a random password that it keeps in memory. A database that does not know it, being new, restored or
// copied from another, gets it again when it says so. The checks of a statement before it is sent
// remain for what they say: which part of it needs Allow Writes.
//
// Valkey and Redis need no login: a command is a list of words there, and the server itself says of
// each command whether it only reads (redisReads).

// readerLogin is the login's password in one database, "" until Servera has made it.
type readerLogin struct {
	mu       sync.Mutex
	password string
}

// readerLogins are kept by database: a service in an environment.
type readerLogins struct {
	mu sync.Mutex
	of map[[2]uuid.UUID]*readerLogin
}

func (r *readerLogins) at(t *dbTarget) *readerLogin {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := [2]uuid.UUID{t.sv.ID, t.env.ID}
	if r.of[key] == nil {
		if r.of == nil {
			r.of = map[[2]uuid.UUID]*readerLogin{}
		}
		r.of[key] = &readerLogin{}
	}
	return r.of[key]
}

// get is the password, from create when there is none yet or the database refused the one it was.
func (l *readerLogin) get(refused string, create func(password string) error) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.password == "" || l.password == refused {
		// A letter of each case, a digit and a sign: what a password policy may ask for.
		password := "Rd1-" + hex.EncodeToString(randomBytes(24))
		if err := create(password); err != nil {
			return "", err
		}
		l.password = password
	}
	return l.password, nil
}

// asReader runs a query as the login that can only read.
func (s *Server) asReader(ctx context.Context, t *dbTarget, run func(*dbTarget) error) error {
	home, tries := t, 1
	create := func(password string) error { return s.createReader(ctx, home, password) }
	first := create
	if t.sv.StandbyOf != nil {
		// A standby has the logins of its database, a moment later. It is asked first: its database may
		// be the one that is down.
		var err error
		if home, err = s.primaryOf(ctx, t); err != nil {
			return err
		}
		first, tries = func(string) error { return nil }, 10
	}
	login := s.readers.at(home)
	as := *t
	var err error
	if as.reader, err = login.get("", first); err != nil {
		return err
	}
	for try := 0; ; try++ {
		if err = run(&as); try == tries || !readerUnknown(err) {
			return err
		}
		if try == 0 {
			if as.reader, err = login.get(as.reader, create); err != nil {
				return err
			}
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// primaryOf is the database a standby follows.
func (s *Server) primaryOf(ctx context.Context, t *dbTarget) (*dbTarget, error) {
	sv, err := s.store.GetService(ctx, *t.sv.StandbyOf)
	if err != nil {
		return nil, err
	}
	p := &dbTarget{sv: sv, env: t.env, engine: t.engine}
	if dep, err := s.store.ActiveDeployment(ctx, sv.ID, t.env.ID); err == nil {
		p.dep = dep
	}
	return p, nil
}

// createReader makes the login, or gives the one that is there this password and these rights.
func (s *Server) createReader(ctx context.Context, t *dbTarget, password string) error {
	if t.dep.NodeID == nil || t.dep.Status != StatusActive {
		return conflictError{fmt.Errorf("%s is not running: read-only queries need a login that is made there", t.sv.Name)}
	}
	var err error
	switch t.engine {
	case dbengine.Postgres:
		_, _, err = s.pgRun(ctx, t, pgReader(password), 15*time.Second)
	case dbengine.MySQL:
		_, _, err = s.myRun(ctx, t, myReader(password), 15*time.Second)
	case dbengine.Mongo:
		var done any
		_, err = s.mongoRun(ctx, t, "admin", mongoReader(password), 15*time.Second, &done)
	}
	if err != nil {
		return validationError{fmt.Errorf("the login for read-only queries (%s) could not be made: %w", dbengine.Reader, err)}
	}
	return nil
}

// readerUnknown is whether the database did not let the login in, as opposed to refusing its query.
func readerUnknown(err error) bool {
	if err == nil {
		return false
	}
	if me, ok := asMyError(err); ok && me.Line == 0 {
		switch me.Code {
		case 1044, 1045, 1698, 1524: // no right to the database, a wrong password, or an old way of proving it
			return true
		}
	}
	said := err.Error()
	return strings.HasPrefix(said, "psql: error: connection to server") &&
		(strings.Contains(said, `"`+dbengine.Reader+`"`) || strings.Contains(said, "permission denied for database")) ||
		strings.Contains(said, "Authentication failed")
}

// pgReader has every right to read tables and statistics and no other. Row-level security is for
// whoever connects from an app: a query would leave rows out without a word. It may not read the
// settings that PostgreSQL shows only a superuser: a standby's hold the password of replication.
// The password stays out of PostgreSQL's log and statistics, where the service's members would read it.
func pgReader(password string) string {
	name := pgIdent(dbengine.Reader)
	return `set log_statement = 'none';
set log_min_duration_statement = -1;
set log_min_error_statement = 'panic';
set pg_stat_statements.track_utility = off;
set synchronous_commit = local;
begin read write;
do $$ begin
  if not exists (select from pg_roles where rolname = ` + pgLit(dbengine.Reader) + `) then create role ` + name + `; end if;
end $$;
alter role ` + name + ` with login nosuperuser nocreatedb nocreaterole noreplication inherit bypassrls password ` + pgLit(password) + `;
grant pg_read_all_data, pg_read_all_stats, pg_stat_scan_tables to ` + name + `;
select format('grant connect on database %I to ` + name + `', current_database())
  where not has_database_privilege(` + pgLit(dbengine.Reader) + `, current_database(), 'connect') \gexec
commit;
`
}

// myReader may read every database, the views of sys with the functions they are made of, and what
// SHOW says of the server. It may not call the functions of a database: they run with the rights of
// who made them, mostly root. It is let in from the container only, and stays out of the binary log.
func myReader(password string) string {
	b := strings.Builder{}
	b.WriteString("SET SESSION sql_log_bin = 0;\n")
	for _, host := range []string{"127.0.0.1", "localhost"} { // what a server calls 127.0.0.1 depends on its settings
		who := "'" + dbengine.Reader + "'@'" + host + "'"
		b.WriteString("CREATE USER IF NOT EXISTS " + who + " IDENTIFIED BY '" + password + "';\n" +
			"ALTER USER " + who + " IDENTIFIED BY '" + password + "' PASSWORD EXPIRE NEVER;\n" +
			"REVOKE ALL PRIVILEGES, GRANT OPTION FROM " + who + ";\n" +
			"GRANT SELECT, SHOW VIEW, SHOW DATABASES, PROCESS, REPLICATION CLIENT ON *.* TO " + who + ";\n" +
			"GRANT EXECUTE ON sys.* TO " + who + ";\n")
	}
	return b.String()
}

// mongoReader may read every database, and what MongoDB says of itself (serverStatus, $currentOp).
func mongoReader(password string) string {
	return `const admin = db.getSiblingDB("admin"), name = ` + jsLit(dbengine.Reader) + `;
const login = { pwd: ` + jsLit(password) + `, roles: ["readAnyDatabase", "clusterMonitor"] };
try { admin.updateUser(name, login); } catch (e) {
  if (e.codeName !== "UserNotFound") throw e;
  admin.createUser({ user: name, ...login });
}
({ ok: 1 })`
}

var (
	pgRightMissing = regexp.MustCompile(`(?m)^(permission denied|must be (superuser|owner|a member))`)
	functionDenied = regexp.MustCompile(`(?m)^(?:permission denied for function (\S+)$|execute command denied to user .* for routine '([^']+)')`)
)

// readerRefused adds to a refusal for want of rights what to do about it.
func readerRefused(err error) error {
	var ve validationError
	if !errors.As(err, &ve) {
		return err
	}
	said := ve.Error()
	missing := pgRightMissing.MatchString(said)
	if me, ok := asMyError(err); ok {
		switch me.Code {
		case 1044, 1045, 1142, 1143, 1227, 1370:
			missing = true
		}
	}
	if strings.HasPrefix(said, "not authorized on ") { // MongoDB, which repeats the whole command
		missing, said = true, strings.SplitN(said, " to execute command", 2)[0]
	}
	if m := functionDenied.FindStringSubmatch(said); m != nil {
		return validationError{fmt.Errorf("the function %s cannot run read-only: turn on Allow Writes to run it", m[1]+m[2])}
	}
	if !missing {
		return err
	}
	return validationError{errors.New(said + "\nThis query does more than read data: turn on Allow Writes to run it.")}
}
