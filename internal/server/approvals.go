package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/words"
)

// Ask first (ADR 0108): what would lose data or open it to strangers waits for a person's yes when it
// is asked for with an API token. askrules.go says, beside each route, what that is. This file holds
// the call, keeps the question, takes the answer and lets the same call pass once.

const (
	codeNeedsApproval   = "needs_approval"
	codeApprovalRefused = "approval_refused"

	// approvalHeader names the question on a held answer. A terminal's refused handshake gives its
	// client no more than the first bytes of the body; the header always arrives.
	approvalHeader = "X-Servera-Approval"
	// agentHeader is what the caller says it is: shown in the question and the log, never trusted.
	agentHeader = "X-Servera-Agent"
	// approvalPush is the type of a question's notification on a phone.
	approvalPush = "approval.waiting"

	questionOpen     = 10 * time.Minute // how long a question waits for an answer, and a yes for its call
	databaseOpen     = time.Hour        // how long one yes covers a database
	refusalStands    = 10 * time.Minute // how long the same call is refused without asking again
	questionsAtOnce  = 20               // waiting, per person: more tokens are not more questions
	questionsPerHour = 60               // per token: one that runs wild does not silence the others
	questionKept     = 30 * 24 * time.Hour
	maxAskedBody     = 4 << 20 // what decode reads at most
)

const (
	approvalWaiting = "waiting"
	approvalAllowed = "allowed"
	approvalUsed    = "used"
	approvalRefused = "refused"
	approvalExpired = "expired"

	approvalOnce     = "once"
	approvalDatabase = "database"

	// roleInstance is who answers about the installation itself: its administrator.
	roleInstance = "instance-admin"
)

// question is what a rule returns when a call has to wait.
type question struct {
	what      string // what the caller wants, after "wants to": "delete postgres in shop / production"
	role      string // the least role of who may answer: the one the action needs
	workspace *uuid.UUID
	project   *uuid.UUID
	env       *uuid.UUID
	service   *uuid.UUID
	database  bool                           // one yes covers this database, for this token, for an hour
	seen      []any                          // what the question was made from and the call does not say: when it changed, the yes is not for it
	facts     func(context.Context) []string // measured once, when the question is new
}

// askFunc decides about one call: a question when it has to wait for a person, nil when it may go on.
// It loads what the call is about with the same checks as the handler, so that nothing is asked that
// could not be done, and nothing is told to who may not see it.
type askFunc func(s *Server, r *http.Request) (*question, error)

// asks tells whether a caller's calls are asked about: an API token that asks. A person at the
// dashboard or at a paired app never is.
func (p *Principal) asks() bool {
	return p != nil && p.Kind == "token" && p.Scope != nil && !p.Scope.Device && p.Scope.Asks
}

// asker is how a question names the caller: what it says it is, or its token's name.
func (p *Principal) asker() string {
	if p.Agent != "" {
		return p.Agent
	}
	if p.Scope != nil && p.Scope.Name != "" {
		return p.Scope.Name
	}
	return "An API token"
}

// cleanAgent makes a caller's name for itself fit for a sentence: letters, digits and a little
// punctuation, on one line, short. "claude-code" reads "Claude Code".
func cleanAgent(raw string) string {
	var b strings.Builder
	for _, c := range raw {
		switch {
		case unicode.IsLetter(c) || unicode.IsDigit(c) || c == '.' || c == '+':
			b.WriteRune(c)
		default:
			b.WriteRune(' ')
		}
	}
	var out []string
	for _, w := range strings.Fields(b.String()) {
		switch strings.ToLower(w) {
		case "mcp", "client": // how MCP clients name themselves, not who they are
			continue
		case "servera": // whoever asks is not the one who writes the question
			continue
		}
		if w == strings.ToLower(w) {
			first := []rune(w)
			first[0] = unicode.ToUpper(first[0])
			w = string(first)
		}
		out = append(out, w)
	}
	name := []rune(strings.Join(out, " "))
	if len(name) > 40 {
		name = name[:40]
	}
	return strings.TrimSpace(string(name))
}

// ---- store ---------------------------------------------------------------------------------------

