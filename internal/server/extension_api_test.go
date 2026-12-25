package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/extui"
)

// Every route for extensions says what opens it: a permission there is, or why it needs none.
func TestExtensionRoutesNameTheirPermission(t *testing.T) {
	seen := map[string]bool{}
	for _, rt := range extensionRoutes {
		key := rt.Method + " " + rt.Path
		if seen[key] {
			t.Errorf("%s is there twice", key)
		}
		seen[key] = true
		_, known := extensionPermissions[rt.Permission]
		if known == (rt.Open != "") {
			t.Errorf("%s: permission %q, open because %q: it needs exactly one of them", key, rt.Permission, rt.Open)
		}
	}
	mounted := 0
	_ = chi.Walk((&Server{}).extensionRouter(true), func(method, path string, h http.Handler, _ ...func(http.Handler) http.Handler) error {
		mounted++
		if _, ok := h.(extensionHandler); !ok || !seen[method+" "+path] {
			t.Errorf("%s %s is not from the table", method, path)
		}
		return nil
	})
	if mounted != len(extensionRoutes) {
		t.Errorf("%d routes are mounted, of %d", mounted, len(extensionRoutes))
	}
}

// An extension without a permission is refused the routes that name it, whatever it asks.
func TestExtensionPermissionIsAsked(t *testing.T) {
	for permission := range extensionPermissions {
		reached := false
		h := extensionHandler{&Server{}, extensionRoute{Permission: permission, Handler: func(*Server, http.ResponseWriter, *http.Request, *extension) { reached = true }}}
		for _, has := range []bool{false, true} {
			e := &extension{}
			if has {
				e.Permissions = []string{permission}
			}
			rec := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			h.ServeHTTP(rec, r.WithContext(withExtension(r.Context(), e)))
			if reached != has || !has && (rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"permission"`)) {
				t.Errorf("%s, given %v: reached %v, %d %s", permission, has, reached, rec.Code, rec.Body)
			}
		}
	}
}

func seenOf(p *extui.Page, action string) string { return extui.Seen(p, action, "", "") }

func TestExtensionState(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	for _, c := range []struct {
		name    string
		e       extension
		heard   *time.Time
		answers bool
		runs    extensionRunning
		want    string
	}{
		{"it answers", extension{}, ago(time.Second), true, extensionRunning{liveAt: ago(time.Hour)}, "success Running"},
		{"an update is on its way, the old one answers", extension{}, ago(time.Second), true, extensionRunning{liveAt: ago(time.Hour), coming: true}, "success Running"},
		{"an update did not start, the old one answers", extension{Version: "2.0.0"}, ago(time.Second), true, extensionRunning{liveAt: ago(time.Hour), failed: true}, "warning 2.0.0 did not start"},
		{"and the old one is on its way back", extension{Version: "1.0.0"}, ago(time.Second), true, extensionRunning{failed: true, coming: true}, "warning 1.0.0 did not start"},
		{"the first did not start", extension{Version: "1.0.0"}, nil, false, extensionRunning{failed: true}, "danger Down"},
		{"its first deployment", extension{}, nil, false, extensionRunning{coming: true}, "warning, busy Starting"},
		{"just live, not heard from yet", extension{}, nil, false, extensionRunning{liveAt: ago(time.Minute)}, "warning, busy Starting"},
		{"live and silent", extension{}, ago(5 * time.Minute), false, extensionRunning{liveAt: ago(time.Hour)}, "warning Last heard from 5 min ago"},
		{"live and never heard from", extension{}, nil, false, extensionRunning{liveAt: ago(time.Hour)}, "warning Not heard from yet"},
		{"nothing runs", extension{}, ago(time.Hour), false, extensionRunning{}, "danger Down"},
		{"leaving, still answering", extension{State: "leaving"}, ago(time.Second), true, extensionRunning{liveAt: ago(time.Hour)}, "warning, busy Leaving"},
		{"development, not started", extension{Development: true}, nil, false, extensionRunning{}, "neutral Not heard from yet"},
		{"development, laptop closed", extension{Development: true}, ago(3 * time.Hour), false, extensionRunning{}, "neutral Last heard from 3 hr ago"},
	} {
		tone, busy, label := extensionState(&c.e, c.heard, c.answers, c.runs, now)
		if busy {
			tone += ", busy"
		}
		if got := tone + " " + label; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A place is known while the control plane that gave it runs. Any other is answered with everything.
func TestExtensionPlaces(t *testing.T) {
	var h extensionHub
	l := h.line(uuid.New())
	turn := l.begin(extensionToken{})
	for _, after := range []string{"", "c_", "c_x_0", "nonsense", "c_" + l.epoch + "_1", "c_" + l.epoch + "_-1", "c_" + l.epoch + "_"} {
		if n := l.news(turn, after); !n.unknown || !n.due || !n.topics(topicServices) {
			t.Errorf("%q is taken for a place", after)
		}
	}
	here := l.news(turn, "").cursor
	if n := l.news(turn, here); n.unknown || n.due || n.topics(topicServices) {
		t.Errorf("something waits at %s: %+v", here, n)
	}
	l.change(topicServices)
	n := l.news(turn, here)
	if n.unknown || !n.due || !n.topics(topicServices) || n.topics(topicVariables) || n.cursor == here {
		t.Errorf("a change is not told: %+v", n)
	}
	if again := l.news(turn, n.cursor); again.due {
		t.Error("a change is told twice")
	}
	// Asked again from the older place, because the answer was lost, it is told again.
	if again := l.news(turn, here); !again.due || !again.topics(topicServices) {
		t.Error("a change whose answer was lost is gone")
	}
}

// While an update is on its way two deployments ask. The older one does not end the call of the newer one,
// and gets nothing that was pressed; it takes over again when the newer one is gone.
func TestOlderDeploymentStepsAside(t *testing.T) {
	var h extensionHub
	l := h.line(uuid.New())
	older, newer := extensionToken{CreatedAt: time.Now().Add(-time.Hour)}, extensionToken{CreatedAt: time.Now()}
	first := l.begin(older)
	second := l.begin(newer)
	third := l.begin(older)
	if !first.ended || second.ended || !third.aside {
		t.Fatalf("first %+v, second %+v, third %+v", first, second, third)
	}
	press := uuid.New()
	l.press(press, nil)
	if got, _ := l.take(third); got != nil {
		t.Error("the older one took a press")
	}
	if got, _ := l.take(first); got != nil {
		t.Error("a call that had ended took a press")
	}
	l.leadAt = time.Now().Add(-extensionSilent)
	if back := l.begin(older); back.aside {
		t.Error("the older one is kept aside though the newer one is gone")
	} else if got, _ := l.take(back); len(got) != 1 || got[0] != press {
		t.Errorf("took %v", got)
	}
}

func TestLimiterSaysWhenToComeAgain(t *testing.T) {
	l := newLimiter(2, time.Minute)
	if l.allow("a"); l.wait("a") != 0 {
		t.Error("it has to wait before the limit")
	}
	l.allow("a")
	if l.allow("a") {
		t.Fatal("past the limit")
	}
	if w := l.wait("a"); w <= 58*time.Second || w > time.Minute {
		t.Errorf("wait %s", w)
	}
}

// The sentences are read where projects are chosen, in a dialog and in the apps: they cannot point at what
// stands around them on one page.
func TestGrantsStandAlone(t *testing.T) {
	for _, g := range extensionGrants(permissionOrder) {
		if strings.Contains(g.Note, "below") || strings.HasPrefix(g.Note, "And ") || g.Projects != strings.Contains(g.Note, "the projects you choose") {
			t.Errorf("%s: %q", g.Title, g.Note)
		}
	}
}
