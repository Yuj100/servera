package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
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

	questionOpen     = 10 * time.Minute // how long a question waits for an answer, and a yes for its call
	databaseOpen     = time.Hour        // how long one yes covers a database
	refusalStands    = 10 * time.Minute // how long the same call is refused without asking again
	measureFor       = 6 * time.Second  // what the facts of a question may take
	questionsAtOnce  = 20               // waiting, per person: more tokens are not more questions
	questionsPerHour = 60               // per person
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
	copies    []byte                         // what the call copies, where the call itself only names it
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
	Method        string
	Path          string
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

const approvalCols = `a.id,a.token_id,a.user_id,a.workspace_id,a.project_id,a.environment_id,a.service_id,a.kind,a.binding,a.method,a.path,
	a.role,a.asker,a.token_name,a.what,a.facts,a.state,a.created_at,a.expires_at,a.decided_at,a.decided_by,a.decided_on,
	coalesce((SELECT coalesce(nullif(u.name,''),u.email) FROM users u WHERE u.id=a.decided_by),'')`

func scanApproval(r pgx.Row) (approval, error) {
	var a approval
	err := r.Scan(&a.ID, &a.TokenID, &a.UserID, &a.WorkspaceID, &a.ProjectID, &a.EnvironmentID, &a.ServiceID, &a.Kind, &a.Binding, &a.Method, &a.Path,
		&a.Role, &a.Asker, &a.TokenName, &a.What, &a.Facts, &a.State, &a.CreatedAt, &a.ExpiresAt, &a.DecidedAt, &a.DecidedBy, &a.DecidedOn, &a.Decider)
	return a, mapErr(err)
}

func (s *Store) approvals(ctx context.Context, where string, args ...any) ([]approval, error) {
	rows, err := s.db.Query(ctx, `SELECT `+approvalCols+` FROM approvals a WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (approval, error) { return scanApproval(r) })
}

func (s *Store) approval(ctx context.Context, id uuid.UUID) (approval, error) {
	return scanApproval(s.db.QueryRow(ctx, `SELECT `+approvalCols+` FROM approvals a WHERE a.id=$1`, id))
}

// standingApproval is what is already known about a call: a yes it may use, the question that waits,
// or the no it got a moment ago. A yes is for the token that asked; a no is for every token of its
// person, or a token could make another one and put the same question again.
func (s *Store) standingApproval(ctx context.Context, tokenID, user uuid.UUID, binding string) (approval, error) {
	return scanApproval(s.db.QueryRow(ctx, `SELECT `+approvalCols+` FROM approvals a
		WHERE a.binding=$2 AND (a.token_id=$1 AND a.state IN ('waiting','allowed') AND a.expires_at > now()
			OR a.user_id=$4 AND a.state='refused' AND a.decided_at > now() - make_interval(secs => $3))
		ORDER BY a.state='allowed' DESC, a.created_at DESC LIMIT 1`, tokenID, binding, refusalStands.Seconds(), user))
}

// useApproval spends a yes. Of two calls at once one gets true.
func (s *Store) useApproval(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := s.db.Exec(ctx, `UPDATE approvals SET state='used', used_at=now() WHERE id=$1 AND state='allowed' AND expires_at > now()`, id)
	return err == nil && tag.RowsAffected() == 1, err
}

// ask stores a new question. When the same one waits already, asked by a call at the same moment,
// that one is returned and fresh is false.
func (s *Store) ask(ctx context.Context, a approval) (out approval, fresh bool, err error) {
	for range 3 {
		tag, err := s.db.Exec(ctx, `INSERT INTO approvals
			(id,token_id,user_id,workspace_id,project_id,environment_id,service_id,kind,binding,method,path,role,asker,token_name,what,facts,expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,now() + make_interval(secs => $17))
			ON CONFLICT (token_id,binding) WHERE state='waiting' DO NOTHING`,
			a.ID, a.TokenID, a.UserID, a.WorkspaceID, a.ProjectID, a.EnvironmentID, a.ServiceID, a.Kind, a.Binding, a.Method, a.Path, a.Role, a.Asker, a.TokenName, a.What, a.Facts, questionOpen.Seconds())
		if err != nil {
			return a, false, err
		}
		if tag.RowsAffected() == 1 {
			out, err = s.approval(ctx, a.ID)
			return out, true, err
		}
		if out, err = s.standingApproval(ctx, a.TokenID, a.UserID, a.Binding); err == nil && out.State == approvalWaiting {
			return out, false, nil
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return a, false, err
		}
		// The one in the way has just ended.
		if _, err := s.db.Exec(ctx, `UPDATE approvals SET state='expired' WHERE token_id=$1 AND binding=$2 AND state='waiting' AND expires_at <= now()`, a.TokenID, a.Binding); err != nil {
			return a, false, err
		}
	}
	return a, false, errors.New("the question could not be stored")
}

// questionCounts are the questions of a person's tokens that wait, and all of the last hour.
func (s *Store) questionCounts(ctx context.Context, user uuid.UUID) (waiting, hour int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state='waiting' AND expires_at > now()), count(*) FROM approvals
		WHERE user_id=$1 AND created_at > now() - interval '1 hour'`, user).Scan(&waiting, &hour)
	return waiting, hour, err
}