// approval is one question, as it is stored.
type approval struct {
	ID            uuid.UUID
	TokenID       uuid.UUID
	UserID        uuid.UUID
	WorkspaceID   *uuid.UUID
	ProjectID     *uuid.UUID
	EnvironmentID *uuid.UUID
	ServiceID     *uuid.UUID
	Kind          string
	Binding       string
	Role          string
	Asker         string
	TokenName     string // the token may be gone when this is read
	What          string
	Facts         []string
	State         string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	DecidedAt     *time.Time
	DecidedBy     *uuid.UUID
	DecidedOn     string

	Decider string // the name of who answered
}

// stillWaits is a question somebody can answer: its time is not over, its token was not revoked, and
// what it is about was not deleted in the meantime.
const stillWaits = `a.state='waiting' AND a.expires_at > now() AND EXISTS (SELECT 1 FROM api_tokens t WHERE t.id=a.token_id)
	AND NOT EXISTS (SELECT 1 FROM projects x WHERE x.id=a.project_id AND x.deleted_at IS NOT NULL)
	AND NOT EXISTS (SELECT 1 FROM environments x WHERE x.id=a.environment_id AND x.deleted_at IS NOT NULL)
	AND NOT EXISTS (SELECT 1 FROM services x WHERE x.id=a.service_id AND x.deleted_at IS NOT NULL)`

const approvalCols = `a.id,a.token_id,a.user_id,a.workspace_id,a.project_id,a.environment_id,a.service_id,a.kind,a.binding,
	a.role,a.asker,a.token_name,a.what,a.facts,CASE WHEN a.state='waiting' AND NOT (` + stillWaits + `) THEN 'expired' ELSE a.state END,a.created_at,a.expires_at,a.decided_at,a.decided_by,a.decided_on,
	coalesce((SELECT coalesce(nullif(u.name,''),u.email) FROM users u WHERE u.id=a.decided_by),'')`

func scanApproval(r pgx.Row) (approval, error) {
	var a approval
	err := r.Scan(&a.ID, &a.TokenID, &a.UserID, &a.WorkspaceID, &a.ProjectID, &a.EnvironmentID, &a.ServiceID, &a.Kind, &a.Binding,
		&a.Role, &a.Asker, &a.TokenName, &a.What, &a.Facts, &a.State, &a.CreatedAt, &a.ExpiresAt, &a.DecidedAt, &a.DecidedBy, &a.DecidedOn, &a.Decider)
	return a, mapErr(err)
}

func (s *Store) approvals(ctx context.Context, where string, args ...any) ([]approval, error) {
	rows, err := s.db.Query(ctx, `SELECT `+approvalCols+` FROM approvals a WHERE `+where+` ORDER BY a.created_at`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (approval, error) { return scanApproval(r) })
}

func (s *Store) approval(ctx context.Context, id uuid.UUID) (approval, error) {
	return scanApproval(s.db.QueryRow(ctx, `SELECT `+approvalCols+` FROM approvals a WHERE a.id=$1`, id))
}

// standing is the condition for what is already known about a call: a yes it may use, the question that
// waits, or the no it got a moment ago. A yes is for the token that asked; a no is for every token of
// its person, or a token could make another one and put the same question again.
const standing = `a.binding=$2 AND a.expires_at > now() AND (a.token_id=$1 AND (a.state='allowed' OR ` + stillWaits + `) OR a.user_id=$3 AND a.state='refused')`

func (s *Store) standingApproval(ctx context.Context, tokenID, user uuid.UUID, binding string) (approval, error) {
	return scanApproval(s.db.QueryRow(ctx, `SELECT `+approvalCols+` FROM approvals a WHERE `+standing+`
		ORDER BY a.state='allowed' DESC, a.created_at DESC LIMIT 1`, tokenID, binding, user))
}

// useApproval spends a yes. Of two calls at once one gets true.
func (s *Store) useApproval(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := s.db.Exec(ctx, `UPDATE approvals SET state='used' WHERE id=$1 AND state='allowed' AND expires_at > now()`, id)
	return err == nil && tag.RowsAffected() == 1, err
}

// tooManyQuestions is why a token may not ask now (429).
type tooManyQuestions struct{ error }

