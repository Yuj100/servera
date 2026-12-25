package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/extui"
	"github.com/servera-build/servera/internal/ids"
)

// What an extension calls (docs/architecture/extensions.md). Its token is of a kind of its own: it opens
// the routes here that its permissions name, and no other of Servera's.

const (
	extensionTokenPrefix = "srvx_"
	extensionDoor        = "/api/ext/v1" // for those in development
	extensionContract    = 1             // the version of this API
	extensionPages       = 100
	extensionNeeds       = 3 // at a time
	extensionNotifies    = 5 // a day
)

// extensionRoute is a route of the API for extensions, under /v1 for installed ones and /api/ext/v1 in
// development. It names the permission that opens it, or says why it needs none.
type extensionRoute struct {
	Method     string
	Path       string
	Permission string
	Open       string
	Handler    func(*Server, http.ResponseWriter, *http.Request, *extension)
}

// extensionRoutes are all of them: a permission has its own in a slice beside its code.
var extensionRoutes = slices.Concat(coreExtensionRoutes, extensionServicesRoutes, extensionLogsRoutes, extensionNeedsRoutes,
	extensionVariablesRoutes, extensionBuildsRoutes)

const (
	aboutItself = "it is about the extension itself"
	itsPages    = "its pages show nothing that it was not given"
)

var coreExtensionRoutes = []extensionRoute{
	{Method: http.MethodGet, Path: "/", Open: aboutItself, Handler: (*Server).extensionSelf},
	{Method: http.MethodPost, Path: "/next", Open: aboutItself, Handler: (*Server).extensionNext},
	{Method: http.MethodPost, Path: "/left", Open: aboutItself, Handler: (*Server).extensionSaysLeft},
	{Method: http.MethodPut, Path: "/pages/{page}", Open: itsPages, Handler: (*Server).putExtensionPage},
	{Method: http.MethodDelete, Path: "/pages/{page}", Open: itsPages, Handler: (*Server).deleteExtensionPage},
	{Method: http.MethodPost, Path: "/presses/{pressID}", Open: itsPages, Handler: (*Server).endExtensionPress},
}

// ---- its token ---------------------------------------------------------------------------------

type extensionToken struct {
	ID          uuid.UUID
	ExtensionID uuid.UUID
	CreatedAt   time.Time
	hash        []byte
}

// newExtensionToken makes the token of a deployment, or with an end the one of a development installation.
func (s *Store) newExtensionToken(ctx context.Context, extension uuid.UUID, deployment *uuid.UUID, expires *time.Time) (string, error) {
	token, hash := newToken(extensionTokenPrefix)
	_, err := s.db.Exec(ctx, `INSERT INTO extension_tokens (id, extension_id, token_hash, deployment_id, expires_at) VALUES ($1,$2,$3,$4,$5)`,
		ids.New(), extension, hash, deployment, expires)
	return token, err
}

// extensionByToken finds whose token it is. Inside is where only installed extensions reach: a token of
// a deployment works there while that is live or on its way, one for development only outside.
func (s *Store) extensionByToken(ctx context.Context, hash []byte, inside bool) (extension, extensionToken, error) {
	t := extensionToken{hash: hash}
	err := s.db.QueryRow(ctx, `SELECT t.id, t.extension_id, t.created_at FROM extension_tokens t
		JOIN extensions e ON e.id = t.extension_id
		LEFT JOIN deployments d ON d.id = t.deployment_id
		WHERE t.token_hash = $1 AND (t.expires_at IS NULL OR t.expires_at > now())
			AND CASE WHEN $2 THEN NOT e.development AND d.status = ANY($3)
				ELSE e.development AND t.deployment_id IS NULL AND t.expires_at IS NOT NULL END`,
		hash, inside, inUseStatuses()).Scan(&t.ID, &t.ExtensionID, &t.CreatedAt)
	if err != nil {
		return extension{}, t, mapErr(err)
	}
	e, err := s.Extension(ctx, t.ExtensionID)
	return e, t, err
}

func isExtensionToken(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token, ok && strings.HasPrefix(token, extensionTokenPrefix)
}