// decide answers a question that waits. Of two answers the first counts; the second, and one that
// comes too late, get ErrConflict.
func (s *Store) decide(ctx context.Context, id uuid.UUID, state string, by uuid.UUID, on string) (approval, error) {
	tag, err := s.db.Exec(ctx, `UPDATE approvals SET state=$2, decided_at=now(), decided_by=$3, decided_on=$4,
			expires_at = CASE WHEN $2='refused' THEN expires_at WHEN kind='database' THEN now() + make_interval(secs => $5) ELSE now() + make_interval(secs => $6) END
		WHERE id=$1 AND state='waiting' AND expires_at > now()`, id, state, by, on, databaseOpen.Seconds(), questionOpen.Seconds())
	if err != nil {
		return approval{}, err
	}
	a, err := s.approval(ctx, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrConflict
	}
	return a, err
}

// endApprovals closes what nobody answered in time, or whose token was revoked, and what a yes was not
// used for, forgets what is long over, and returns the questions that ended without an answer.
func (s *Store) endApprovals(ctx context.Context) ([]approval, error) {
	if _, err := s.db.Exec(ctx, `UPDATE approvals SET state = CASE WHEN used_at IS NOT NULL THEN 'used' ELSE 'expired' END WHERE state='allowed' AND expires_at <= now()`); err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM approvals WHERE created_at < now() - make_interval(secs => $1)`, questionKept.Seconds()); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `UPDATE approvals a SET state='expired' WHERE state='waiting'
		AND (expires_at <= now() OR NOT EXISTS (SELECT 1 FROM api_tokens t WHERE t.id=a.token_id)) RETURNING id`)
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

// approvedUntil is when the yes ends that a request into a database passed with; zero without one.
func approvedUntil(ctx context.Context) time.Time {
	t, _ := ctx.Value(approvalKey{}).(time.Time)
	return t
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
		Kind: approvalOnce, Binding: call, Method: r.Method, Path: r.URL.Path, Role: q.role, Asker: p.asker(), TokenName: p.Scope.Name, What: q.what}
	switch {
	case q.database:
		a.Kind, a.Binding = approvalDatabase, databaseBinding(*q.service, *q.env)
	case q.copies != nil:
		a.Binding = callBinding(r, slices.Concat(body, q.copies))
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
			writeJSON(w, http.StatusForbidden, apiError{Error: "Refused by the owner. Do not try another way.", Code: codeApprovalRefused})
			return true, false
		case a.Kind == approvalDatabase:
			_, _ = s.store.db.Exec(r.Context(), `UPDATE approvals SET used_at=now() WHERE id=$1 AND used_at IS NULL`, a.ID)
			*r = *r.WithContext(context.WithValue(r.Context(), approvalKey{}, a.ExpiresAt))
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
	waiting, hour, err := s.store.questionCounts(ctx, a.UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if waiting >= questionsAtOnce || hour >= questionsPerHour {
		writeError(w, http.StatusTooManyRequests, "too many questions wait for a yes already: have some answered first")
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
		mctx, cancel := context.WithTimeout(ctx, measureFor)
		a.Facts = slices.DeleteFunc(q.facts(mctx), func(f string) bool { return f == "" })
		cancel()
	}
	a, fresh, err := s.store.ask(ctx, a)
	if err != nil {
		s.fail(w, err)
		return
	}
	if fresh {
		p := principal(ctx)
		s.recordApproval(ctx, a, &p.UserID, p.actorKind(), "approval.ask", nil)
		go s.pushQuestion(context.WithoutCancel(ctx), a)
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
	next, err := s.store.approvals(ctx, `a.state='waiting' AND a.expires_at > now() AND a.notified_at IS NULL`)
	if err != nil {
		s.log.Warn("approvals", "err", err)
		return
	}
	told := map[uuid.UUID]bool{}
	for _, a := range next {
		if !told[a.UserID] {
			told[a.UserID] = true
			go s.pushWaiting(context.WithoutCancel(ctx), a.UserID)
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
	Where string    `json:"where,omitempty" description:"The project, and the environment when the project has more than one."`
	// ForMinutes is how long one yes covers a database; without it a yes is for this one call.
	ForMinutes    int        `json:"forMinutes,omitempty" description:"A yes covers everything this token does in this database for so many minutes. Absent: a yes is for this one call."`
	CanAnswer     bool       `json:"canAnswer" description:"Whether the person asking for it may answer: they need the role the action needs."`
	ProjectID     *uuid.UUID `json:"projectId,omitempty"`
	EnvironmentID *uuid.UUID `json:"environmentId,omitempty"`
	ServiceID     *uuid.UUID `json:"serviceId,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	ExpiresAt     time.Time  `json:"expiresAt" description:"Waiting: when it is refused without an answer. Allowed: until when the yes stands."`
	DecidedAt     *time.Time `json:"decidedAt,omitempty"`
	DecidedBy     string     `json:"decidedBy,omitempty"`
	DecidedOn     string     `json:"decidedOn,omitempty" description:"The paired app it was answered on; empty for the dashboard."`
	URL           string     `json:"url"`
}