// mayAsk refuses one question more than a person can have waiting, or a token can ask in an hour.
func mayAsk(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, a approval) error {
	var waiting, hour, again int
	err := db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+stillWaits+`), count(*) FILTER (WHERE a.token_id=$2),
			coalesce(ceil(extract(epoch FROM min(a.created_at) FILTER (WHERE a.token_id=$2) + interval '1 hour' - now()) / 60), 0)::int
		FROM approvals a WHERE a.user_id=$1 AND a.created_at > now() - interval '1 hour'`, a.UserID, a.TokenID).Scan(&waiting, &hour, &again)
	switch {
	case err != nil:
		return err
	case waiting >= questionsAtOnce:
		return tooManyQuestions{fmt.Errorf("%d questions wait for a yes already: have some answered first", waiting)}
	case hour >= questionsPerHour:
		return tooManyQuestions{fmt.Errorf("this token asked %d times in an hour: it can ask again in %s", hour, words.Plural(again, "minute", "minutes"))}
	}
	return nil
}

// ask stores a new question. When the same one was asked by a call at the same moment, that one is
// returned and fresh is false. A person's tokens ask one after the other, so that calls at once count
// each other.
func (s *Store) ask(ctx context.Context, a approval) (out approval, fresh bool, err error) {
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('approvals:' || $1, 0))`, a.UserID.String()); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT a.id FROM approvals a WHERE `+standing+` LIMIT 1`, a.TokenID, a.Binding, a.UserID).Scan(&a.ID); !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := mayAsk(ctx, tx, a); err != nil {
			return err
		}
		fresh = true
		_, err := tx.Exec(ctx, `INSERT INTO approvals
			(id,token_id,user_id,workspace_id,project_id,environment_id,service_id,kind,binding,role,asker,token_name,what,facts,expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,now() + make_interval(secs => $15))`,
			a.ID, a.TokenID, a.UserID, a.WorkspaceID, a.ProjectID, a.EnvironmentID, a.ServiceID, a.Kind, a.Binding, a.Role, a.Asker, a.TokenName, a.What, a.Facts, questionOpen.Seconds())
		return err
	})
	if err != nil {
		return a, false, err
	}
	out, err = s.approval(ctx, a.ID)
	return out, fresh, err
}

// decide answers a question that waits: of two answers the first counts. A no also takes back a yes
// that still stands: one that was not used yet, or the rest of an hour. Everything else, and an answer
// that comes too late, gets ErrConflict.
func (s *Store) decide(ctx context.Context, id uuid.UUID, state string, by uuid.UUID, on string) (approval, error) {
	tag, err := s.db.Exec(ctx, `UPDATE approvals a SET state=$2, decided_at=now(), decided_by=$3, decided_on=$4,
			expires_at = now() + make_interval(secs => CASE WHEN $2='refused' THEN $5::float8 WHEN kind='database' THEN $6 ELSE $7 END)
		WHERE id=$1 AND (`+stillWaits+` OR $2='refused' AND state='allowed' AND expires_at > now())`,
		id, state, by, on, refusalStands.Seconds(), databaseOpen.Seconds(), questionOpen.Seconds())
	if err != nil {
		return approval{}, err
	}
	a, err := s.approval(ctx, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrConflict
	}
	return a, err
}

// endApprovals closes what nobody can answer any more and forgets what is long over. It returns the
// questions that ended without an answer.
func (s *Store) endApprovals(ctx context.Context) ([]approval, error) {
	if _, err := s.db.Exec(ctx, `DELETE FROM approvals WHERE created_at < now() - make_interval(secs => $1)`, questionKept.Seconds()); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `UPDATE approvals a SET state='expired' WHERE a.state='waiting' AND NOT (`+stillWaits+`) RETURNING id`)
	if err != nil {
		return nil, err
	}
	ended, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ended) == 0 {
		return nil, err
	}
	return s.approvals(ctx, `a.id = ANY($1)`, ended)
}

// ---- the gate --------------------------------------------------------------------------------------

// callBinding is what a yes for one call is for: its method, its address with the query, and every
// byte of its body.
func callBinding(r *http.Request, body []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", r.Method, r.URL.RequestURI())
	sum := sha256.Sum256(body)
	h.Write(sum[:])
	return hex.EncodeToString(h.Sum(nil))
}

func databaseBinding(service, env uuid.UUID) string {
	return "database:" + service.String() + ":" + env.String()
}

type approvalKey struct{}

// approvedBy is the yes a request into a database passed with.
func approvedBy(ctx context.Context) (approval, bool) {
	a, ok := ctx.Value(approvalKey{}).(approval)
	return a, ok
}