// refuseExtensions keeps an extension's token out of everything that is not made for extensions, also
// where nobody has to sign in.
func refuseExtensions(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, is := isExtensionToken(r); is && !strings.HasPrefix(r.URL.Path, extensionDoor) {
			writeError(w, http.StatusUnauthorized, "this is the token of an extension, which only opens the routes for extensions")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type extensionTokenKey struct{}

func (s *Server) authenticateExtension(r *http.Request, inside bool) (extension, extensionToken, error) {
	token, ok := isExtensionToken(r)
	if !ok {
		return extension{}, extensionToken{}, errNoExtension
	}
	e, t, err := s.store.extensionByToken(r.Context(), hashToken(token), inside)
	if errors.Is(err, ErrNotFound) {
		err = errNoExtension
	}
	return e, t, err
}

var errNoExtension = &extensionError{Status: http.StatusUnauthorized, Code: "token", Message: "This is no token of an extension that works here"}

// ---- errors ------------------------------------------------------------------------------------

// extensionError is what an extension is told: a code for the program, a sentence for its author, and for
// a page the place that is wrong.
type extensionError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

func (e *extensionError) Error() string { return e.Message }

// failExtension answers a call of an extension with what went wrong.
func (s *Server) failExtension(w http.ResponseWriter, err error) {
	var said *extensionError
	var page *extui.Problem
	var invalid validationError
	var conflict conflictError
	switch {
	case errors.As(err, &said):
	case errors.As(err, &page):
		said = &extensionError{Status: http.StatusUnprocessableEntity, Code: "page", Message: page.Says, Path: page.Path}
	case errors.As(err, &invalid):
		said = &extensionError{Status: http.StatusUnprocessableEntity, Code: "invalid", Message: invalid.Error()}
	case errors.As(err, &conflict):
		said = &extensionError{Status: http.StatusConflict, Code: "conflict", Message: conflict.Error()}
	case errors.Is(err, ErrNotFound):
		said = &extensionError{Status: http.StatusNotFound, Code: "not-found", Message: "There is no such thing"}
	case errors.Is(err, context.Canceled): // it hung up, or this control plane stops
		w.Header().Set("Retry-After", "2")
		said = &extensionError{Status: http.StatusServiceUnavailable, Code: "stopping", Message: "Servera is starting anew"}
	default:
		s.log.Error("a call of an extension failed", "err", err)
		said = &extensionError{Status: http.StatusInternalServerError, Code: "failed", Message: "Servera could not do this"}
	}
	writeJSON(w, said.Status, map[string]*extensionError{"error": said})
}

// tooMany refuses a call past a limit, and says when to come again.
func (s *Server) tooMany(w http.ResponseWriter, after time.Duration, format string, args ...any) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(after.Seconds())))))
	s.failExtension(w, &extensionError{Status: http.StatusTooManyRequests, Code: "limit", Message: fmt.Sprintf(format, args...)})
}

// ---- the door ----------------------------------------------------------------------------------

// extensionInside is the API for installed extensions, at api.extensions.servera.internal/v1.
func (s *Server) extensionInside() http.Handler {
	r := chi.NewRouter()
	r.Mount("/v1", s.extensionRouter(true))
	return r
}

// extensionRouter is the API for extensions: for the installed ones inside, or for those in development.
func (s *Server) extensionRouter(inside bool) chi.Router {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tooOften := func(left time.Duration) { s.tooMany(w, left, "At most %d calls a minute", extensionCalls) }
			token, _ := isExtensionToken(r)
			if left := s.extensions.resting(hashToken(token)); left > 0 {
				tooOften(left)
				return
			}
			e, t, err := s.authenticateExtension(r, inside)
			if err != nil {
				s.failExtension(w, err)
				return
			}
			l := s.extensions.line(e.ID)
			if !l.enter() {
				s.tooMany(w, time.Second, "At most %d calls at a time", extensionAtOnce)
				return
			}
			defer l.leave()
			if !l.calls.allow("") {
				left := l.calls.wait("")
				s.extensions.rest(t.hash, left)
				tooOften(left)
				return
			}
			ctx := context.WithValue(withExtension(r.Context(), &e), extensionTokenKey{}, t)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { s.failExtension(w, ErrNotFound) })
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) { s.failExtension(w, ErrNotFound) })
	for _, rt := range extensionRoutes {
		r.Method(rt.Method, rt.Path, extensionHandler{s, rt})
	}
	return r
}

type extensionKey struct{}

func withExtension(ctx context.Context, e *extension) context.Context {
	return context.WithValue(ctx, extensionKey{}, e)
}

type extensionHandler struct {
	s  *Server
	rt extensionRoute
}

func (h extensionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e := r.Context().Value(extensionKey{}).(*extension)
	if h.rt.Permission != "" && !e.may(h.rt.Permission) {
		h.s.failExtension(w, notPermitted(h.rt.Permission))
		return
	}
	h.rt.Handler(h.s, w, r, e)
}

// ---- GET / -------------------------------------------------------------------------------------

