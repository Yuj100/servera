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
	// reader is the password of the login that can only read: with it, what runs here runs as that
	// login (asReader), without it as the database's superuser.
	reader string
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

// scanSQL splits a script into statements at semicolons outside quotes, dollar quotes and comments,
// without the empty ones. It also says whether a backslash stands outside every quote and comment, where
// psql would read it as one of its own commands (\! runs a shell command), and where a quote or comment
// begins that is never closed (-1 when none is): what follows it in a script would become part of it.
func scanSQL(sql string) (out []string, meta bool, open int) {
	start, open := 0, -1
	flush := func(end int) {
		if st := strings.TrimSpace(sql[start:end]); st != "" && !onlyComments(st) {
			out = append(out, st)
		}
		start = end + 1
	}
	for i := 0; i < len(sql); {
		end, kind := pgToken(sql, i)
		switch {
		case kind == pgOpen:
			open = i
		case sql[i] == '\\':
			meta = true
		case sql[i] == ';':
			flush(i)
		}
		i = end
	}
	if start < len(sql) {
		flush(len(sql))
	}
	return out, meta, open
}

// What pgToken finds.
const (
	pgSign    = iota // a single character of anything else, space too
	pgWord           // a keyword or a name
	pgName           // a name in double quotes
	pgText           // a string, in single quotes or between dollar tags
	pgComment        // up to the end of its line, or /* … */
	pgOpen           // a quote or comment that is never closed
)

// pgToken is the index just past what begins at i in PostgreSQL's SQL, and what it is.
func pgToken(sql string, i int) (end, kind int) {
	quoted := func(from int, quote byte, escapes bool, kind int) (int, int) {
		for j := from; j < len(sql); j++ {
			switch {
			case escapes && sql[j] == '\\':
				j++
			case sql[j] == quote && j+1 < len(sql) && sql[j+1] == quote:
				j++
			case sql[j] == quote:
				return j + 1, kind
			}
		}
		return len(sql), pgOpen
	}
	c, rest := sql[i], sql[i+1:]
	switch {
	case c == '\'':
		return quoted(i+1, c, false, pgText)
	case c == '"':
		return quoted(i+1, c, false, pgName)
	case c == '-' && strings.HasPrefix(rest, "-"):
		if n := strings.IndexAny(rest, "\r\n"); n >= 0 {
			return i + 1 + n, pgComment
		}
		return len(sql), pgComment
	case c == '/' && strings.HasPrefix(rest, "*"):
		if end, closed := skipBlockComment(sql, i); closed {
			return end, pgComment
		}
		return len(sql), pgOpen
	case c == '$':
		// $tag$ … $tag$; a tag is a name without a dollar. A dollar inside a name is part of it.
		j := i + 1
		for j < len(sql) && isIdentChar(sql[j]) && sql[j] != '$' {
			j++
		}
		if j < len(sql) && sql[j] == '$' && (j == i+1 || sql[i+1] < '0' || sql[i+1] > '9') {
			tag := sql[i : j+1]
			if n := strings.Index(sql[j+1:], tag); n >= 0 {
				return j + 1 + n + len(tag), pgText
			}
			return len(sql), pgOpen
		}
	case isIdentChar(c) && (c < '0' || c > '9'):
		j := i + 1
		for j < len(sql) && isIdentChar(sql[j]) {
			j++
		}
		if (c == 'e' || c == 'E') && j == i+1 && j < len(sql) && sql[j] == '\'' {
			return quoted(j+1, '\'', true, pgText) // E'…' strings take backslash escapes (E'it\'s')
		}
		return j, pgWord
	}
	return i + 1, pgSign
}

// pgWords are the words of a statement and its names in double quotes, in lower case, and each sign that
// stands outside of them; strings and comments are left out.
func pgWords(st string) (words []string) {
	for i := 0; i < len(st); {
		end, kind := pgToken(st, i)
		switch {
		case kind == pgWord, kind == pgName, kind == pgSign && st[i] > ' ':
			words = append(words, strings.ToLower(st[i:end]))
		}
		i = end
	}
	return words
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

// readOnlyRefused names the statement a read-only query may not run: only statements that read are
// let through, inside a read-only transaction. It is there to say so in plain words. What a project's
// members have is read-only (writes are an admin's, ADR 0042), and what holds them to it is the login
// their queries run as (asReader).
func readOnlyRefused(stmts []string) string {
	for _, st := range stmts {
		w := pgWords(st)
		for len(w) > 0 && w[0] == "(" {
			w = w[1:]
		}
		if len(w) == 0 {
			continue
		}
		switch w[0] {
		case "select", "with", "show", "table", "values":
		case "explain":
			if kw := explainsWrite(w); kw != "" {
				return kw
			}
		default:
			return strings.ToUpper(w[0])
		}
	}
	return ""
}

// explainsWrite names an EXPLAIN of a statement that writes: planning one takes the right to run it.
func explainsWrite(words []string) string {
	for _, w := range words[1:] {
		switch w {
		case "select", "with", "table", "values":
			return ""
		case "insert", "update", "delete", "merge", "replace", "create", "refresh", "declare", "execute":
			return "EXPLAIN " + strings.ToUpper(w)
		}
	}
	return ""
}

func stripLeadingComments(st string) string {
	for {
		if st = strings.TrimSpace(st); st == "" {
			return st
		}
		end, _ := pgToken(st, 0)
		if !strings.HasPrefix(st, "--") && !strings.HasPrefix(st, "/*") {
			return st
		}
		st = st[end:]
	}
}

func onlyComments(st string) bool {
	return stripLeadingComments(st) == ""
}