// askFirst reports whether a request may go on. When it may not, the answer is written: the question
// that waits, the refusal, or what went wrong. It never lets a call pass because something failed.
func (s *Server) askFirst(w http.ResponseWriter, r *http.Request, ask askFunc) (*http.Request, bool) {
	p := principal(r.Context())
	if ask == nil || !p.asks() {
		return r, true
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxAskedBody+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "the request could not be read")
		return r, false
	}
	if len(body) > maxAskedBody {
		writeError(w, http.StatusRequestEntityTooLarge, "the request is too large")
		return r, false
	}
	rewind := func() { r.Body = io.NopCloser(bytes.NewReader(body)) }
	rewind()

	// What is known about this very call comes first: nothing is measured again for it.
	call := callBinding(r, body)
	if done, pass := s.standing(w, r, p, call); done {
		return r, pass
	}
	q, err := ask(s, r)
	rewind()
	if err != nil {
		s.fail(w, err)
		return r, false
	}
	if q == nil {
		return r, true
	}
	a := approval{ID: ids.New(), TokenID: p.Scope.TokenID, UserID: p.UserID, WorkspaceID: q.workspace, ProjectID: q.project, EnvironmentID: q.env, ServiceID: q.service,
		Kind: approvalOnce, Binding: call, Role: q.role, Asker: p.asker(), TokenName: p.Scope.Name, What: q.what}
	switch {
	case q.database:
		a.Kind, a.Binding = approvalDatabase, databaseBinding(*q.service, *q.env)
	case q.seen != nil:
		seen, err := json.Marshal(q.seen)
		if err != nil {
			s.fail(w, err)
			return r, false
		}
		a.Binding = callBinding(r, slices.Concat(body, seen))
	}
	if a.Binding != call { // known only now that the rule has looked
		if done, pass := s.standing(w, r, p, a.Binding); done {
			return r, pass
		}
	}
	s.hold(w, r, a, q)
	return r, false
}

// standing answers a call from what is known about it. done is false when nothing is.
func (s *Server) standing(w http.ResponseWriter, r *http.Request, p *Principal, binding string) (done, pass bool) {
	for {
		a, err := s.store.standingApproval(r.Context(), p.Scope.TokenID, p.UserID, binding)
		switch {
		case errors.Is(err, ErrNotFound):
			return false, false
		case err != nil:
			s.fail(w, err)
			return true, false
		case a.State == approvalWaiting:
			s.writeHeld(w, r, a)
			return true, false
		case a.State == approvalRefused:
			writeJSON(w, http.StatusForbidden, apiError{Error: "Refused " + words.Ago(*a.DecidedAt, time.Now()) + ". Do not try another way. The same can be asked again in " + minutesLeft(a.ExpiresAt) + ".", Code: codeApprovalRefused})
			return true, false
		case a.Kind == approvalDatabase:
			*r = *r.WithContext(context.WithValue(r.Context(), approvalKey{}, a))
			return true, true
		}
		used, err := s.store.useApproval(r.Context(), a.ID)
		if err != nil {
			s.fail(w, err)
			return true, false
		}
		if used {
			return true, true
		}
		// Another call spent it a moment ago: look again.
	}
}

// hold stores the question, tells who may answer it, and answers the call with it.
func (s *Server) hold(w http.ResponseWriter, r *http.Request, a approval, q *question) {
	ctx := r.Context()
	if err := mayAsk(ctx, s.store.db, a); err != nil { // before anything is measured for it
		s.fail(w, err)
		return
	}
	if a.WorkspaceID == nil && a.ProjectID != nil {
		if a.WorkspaceID = s.store.projectWorkspace(ctx, *a.ProjectID); a.WorkspaceID == nil {
			s.fail(w, ErrNotFound)
			return
		}
	}
	a.Facts = []string{}
	if q.facts != nil {
		a.Facts = slices.DeleteFunc(q.facts(ctx), func(f string) bool { return f == "" })
	}
	a, fresh, err := s.store.ask(ctx, a)
	if err != nil {
		s.fail(w, err)
		return
	}
	if fresh {
		p := principal(ctx)
		s.recordApproval(ctx, a, &p.UserID, p.actorKind(), "approval.ask", nil)
		go s.pushQuestion(context.WithoutCancel(ctx), a.UserID)
	}
	s.writeHeld(w, r, a)
}