// extensionProject is a project as extensions and the pages about them name it.
type extensionProject struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type extensionSelfAnswer struct {
	ID          uuid.UUID          `json:"id"` // its installation here, the same after an update
	Servera     string             `json:"servera"`
	Contract    int                `json:"contract"`
	Level       int                `json:"level"`
	Name        string             `json:"name"`
	Permissions []string           `json:"permissions"`
	Projects    []extensionProject `json:"projects"`
	PublicURL   string             `json:"publicUrl"`
	Limits      map[string]int     `json:"limits"`
}

func (s *Server) extensionSelf(w http.ResponseWriter, r *http.Request, e *extension) {
	projects, err := s.store.extensionProjects(r.Context(), e.Projects)
	if err != nil {
		s.failExtension(w, err)
		return
	}
	writeJSON(w, http.StatusOK, extensionSelfAnswer{ID: e.ID, Servera: s.cfg.Version, Contract: extensionContract, Level: extui.Level, Name: e.Name,
		Permissions: e.Permissions, Projects: projects, PublicURL: s.extensionPublicURL(r.Context(), e),
		Limits: map[string]int{"callsPerMinute": extensionCalls, "callsAtOnce": extensionAtOnce, "pageWritesPerMinute": extensionWrites, "pages": extensionPages,
			"pageBytes": extui.MaxPage, "needs": extensionNeeds, "notificationsPerDay": extensionNotifies}})
}

