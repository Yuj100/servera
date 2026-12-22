package server

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// ---- connection pooling (ADR 0062) ------------------------------------------------------------
//
// A Postgres database can have PgBouncer beside it: a container of Servera's Postgres image that
// shares the database container's network namespace. It listens on the database's own address,
// on poolerPort, so the service's private name reaches it from every server through the address
// holder that already carries every port (ADR 0028), and it reaches the database on localhost.
// It is not part of the database's deployment: turning it on or off, or changing its size, starts
// or replaces only the pooler.

// poolerPort is where a database's pooler listens, on the database's own address.
const poolerPort = 6432

var poolingRoutes = []route{
	{Method: http.MethodPut, Path: "/services/{serviceID}/pooling", Access: accessMember, NoAsk: changesBack,
		Description: "Turns a Postgres database's connection pooler (PgBouncer) on or off. Takes effect at once; the database keeps running.",
		Request:     putPoolingRequest{}, Response: model.PoolingConfig{}, Handler: (*Server).putPooling},
}

type putPoolingRequest struct {
	serviceEnvParams
	model.PoolingConfig
}

func (s *Server) putPooling(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	var in putPoolingRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if engineOf(sv.Template) != "postgres" || sv.StandbyOf != nil {
		s.fail(w, validationError{errors.New("connection pooling is for Postgres databases")})
		return
	}
	inst, err := s.store.GetInstance(r.Context(), sv.ID, env.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	cfg := inst.Config
	if cfg.Database == nil {
		cfg.Database = &model.DatabaseConfig{}
	} else {
		d := *cfg.Database
		cfg.Database = &d
	}
	p := in.PoolingConfig
	cfg.Database.Pooling = &p
	if err := cfg.Validate(); err != nil {
		s.fail(w, validationError{err})
		return
	}
	if err := s.store.UpdateInstanceConfig(r.Context(), sv.ID, env.ID, cfg); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &sv.ProjectID, "database.pooling", "service", &sv.ID, map[string]any{"environment": env.ID, "enabled": p.Enabled, "poolSize": cfg.Database.PoolSize()})
	s.hub.PushAll(r.Context())
	writeJSON(w, http.StatusOK, p)
}

// poolerName is the pooler's container name on the node.
func poolerName(slug string, envID uuid.UUID) string {
	if len(slug) > 20 {
		slug = slug[:20]
	}
	return fmt.Sprintf("srv-pool-%s-%s", strings.Trim(slug, "-"), compactID(envID))
}

// poolerIdent is a user or database name that goes into PgBouncer's files as it is.
var poolerIdent = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,62}$`)

// poolerCommand writes PgBouncer's files from its environment, where nothing else can read them,
// and starts it. The files live in the container's private /tmp.
const poolerCommand = `umask 077 && mkdir -p /tmp/pgbouncer && ` +
	`printf '%s\n' "$PGBOUNCER_INI" > /tmp/pgbouncer/pgbouncer.ini && ` +
	`printf '%s\n' "$PGBOUNCER_USERS" > /tmp/pgbouncer/users.txt && ` +
	`unset PGBOUNCER_INI PGBOUNCER_USERS && exec pgbouncer /tmp/pgbouncer/pgbouncer.ini`

// poolerFor is the pooler beside a database container, from the database's environment: its
// superuser signs PgBouncer in and looks up everyone else (auth_query), so any role of the database
// can connect through it with its own password, and a changed password needs nothing but the
// redeploy that rotation does anyway. False when the credentials cannot be written as they are.
func (s *Server) poolerFor(workload, slug string, envID uuid.UUID, env map[string]string, db *model.DatabaseConfig) (protocol.Pooler, bool) {
	user := env["POSTGRES_USER"]
	if user == "" {
		user = "postgres"
	}
	dbname := env["POSTGRES_DB"]
	if dbname == "" {
		dbname = user
	}
	password := env["POSTGRES_PASSWORD"]
	if password == "" || !poolerIdent.MatchString(user) || !poolerIdent.MatchString(dbname) || strings.ContainsAny(password, "\n\r") {
		return protocol.Pooler{}, false
	}
	ini := strings.Join([]string{
		"[databases]",
		"* = host=127.0.0.1 port=5432",
		"[pgbouncer]",
		"listen_addr = *",
		"listen_port = " + strconv.Itoa(poolerPort),
		"unix_socket_dir =",
		"auth_type = scram-sha-256",
		"auth_file = /tmp/pgbouncer/users.txt",
		"auth_user = " + user,
		"auth_dbname = " + dbname,
		"auth_query = SELECT usename, passwd FROM pg_catalog.pg_shadow WHERE usename=$1",
		"pool_mode = transaction",
		"default_pool_size = " + strconv.Itoa(db.PoolSize()),
		"max_client_conn = 5000",
		// Prepared statements of drivers that use them (most do) work in transaction mode.
		"max_prepared_statements = 200",
		"ignore_startup_parameters = extra_float_digits",
		"server_tls_sslmode = disable",
		"log_connections = 0",
		"log_disconnections = 0",
	}, "\n")
	users := `"` + user + `" "` + strings.ReplaceAll(password, `"`, `""`) + `"`
	return protocol.Pooler{
		Name:     poolerName(slug, envID),
		Workload: workload,
		Image:    s.postgresImage(pgLatest),
		Command:  poolerCommand,
		Env:      map[string]string{"PGBOUNCER_INI": ini, "PGBOUNCER_USERS": users},
		User:     "postgres",
		MemoryMB: 256,
	}, true
}

// poolURL is a pooled database's DATABASE_POOL_URL, in references to its own variables, so a
// sealed password stays sealed.
func poolURL(slug string) string {
	return "postgresql://${{POSTGRES_USER}}:${{POSTGRES_PASSWORD}}@" + slug + ".servera.internal:" + strconv.Itoa(poolerPort) + "/${{POSTGRES_DB}}"
}
