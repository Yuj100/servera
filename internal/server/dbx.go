package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/words"
)

// The database browser (ADR 0026): Data, Query and Health for a database service, run inside its
// running container through the agent (exec_capture), so no port is opened and no client is
// installed. Queries are read-only unless the request says otherwise, time out, and their output
// is capped.

// dbTarget is a running database service in one environment.
type dbTarget struct {
	sv     Service
	env    Environment
	dep    Deployment
	engine string // postgres | redis | mysql (MySQL and MariaDB) | mongo
}

const errNoBrowser = "the database browser supports Postgres, MySQL, MariaDB, MongoDB and Redis (Valkey)"

var errDBNotRunning = conflictError{errors.New("the database is not running: start it to browse its data")}

// dbTarget loads the service and its running deployment; min is the role the request needs.
func (s *Server) dbTarget(r *http.Request, min string) (*dbTarget, error) {
	sv, env, err := s.serviceCtx(r, min, true)
	if err != nil {
		return nil, err
	}
	engine := engineOf(sv.Template)
	if sv.Kind != "database" || engine == "" {
		return nil, validationError{errors.New(errNoBrowser)}
	}
	dep, err := s.store.ActiveDeployment(r.Context(), sv.ID, env.ID)
	if err != nil || dep.NodeID == nil || dep.Status != StatusActive {
		return nil, errDBNotRunning
	}
	return &dbTarget{sv: sv, env: *env, dep: dep, engine: engine}, nil
}

// dbExec runs a command in the database's container and returns what it printed.
func (s *Server) dbExec(ctx context.Context, t *dbTarget, cmd []string, env map[string]string, stdin string, timeout time.Duration) (*protocol.ExecCaptureResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res := &protocol.ExecCaptureResult{}
	err := s.hub.RequestOK(ctx, *t.dep.NodeID, protocol.RequestExecCapture, protocol.ExecCaptureRequest{
		Container: workloadName(t.sv.Slug, t.dep.ID, 0), Cmd: cmd, Env: env, Stdin: stdin,
	}, nil, res)
	if err != nil {
		if strings.Contains(err.Error(), "unknown request kind") {
			return nil, conflictError{errors.New("this server's agent is older than the database browser: update Servera on it")}
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, conflictError{fmt.Errorf("the database did not answer within %s", timeout)}
		}
		return nil, err
	}
	return res, nil
}

// splitSQL splits a script into statements at semicolons outside quotes, dollar quotes and
// comments. Empty statements are dropped.
func splitSQL(sql string) []string {
	out, _, _ := scanSQL(sql)
	return out
}

// scanSQL splits sql into statements as splitSQL does, and also says whether a backslash stands
// outside every quote and comment, where psql would read it as one of its own commands (\! runs
// a shell command), and where a quote or comment begins that is never closed (-1 when none is): what
// follows it in a script would become part of it.
func scanSQL(sql string) (out []string, meta bool, open int) {
	start, open := 0, -1
	flush := func(end int) {
		if st := strings.TrimSpace(sql[start:end]); st != "" && !onlyComments(st) {
			out = append(out, st)
		}
		start = end + 1
	}
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		switch {
		case c == '\\':
			meta = true
		case c == '\'' || c == '"':
			// E'…' strings take backslash escapes (E'it\'s').
			escapes := c == '\'' && i > 0 && (sql[i-1] == 'E' || sql[i-1] == 'e') &&
				(i == 1 || !isIdentChar(sql[i-2]))
			from := i
			for i++; i < len(sql); i++ {
				if escapes && sql[i] == '\\' {
					i++
					continue
				}
				if sql[i] == c {
					if i+1 < len(sql) && sql[i+1] == c { // doubled quote
						i++
						continue
					}
					break
				}
			}
			if i >= len(sql) {
				open = from
			}
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			end, closed := skipBlockComment(sql, i)
			if !closed {
				open = i
			}
			i = end - 1
		case c == '$':
			// $tag$ … $tag$
			j := i + 1
			for j < len(sql) && (sql[j] == '_' || sql[j] >= 'a' && sql[j] <= 'z' || sql[j] >= 'A' && sql[j] <= 'Z' || sql[j] >= '0' && sql[j] <= '9') {
				j++
			}
			if j < len(sql) && sql[j] == '$' && (j == i+1 || !(sql[i+1] >= '0' && sql[i+1] <= '9')) {
				tag := sql[i : j+1]
				end := strings.Index(sql[j+1:], tag)
				if end < 0 {
					open = i
					i = len(sql)
				} else {
					i = j + 1 + end + len(tag) - 1
				}
			}
		case c == ';':
			flush(i)
		}
	}
	if start < len(sql) {
		flush(len(sql))
	}
	return out, meta, open
}

// neverClosed says which quote or comment of a script is still open at its end.
func neverClosed(sql string, at int) error {
	what, part := "quote", strings.Join(strings.Fields(sql[at:]), " ")
	if strings.HasPrefix(part, "/*") {
		what = "comment"
	}
	return validationError{fmt.Errorf("the %s that begins at %s is never closed", what, words.Cut(part, 30))}
}

// ended closes a statement of a script. After a comment that runs to the end of its last line the
// semicolon stands on the next: in the comment, it would leave the statement open for what follows.
func ended(st string) string {
	if last := st[strings.LastIndexByte(st, '\n')+1:]; strings.Contains(last, "--") || strings.Contains(last, "#") {
		return st + "\n;\n"
	}
	return st + ";\n"
}

// skipBlockComment returns the index just past a PostgreSQL block comment starting at start,
// honouring nested /* ... */ comments, and whether it is closed: if not, the index is len(s).
func skipBlockComment(s string, start int) (int, bool) {
	depth := 1
	for i := start + 2; i < len(s); i++ {
		if s[i] == '/' && i+1 < len(s) && s[i+1] == '*' {
			depth++
			i++
		} else if s[i] == '*' && i+1 < len(s) && s[i+1] == '/' {
			depth--
			i++
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return len(s), false
}

func isIdentChar(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

// readOnlyRefused names the statement a read-only query may not run. Read-only is what a project's
// members have (writes are an admin's, ADR 0042), and the browser connects as the database's
// superuser, so it is a boundary: only statements that read are let through, inside a read-only
// transaction. DO, CALL or COPY could run a program in the database's container
// (COPY … TO PROGRAM), and the transaction's own statements could end it.
func readOnlyRefused(stmts []string) string {
	for _, st := range stmts {
		f := strings.Fields(strings.ToLower(stripLeadingComments(st)))
		if len(f) == 0 {
			continue
		}
		kw := strings.TrimRight(f[0], ";")
		if i := strings.IndexByte(kw, '('); i >= 0 {
			kw = kw[:i]
		}
		switch kw {
		case "select", "with", "explain", "show", "table", "values", "":
		default:
			return strings.ToUpper(strings.TrimRight(f[0], ";"))
		}
	}
	return ""
}

func stripLeadingComments(st string) string {
	for {
		st = strings.TrimSpace(st)
		switch {
		case strings.HasPrefix(st, "--"):
			if i := strings.IndexByte(st, '\n'); i >= 0 {
				st = st[i+1:]
				continue
			}
			return ""
		case strings.HasPrefix(st, "/*"):
			end, _ := skipBlockComment(st, 0)
			st = st[end:]
			continue
		}
		return st
	}
}

func onlyComments(st string) bool {
	return stripLeadingComments(st) == ""
}