// extensionProjects names projects; those that were deleted are left out.
func (s *Store) extensionProjects(ctx context.Context, of []uuid.UUID) ([]extensionProject, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name FROM projects WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY lower(name), id`, of)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]extensionProject{}, rows, func(r pgx.CollectableRow) (extensionProject, error) {
		var p extensionProject
		return p, r.Scan(&p.ID, &p.Name)
	})
}

// extensionsWhere are the ids of the extensions that a condition on their row holds for.
func (s *Store) extensionsWhere(ctx context.Context, where string, args ...any) ([]uuid.UUID, error) {
	rows, err := s.db.Query(ctx, `SELECT id FROM extensions WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ---- POST /next --------------------------------------------------------------------------------

type extensionNextRequest struct {
	After string `json:"after"`
	Wait  *int   `json:"wait"` // seconds; the longest when it says nothing
}

type extensionNextAnswer struct {
	Cursor  string           `json:"cursor"`
	Changed []string         `json:"changed"`
	Leaving bool             `json:"leaving"`
	Presses []extensionPress `json:"presses"`
}

// extensionPress is a press as the extension gets it, once.
type extensionPress struct {
	ID     uuid.UUID       `json:"id"`
	Page   string          `json:"page"`
	Action string          `json:"action"`
	Block  string          `json:"block"`
	Row    string          `json:"row"`
	Input  map[string]any  `json:"input"`
	By     extensionPerson `json:"by"`
	At     time.Time       `json:"at"`
}

type extensionPerson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// POST /next: answers when something waits for the extension, and otherwise after a while. No database
// connection is held meanwhile.
func (s *Server) extensionNext(w http.ResponseWriter, r *http.Request, e *extension) {
	in := extensionNextRequest{}
	if err := decode(r, &in); err != nil && r.ContentLength != 0 {
		s.failExtension(w, err)
		return
	}
	// Read to its end, or nobody notices when the caller hangs up, and what is pressed goes to a closed connection.
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
	wait := extensionWait
	if in.Wait != nil {
		wait = time.Duration(min(max(0, *in.Wait), int(extensionWait/time.Second))) * time.Second
	}
	ctx := r.Context()
	tok := ctx.Value(extensionTokenKey{}).(extensionToken)
	l := s.extensions.line(e.ID)
	turn := l.begin(tok)
	defer func() { l.end(turn) }()
	if !turn.aside {
		s.extensionHeard(ctx, e, l)
	}
	over := time.NewTimer(wait)
	defer over.Stop()
	after, late, gathered := in.After, false, false
	for {
		if turn.aside && !late && s.extensionLeadEnded(ctx, l, !e.Development) { // such as an update that failed
			if turn = l.begin(tok); !turn.aside {
				s.extensionHeard(ctx, e, l)
			}
		}
		news := l.news(turn, after)
		if news.ended || turn.aside && late {
			writeJSON(w, http.StatusOK, extensionNextAnswer{Cursor: after, Changed: []string{}, Presses: []extensionPress{}})
			return
		}
		if news.due || late {
			// As it is now: its permissions may have changed while it waited, or its deployment ended.
			now, _, err := s.store.extensionByToken(ctx, tok.hash, !e.Development)
			if errors.Is(err, ErrNotFound) {
				err = errNoExtension
			}
			if err != nil {
				s.failExtension(w, err)
				return
			}
			out := extensionNextAnswer{Cursor: news.cursor, Changed: []string{}, Leaving: now.State == "leaving"}
			for _, topic := range extensionTopics {
				if now.hears(topic) && news.topics(topic) {
					out.Changed = append(out.Changed, topic)
				}
			}
			if out.Presses, err = s.takePresses(ctx, &now, l, turn); err != nil {
				s.failExtension(w, err)
				return
			}
			if len(out.Changed) > 0 && len(out.Presses) == 0 && !late && !gathered && !news.unknown && !out.Leaving {
				gathered = true
				select {
				case <-ctx.Done():
					s.failExtension(w, ctx.Err())
					return
				case <-over.C:
					late = true
				case <-time.After(extensionGathers):
				}
				continue
			}
			if late || news.unknown || len(out.Changed) > 0 || len(out.Presses) > 0 || out.Leaving && news.topics("") {
				writeJSON(w, http.StatusOK, out)
				return
			}
			after = news.cursor // what changed is not for it to hear
		}
		select {
		case <-ctx.Done():
			s.failExtension(w, ctx.Err())
			return
		case <-news.wake:
		case <-over.C:
			late = true
		}
	}
}

// extensionLeadEnded says whether the deployment that an older one steps aside for is over.
func (s *Server) extensionLeadEnded(ctx context.Context, l *extensionLine, inside bool) bool {
	lead := l.leader()
	if _, _, err := s.store.extensionByToken(ctx, lead.hash, inside); !errors.Is(err, ErrNotFound) {
		return false
	}
	l.deposed(lead)
	return true
}

func notPermitted(permission string) error {
	return &extensionError{Status: http.StatusForbidden, Code: "permission", Message: fmt.Sprintf("It was not given the permission %q", permission)}
}

// POST /left: it has cleaned up, and nothing of it is needed any more.
func (s *Server) extensionSaysLeft(w http.ResponseWriter, r *http.Request, e *extension) {
	if e.State != "leaving" {
		s.failExtension(w, &extensionError{Status: http.StatusConflict, Code: "not-leaving", Message: "Nobody asked it to leave"})
		return
	}
	servers, err := s.store.extensionServersLeft(r.Context(), e.ID)
	if err == nil && len(servers) > 0 {
		err = &extensionError{Status: http.StatusConflict, Code: "servers", Message: "It still has build servers: delete them where they were ordered, and here"}
	}
	if err == nil {
		err = s.extensionLeft(context.WithoutCancel(r.Context()), e)
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- its pages ---------------------------------------------------------------------------------

// extensionRules are what an extension's pages may lead to: the hosts of its file, and its own address.
func (s *Server) extensionRules(ctx context.Context, e *extension) extui.Rules {
	rules := extui.Rules{Links: slices.Clone(e.Links)}
	if _, host, ok := strings.Cut(s.extensionPublicURL(ctx, e), "://"); ok {
		rules.Links = append(rules.Links, strings.ToLower(strings.TrimSuffix(host, "/")))
	}
	return rules
}

// PUT /pages/{page}
func (s *Server) putExtensionPage(w http.ResponseWriter, r *http.Request, e *extension) {
	if !s.writesPage(w, e) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, extui.MaxPage+1))
	if err != nil {
		s.failExtension(w, validationError{err})
		return
	}
	id := chiParam(r, "page")
	page, err := extui.Parse(id, raw, s.extensionRules(r.Context(), e))
	if err != nil {
		s.failExtension(w, err)
		return
	}
	var changed bool
	err = s.store.atomically(r.Context(), func(ctx context.Context) error {
		changed, err = s.store.saveExtensionPages(ctx, e.ID, map[string]*extui.Page{id: page})
		return err
	})
	s.pageWritten(w, e, changed, err)
}

// DELETE /pages/{page}
func (s *Server) deleteExtensionPage(w http.ResponseWriter, r *http.Request, e *extension) {
	if !s.writesPage(w, e) {
		return
	}
	tag, err := s.store.db.Exec(r.Context(), `DELETE FROM extension_pages WHERE extension_id=$1 AND place='extension' AND page=$2`, e.ID, chiParam(r, "page"))
	s.pageWritten(w, e, tag.RowsAffected() > 0, err)
}

func (s *Server) writesPage(w http.ResponseWriter, e *extension) bool {
	l := s.extensions.line(e.ID)
	if l.writes.allow("") {
		return true
	}
	s.tooMany(w, l.writes.wait(""), "At most %d writes of pages a minute", extensionWrites)
	return false
}

func (s *Server) pageWritten(w http.ResponseWriter, e *extension, changed bool, err error) {
	switch {
	case errors.Is(err, errTooManyPages):
		s.tooMany(w, time.Minute, "%s", err)
		return
	case err != nil:
		s.failExtension(w, err)
		return
	case changed:
		s.publishExtension(e.ID, extensionPageChanged)
	}
	w.WriteHeader(http.StatusNoContent)
}

const extensionPageChanged = "extension.page"

var errTooManyPages = fmt.Errorf("at most %d pages: delete one first", extensionPages)

// saveExtensionPages stores pages that were checked, in a transaction of the caller, and says whether any
// is another than before.
func (s *Store) saveExtensionPages(ctx context.Context, id uuid.UUID, pages map[string]*extui.Page) (changed bool, err error) {
	// One at a time for an extension, or two could both find room for the last page.
	if _, err := s.db.Exec(ctx, `SELECT 1 FROM extensions WHERE id=$1 FOR NO KEY UPDATE`, id); err != nil {
		return false, err
	}
	for name, page := range pages {
		document, err := json.Marshal(page)
		if err != nil {
			return false, err
		}
		tag, err := s.db.Exec(ctx, `INSERT INTO extension_pages (extension_id, page, document) VALUES ($1,$2,$3)
			ON CONFLICT (extension_id, place, page) DO UPDATE SET document=EXCLUDED.document, updated_at=now() WHERE extension_pages.document <> EXCLUDED.document`,
			id, name, string(document))
		if err != nil {
			return false, err
		}
		changed = changed || tag.RowsAffected() > 0
	}
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM extension_pages WHERE extension_id=$1`, id).Scan(&n); err != nil {
		return false, err
	}
	if n > extensionPages {
		return false, errTooManyPages
	}
	return changed, nil
}

// ---- how a press ended -------------------------------------------------------------------------

type endPressRequest struct {
	Result string                     `json:"result"`
	Say    string                     `json:"say"`
	Errors map[string]string          `json:"errors"`
	Pages  map[string]json.RawMessage `json:"pages"`
	Open   string                     `json:"open"`
}

func (in *endPressRequest) check() error {
	if in.Result != pressDone && in.Result != pressFailed {
		return &extensionError{Status: http.StatusUnprocessableEntity, Code: "invalid", Message: `must be "done" or "failed"`, Path: "result"}
	}
	if err := extui.Said("say", in.Say); err != nil {
		return err
	}
	if in.Result == pressFailed && in.Say == "" && len(in.Errors) == 0 {
		return &extui.Problem{Path: "say", Says: "must say why it failed"}
	}
	if in.Result == pressDone && len(in.Errors) > 0 {
		return &extui.Problem{Path: "errors", Says: `is for "failed"`}
	}
	if len(in.Errors) > 8 {
		return &extui.Problem{Path: "errors", Says: "has more than a dialog has fields"}
	}
	for field, says := range in.Errors {
		if err := errors.Join(extui.Said("errors", field), extui.Said("errors."+field, says)); err != nil {
			return err
		}
	}
	if in.Open != "" && !extui.PageID(in.Open) {
		return &extui.Problem{Path: "open", Says: "is no name of a page"}
	}
	return nil
}

// POST /presses/{pressID}: how a press ended. The pages it changed are stored with it: nobody reads "done"
// beside the page from before.
func (s *Server) endExtensionPress(w http.ResponseWriter, r *http.Request, e *extension) {
	id, err := uuidParam(r, "pressID")
	if err != nil {
		s.failExtension(w, err)
		return
	}
	var in endPressRequest
	if err = decode(r, &in); err == nil {
		err = in.check()
	}
	if err != nil {
		s.failExtension(w, err)
		return
	}
	rules, pages := s.extensionRules(r.Context(), e), map[string]*extui.Page{}
	for name, raw := range in.Pages {
		page, err := extui.Parse(name, raw, rules)
		if err != nil {
			var p *extui.Problem
			if errors.As(err, &p) {
				at := "pages." + name
				if p.Path != "" {
					at += "." + p.Path
				}
				err = &extui.Problem{Path: at, Says: p.Says}
			}
			s.failExtension(w, err)
			return
		}
		pages[name] = page
	}
	var changed bool
	err = s.store.atomically(r.Context(), func(ctx context.Context) error {
		if changed, err = s.store.saveExtensionPages(ctx, e.ID, pages); err != nil {
			return err
		}
		return s.store.endPress(ctx, e.ID, id, &in)
	})
	if err == nil {
		s.publishExtension(e.ID, extensionPressChanged)
	}
	s.pageWritten(w, e, changed, err)
}