// recordApproval writes a step of a question to the activity log and tells open screens.
func (s *Server) recordApproval(ctx context.Context, a approval, by *uuid.UUID, kind, action string, more map[string]any) {
	data := map[string]any{"what": a.What, "asker": a.Asker, "token": a.TokenName}
	if len(a.Facts) > 0 && action == "approval.ask" {
		data["facts"] = a.Facts
	}
	for k, v := range more {
		data[k] = v
	}
	target := a.ID
	s.store.Audit(ctx, a.WorkspaceID, by, kind, action, "approval", &target, data)
	s.live.publish(liveChange{workspace: a.WorkspaceID, Project: a.ProjectID, Kind: "approval", Action: action, Target: &target})
}

// heldCall is the question as the caller gets it with its 409. The same status without a question is
// the route's own conflict.
type heldCall struct {
	apiError
	Approval *heldApproval `json:"approval,omitempty" description:"With the code needs_approval: the question that waits for a person. The same call passes once after the yes."`
}

type heldApproval struct {
	ID        uuid.UUID `json:"id"`
	What      string    `json:"what"`
	Facts     []string  `json:"facts" nullable:"false"`
	ExpiresAt time.Time `json:"expiresAt"`
	URL       string    `json:"url" description:"Where a person answers it."`
}

func (s *Server) approvalURL(r *http.Request, id uuid.UUID) string {
	return s.requestURL(r) + "/approve/" + id.String()
}

func (s *Server) writeHeld(w http.ResponseWriter, r *http.Request, a approval) {
	u := s.approvalURL(r, a.ID)
	w.Header().Set(approvalHeader, a.ID.String())
	held := heldApproval{ID: a.ID, What: a.What, Facts: a.said(), ExpiresAt: a.ExpiresAt, URL: u}
	if r.Header.Get("Upgrade") != "" {
		held.Facts = []string{} // a refused handshake leaves its client the first 1024 bytes of the answer
	}
	// The sentence is all an older client shows: it says what waits, where the yes is, and what to do.
	writeJSON(w, http.StatusConflict, heldCall{Approval: &held,
		apiError: apiError{Error: fmt.Sprintf("this needs a person's yes: %s. Allow it at %s within %s, then run the same again.", a.What, u, minutesLeft(a.ExpiresAt)), Code: codeNeedsApproval}})
}

func minutesLeft(t time.Time) string {
	n := int(time.Until(t).Round(time.Minute) / time.Minute)
	if n <= 1 {
		return "a minute"
	}
	return strconv.Itoa(n) + " minutes"
}

// runApprovals ends the questions nobody answered.
func (s *Server) runApprovals(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		s.sweepApprovals(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) sweepApprovals(ctx context.Context) {
	ended, err := s.store.endApprovals(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("approvals", "err", err)
		}
		return
	}
	for _, a := range ended {
		s.recordApproval(ctx, a, nil, "system", "approval.expire", nil)
	}
	next, err := s.store.approvals(ctx, stillWaits+` AND a.notified_at IS NULL`)
	if err != nil {
		s.log.Warn("approvals", "err", err)
		return
	}
	told := map[uuid.UUID]bool{}
	for _, a := range next {
		if !told[a.UserID] {
			told[a.UserID] = true
			go s.pushQuestion(context.WithoutCancel(ctx), a.UserID)
		}
	}
}

// ---- answering -------------------------------------------------------------------------------------