func (s *Server) approvalView(r *http.Request, a approval, canAnswer bool) Approval {
	ctx := r.Context()
	out := Approval{ID: a.ID, State: a.State, Asker: a.Asker, Token: a.TokenName, What: a.What, Facts: a.Facts, CanAnswer: canAnswer && a.State == approvalWaiting,
		ProjectID: a.ProjectID, EnvironmentID: a.EnvironmentID, ServiceID: a.ServiceID, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt,
		DecidedAt: a.DecidedAt, DecidedBy: a.Decider, DecidedOn: a.DecidedOn, URL: s.approvalURL(r, a.ID)}
	switch {
	case a.State == approvalUsed:
		out.State = approvalAllowed
	case a.State == approvalWaiting && !a.ExpiresAt.After(time.Now()):
		out.State, out.CanAnswer = approvalExpired, false
	}
	if a.Kind == approvalDatabase {
		out.ForMinutes = int(databaseOpen / time.Minute)
	}
	if a.ProjectID != nil {
		if p, err := s.store.GetProject(ctx, *a.ProjectID); err == nil {
			out.Where = p.Name
			if envs, err := s.store.ListEnvironments(ctx, p.ID); err == nil && a.EnvironmentID != nil {
				out.Where = whereName(p, envs, *a.EnvironmentID)
			}
		}
	}
	return out
}