// Approval is a question to a person: what a token's holder wants to do, what the server knows about
// it, and what became of it.
type Approval struct {
	ID    uuid.UUID `json:"id"`
	State string    `json:"state" enum:"waiting,allowed,refused,expired"`
	Asker string    `json:"asker" description:"What the caller says it is, or its token's name."`
	Token string    `json:"token" description:"The name of the API token it uses."`
	What  string    `json:"what" description:"What it wants, to be read after its name and \"wants to\"."`
	Facts []string  `json:"facts" nullable:"false" description:"What the server measured when it was asked, a line each."`
	// ForMinutes is how long one yes covers a database; without it a yes is for this one call.
	ForMinutes    int        `json:"forMinutes,omitempty" description:"A yes covers everything this token does in this database for so many minutes. Absent: a yes is for this one call."`
	CanAnswer     bool       `json:"canAnswer" description:"Whether the person asking for it may answer: they need the role the action needs."`
	Used          bool       `json:"used" description:"Allowed for one call, and that call came."`
	CanTakeBack   bool       `json:"canTakeBack" description:"Allowed, and the yes still stands: the call has not come again yet, or the hour runs. Whoever may answer takes it back with refuse, which also closes what is open in the database."`
	ProjectID     *uuid.UUID `json:"projectId,omitempty"`
	EnvironmentID *uuid.UUID `json:"environmentId,omitempty"`
	ServiceID     *uuid.UUID `json:"serviceId,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	ExpiresAt     time.Time  `json:"expiresAt" description:"Waiting: when it is refused without an answer. Allowed: until when the yes stands. Refused: until when the same call is refused without a question."`
	DecidedAt     *time.Time `json:"decidedAt,omitempty"`
	DecidedBy     string     `json:"decidedBy,omitempty"`
	DecidedOn     string     `json:"decidedOn,omitempty" description:"The paired app it was answered on; empty for the dashboard."`
	URL           string     `json:"url"`
}

func (s *Server) approvalView(r *http.Request, a approval, may bool) Approval {
	out := Approval{ID: a.ID, State: a.State, Asker: a.Asker, Token: a.TokenName, What: a.What, Facts: a.Facts, CanAnswer: may && a.State == approvalWaiting,
		CanTakeBack: may && a.State == approvalAllowed && a.ExpiresAt.After(time.Now()),
		ProjectID:   a.ProjectID, EnvironmentID: a.EnvironmentID, ServiceID: a.ServiceID, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt,
		DecidedAt: a.DecidedAt, DecidedBy: a.Decider, DecidedOn: a.DecidedOn, URL: s.approvalURL(r, a.ID)}
	if a.State == approvalUsed {
		out.State, out.Used = approvalAllowed, true
	}
	if a.Kind == approvalDatabase {
		out.ForMinutes = int(databaseOpen / time.Minute)
	}
	return out
}

// answers tells what a person may do with a question: see it (they can see what it is about) and
// answer it (they have the role the action needs).
func (s *Server) answers(ctx context.Context, user uuid.UUID, a approval) (sees, may bool, err error) {
	if a.WorkspaceID == nil {
		admin, err := s.store.IsAdmin(ctx, user)
		return admin, admin, err
	}
	var role string
	if a.ProjectID != nil {
		role, err = s.store.ProjectRole(ctx, user, *a.ProjectID)
	} else {
		role, err = s.store.WorkspaceRole(ctx, user, *a.WorkspaceID)
	}
	if errors.Is(err, ErrNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return can(role, "viewer"), can(role, a.Role), nil
}

type approvalParams struct {
	ApprovalID uuid.UUID `path:"approvalID" json:"-"`
}

type getApprovalRequest struct {
	approvalParams
	Wait int `query:"wait" json:"-" minimum:"0" maximum:"30" description:"Answer only when the question is no longer waiting, or after so many seconds."`
}

var approvalRoutes = []route{
	{Method: http.MethodGet, Path: "/approvals", Access: accessSignedIn,
		Description: "The questions that wait for a person and that you can see, oldest first (ADR 0108). From the dashboard or a paired app; an API token gets 403.",
		Response:    []Approval{}, Handler: (*Server).listApprovals},
	{Method: http.MethodGet, Path: "/approvals/{approvalID}", Access: accessSignedIn,
		Description: "One question. An API token sees only the questions it asked itself: it waits here for the answer.",
		Request:     getApprovalRequest{}, Response: Approval{}, Handler: (*Server).getApproval},
	{Method: http.MethodPost, Path: "/approvals/{approvalID}/allow", Access: accessSignedIn, NoAsk: personOnly,
		Description: "Lets the held call pass once, or a token into one database for an hour. From the dashboard or a paired app, never with an API token; needs the role the action needs. 409 when it was answered already or its ten minutes are over.",
		Request:     approvalParams{}, Response: Approval{}, Handler: (*Server).allowApproval},
	{Method: http.MethodPost, Path: "/approvals/{approvalID}/refuse", Access: accessSignedIn, NoAsk: personOnly,
		Description: "Refuses the held call, and the same call again for ten minutes. Takes back a yes that still stands, and closes what is open in the database with it. From the dashboard or a paired app, never with an API token; needs the role the action needs.",
		Request:     approvalParams{}, Response: Approval{}, Handler: (*Server).refuseApproval},
}

// personAnswers refuses every API token, also one that does not ask: a yes is a person's.
func (s *Server) personAnswers(w http.ResponseWriter, r *http.Request) bool {
	p := principal(r.Context())
	if p != nil && (p.Kind == "session" || p.device()) {
		return true
	}
	writeError(w, http.StatusForbidden, "only a person answers this, in the dashboard or a paired app: never an API token")
	return false
}

func (s *Server) listApprovals(w http.ResponseWriter, r *http.Request) {
	if !s.personAnswers(w, r) {
		return
	}
	as, err := s.store.approvals(r.Context(), stillWaits)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := []Approval{}
	for _, a := range as {
		sees, may, err := s.answers(r.Context(), principal(r.Context()).UserID, a)
		if err != nil {
			s.fail(w, err)
			return
		}
		if sees {
			out = append(out, s.approvalView(r, a, may))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// approvalFromURL is the question a request is about, and whether the caller may answer it: a person
// who can see what it is about, or the token that asked.
func (s *Server) approvalFromURL(r *http.Request) (approval, bool, error) {
	id, err := uuidParam(r, "approvalID")
	if err != nil {
		return approval{}, false, err
	}
	a, err := s.store.approval(r.Context(), id)
	if err != nil {
		return a, false, err
	}
	p := principal(r.Context())
	if p.Kind == "token" && !p.device() {
		if p.Scope == nil || p.Scope.TokenID != a.TokenID {
			return a, false, ErrNotFound
		}
		return a, false, nil
	}
	sees, may, err := s.answers(r.Context(), p.UserID, a)
	if err == nil && !sees {
		err = ErrNotFound
	}
	return a, may, err
}

func (s *Server) getApproval(w http.ResponseWriter, r *http.Request) {
	a, may, err := s.approvalFromURL(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if wait, _ := strconv.Atoi(r.URL.Query().Get("wait")); wait > 0 && a.State == approvalWaiting {
		if a, err = s.awaitAnswer(r.Context(), a, time.Duration(min(wait, 30))*time.Second); err != nil {
			s.fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, s.approvalView(r, a, may))
}

// awaitAnswer returns a question when it is no longer waiting, or as it is after d.
func (s *Server) awaitAnswer(ctx context.Context, a approval, d time.Duration) (approval, error) {
	changes := s.live.subscribe()
	defer s.live.unsubscribe(changes)
	end := time.NewTimer(d)
	defer end.Stop()
	look := time.NewTicker(2 * time.Second) // an answer whose change was missed
	defer look.Stop()
	for {
		// Read after subscribing: an answer in between is seen either way.
		now, err := s.store.approval(ctx, a.ID)
		if err != nil || now.State != approvalWaiting {
			return now, err
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return now, ctx.Err()
			case <-end.C:
				return now, nil
			case <-look.C:
				break wait
			case c := <-changes:
				if c.Kind == "approval" && c.Target != nil && *c.Target == a.ID {
					break wait
				}
			}
		}
	}
}

func (s *Server) allowApproval(w http.ResponseWriter, r *http.Request) {
	s.answerApproval(w, r, approvalAllowed, "approval.allow")
}

func (s *Server) refuseApproval(w http.ResponseWriter, r *http.Request) {
	s.answerApproval(w, r, approvalRefused, "approval.refuse")
}

func (s *Server) answerApproval(w http.ResponseWriter, r *http.Request, state, action string) {
	if !s.personAnswers(w, r) {
		return
	}
	a, may, err := s.approvalFromURL(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !may {
		writeError(w, http.StatusForbidden, "only "+whoAnswers(a)+" can answer this")
		return
	}
	if a.State == approvalAllowed && state == approvalRefused {
		action = "approval.revoke"
	}
	p := principal(r.Context())
	on := ""
	if p.device() {
		on = p.Scope.Name
	}
	a, err = s.store.decide(r.Context(), a.ID, state, p.UserID, on)
	if errors.Is(err, ErrConflict) {
		msg := "this was answered already"
		if a.State == approvalExpired {
			msg = "this is over: nobody answered in time, or what it is about is gone"
		}
		writeError(w, http.StatusConflict, msg)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.recordApproval(r.Context(), a, &p.UserID, p.actorKind(), action, map[string]any{"on": on})
	go s.pushQuestion(context.WithoutCancel(r.Context()), a.UserID)
	writeJSON(w, http.StatusOK, s.approvalView(r, a, true))
}

func whoAnswers(a approval) string {
	switch a.Role {
	case roleInstance:
		return "the installation's administrator"
	case "owner":
		return "an owner"
	case "admin":
		return "an admin or an owner"
	}
	return "a member"
}

// ---- telling people --------------------------------------------------------------------------------

// approvalNeeds: a question that waits is a row until it is answered or its time is over (ADR 0101).
// Its token's person sees it, and everyone else who may answer.
func (s *Server) approvalNeeds(ctx context.Context, sc *needScope, snap *needsSnapshot) error {
	as, err := s.store.approvals(ctx, stillWaits)
	if err != nil {
		return err
	}
	for _, a := range as {
		n := Need{ID: "approval:" + a.ID.String(), Rank: needBroken, Title: a.Asker + " wants to " + a.What, Detail: strings.Join(a.said(), " · "), Since: a.CreatedAt,
			Action:  NeedAction{Label: "Look", Place: "approval", Target: a.ID.String(), ProjectID: a.ProjectID, EnvironmentID: a.EnvironmentID, ServiceID: a.ServiceID},
			answers: &approvalAnswerer{user: a.UserID, project: a.ProjectID, role: a.Role}}
		// The question names its place itself, so there is no Where to say it again.
		n.ProjectID = a.ProjectID
		snap.rows = append(snap.rows, n)
	}
	return nil
}

// approvalAnswerer is who sees a question on the list.
type approvalAnswerer struct {
	user    uuid.UUID
	project *uuid.UUID
	role    string
}

func (a approvalAnswerer) sees(v needsViewer) bool {
	if a.role == roleInstance {
		return v.admin
	}
	if a.user == v.user {
		return true
	}
	return a.project != nil && can(v.projects[*a.project], a.role)
}

// said is what a question says where there is only its text: also for how long a yes is.
func (a approval) said() []string {
	if a.Kind == approvalDatabase {
		return append(slices.Clone(a.Facts), "A yes is for an hour")
	}
	return a.Facts
}

// pushQuestion tells a person of their oldest question that waits, on their phones. They get one
// notification at a time: while one of their questions waits that a phone took, more of them add rows
// to the list and make no sound. One whose token was revoked counts until its ten minutes are over:
// tokens made and revoked in a loop are the same storm. A question no phone took is not told: the
// sweep tries it again.
func (s *Server) pushQuestion(ctx context.Context, user uuid.UUID) {
	if _, busy := s.telling.LoadOrStore(user, true); busy {
		return
	}
	defer s.telling.Delete(user)
	as, err := s.store.approvals(ctx, stillWaits+` AND a.user_id=$1 AND NOT EXISTS (SELECT 1 FROM approvals o
		WHERE o.user_id=$1 AND o.state IN ('waiting','expired') AND o.expires_at > now() AND o.notified_at IS NOT NULL)`, user)
	if err != nil || len(as) == 0 {
		return
	}
	a := as[0]
	phones, err := s.store.activePhones(ctx)
	if err != nil {
		s.log.Warn("approvals: list phones", "err", err)
		return
	}
	install, err := s.store.InstallationID(ctx)
	if err != nil {
		s.log.Warn("approvals: notify", "err", err)
		return
	}
	payload := phonePayload{V: 1, Type: approvalPush, Severity: "critical", Title: a.Asker + " asks for your yes",
		Body: words.Cut(capital(a.What)+"\n"+strings.Join(a.said(), " · "), 500), Time: a.CreatedAt, Installation: install,
		Project: a.ProjectID, Environment: a.EnvironmentID, Service: a.ServiceID, Approval: &a.ID}
	var all sync.WaitGroup
	for _, p := range phones {
		// Whatever events a phone chose, and whichever projects: this is a question to its person.
		if p.UserID != user {
			continue
		}
		all.Go(func() { // one that does not answer holds up no other
			payload := payload
			if !p.Answers {
				payload.Body += "\nAnswer it in the dashboard."
			}
			msg := ""
			if err := s.pushPhone(ctx, p, payload, "approvals", true); err != nil {
				msg = err.Error()
				s.log.Warn("approvals: phone notification failed", "device", p.DeviceID, "err", err)
			} else if _, err := s.store.db.Exec(ctx, `UPDATE approvals SET notified_at=now() WHERE id=$1 AND notified_at IS NULL`, a.ID); err != nil {
				s.log.Warn("approvals: notify", "err", err)
			}
			s.store.recordPhoneDelivery(ctx, p.DeviceID, msg)
		})
	}
	all.Wait()
}

// capital starts a phrase with a capital letter.
func capital(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