// whereName names a project, and the environment when there is more than one to mix up.
func whereName(p Project, envs []Environment, env uuid.UUID) string {
	name, n := "", 0
	for _, e := range envs {
		if e.Preview == nil {
			n++
		}
		if e.ID == env {
			name = e.Name
		}
	}
	if n > 1 && name != "" {
		return p.Name + " · " + name
	}
	return p.Name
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
		Description: "Refuses the held call, and the same call again for ten minutes. From the dashboard or a paired app, never with an API token; needs the role the action needs.",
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
	as, err := s.store.approvals(r.Context(), `a.state='waiting' AND a.expires_at > now() ORDER BY a.created_at`)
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
		if err != nil || now.State != approvalWaiting || !now.ExpiresAt.After(time.Now()) {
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
	p := principal(r.Context())
	on := ""
	if p.device() {
		on = p.Scope.Name
	}
	a, err = s.store.decide(r.Context(), a.ID, state, p.UserID, on)
	if errors.Is(err, ErrConflict) {
		msg := "this was answered already"
		if a.State == approvalWaiting || a.State == approvalExpired {
			msg = "nobody answered in ten minutes: it was refused"
		}
		writeError(w, http.StatusConflict, msg)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.recordApproval(r.Context(), a, &p.UserID, p.actorKind(), action, map[string]any{"on": on})
	go s.pushWaiting(context.WithoutCancel(r.Context()), a.UserID)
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
	as, err := s.store.approvals(ctx, `a.state='waiting' AND a.expires_at > now()`)
	if err != nil {
		return err
	}
	for _, a := range as {
		n := Need{ID: "approval:" + a.ID.String(), Rank: needBroken, Title: a.Asker + " wants to " + a.What, Detail: strings.Join(a.said(), " · "), Since: a.CreatedAt,
			Action:  NeedAction{Label: "Look", Place: "approval", Target: a.ID.String(), ProjectID: a.ProjectID, EnvironmentID: a.EnvironmentID, ServiceID: a.ServiceID},
			answers: &approvalAnswerer{user: a.UserID, project: a.ProjectID, role: a.Role}}
		if a.EnvironmentID != nil {
			n.Where = sc.where(*a.EnvironmentID)
		} else if a.ProjectID != nil {
			n.Where = sc.projects[*a.ProjectID].Name
		}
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

// pushQuestion tells the person whose token asks, on their phones. They get one notification at a
// time: while one of their questions waits that a phone was told about, more of them add rows to the
// list and make no sound. One whose token was revoked counts until its ten minutes are over: tokens
// made and revoked in a loop are the same storm. A storm of calls is one notification.
func (s *Server) pushQuestion(ctx context.Context, a approval) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tag, err := s.store.db.Exec(ctx, `UPDATE approvals SET notified_at=now() WHERE id=$1 AND state='waiting' AND notified_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM approvals o WHERE o.user_id=$2 AND o.id<>$1 AND o.state IN ('waiting','expired') AND o.expires_at > now() AND o.notified_at IS NOT NULL)`, a.ID, a.UserID)
	if err != nil {
		s.log.Warn("approvals: notify", "err", err)
		return
	}
	if tag.RowsAffected() == 0 {
		return
	}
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
	id := a.ID
	payload := phonePayload{V: 1, Type: "approval.waiting", Severity: "critical", Title: a.Asker + " asks for your yes",
		Body: truncate(capital(a.What)+"\n"+strings.Join(a.said(), " · "), 600), Time: a.CreatedAt, Installation: install,
		Project: a.ProjectID, Environment: a.EnvironmentID, Service: a.ServiceID, Approval: &id}
	for _, p := range phones {
		// Whatever events a phone chose, and whichever projects: this is a question to its person.
		if p.UserID != a.UserID {
			continue
		}
		msg := ""
		if err := s.pushPhone(ctx, p, payload, "approvals", true); err != nil {
			msg = err.Error()
			s.log.Warn("approvals: phone notification failed", "device", p.DeviceID, "err", err)
		}
		s.store.recordPhoneDelivery(ctx, p.DeviceID, msg)
	}
}

// pushWaiting sends a person's next question that waits, after one was answered or ended.
func (s *Server) pushWaiting(ctx context.Context, user uuid.UUID) {
	as, err := s.store.approvals(ctx, `a.user_id=$1 AND a.state='waiting' AND a.expires_at > now() AND a.notified_at IS NULL ORDER BY a.created_at LIMIT 1`, user)
	if err == nil && len(as) == 1 {
		s.pushQuestion(ctx, as[0])
	}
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
