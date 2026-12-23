package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// Every route named as long work exists: a renamed one would start work the move then breaks off.
func TestLongWorkRoutesExist(t *testing.T) {
	have := map[string]bool{}
	for _, r := range declaredRoutes {
		have[r.Method+" "+r.Path] = true
	}
	for r := range longWork {
		if !have[r] {
			t.Errorf("no route %s", r)
		}
	}
}

func TestNothingLongStartsWhileHeld(t *testing.T) {
	s := &Server{}
	long := route{Method: http.MethodPost, Path: "/services/{serviceID}/backups"}
	end, ok := s.beginLong(httptest.NewRecorder(), long)
	if !ok || s.longRequests.Load() != 1 {
		t.Fatal("refused, or not counted, while nothing moves")
	}
	end()
	s.holdUntil.Store(time.Now().Add(time.Minute).UnixNano())
	w := httptest.NewRecorder()
	if _, ok := s.beginLong(w, long); ok || w.Code != http.StatusConflict || s.longRequests.Load() != 0 {
		t.Fatalf("started while held: %d, %d", w.Code, s.longRequests.Load())
	}
	if _, ok := s.beginLong(httptest.NewRecorder(), route{Method: http.MethodPatch, Path: "/services/{serviceID}"}); !ok {
		t.Fatal("an ordinary change was refused")
	}
	s.holdUntil.Store(time.Now().Add(-time.Second).UnixNano())
	if s.held() {
		t.Fatal("still held after the mover went silent")
	}
}

// The mover's go-ahead and a person's cancel cannot both win (ADR 0115).
func TestCancelOrSwitchNotBoth(t *testing.T) {
	st := newTestStore(t)
	ctx := t.Context()
	s := New(Config{Version: "v0.0.0-test"}, st.db.Pool, st.box, http.NotFoundHandler(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.homeNow.Store(&homeSetting{})
	owner, _, err := st.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	from, err := st.CreateNode(ctx, "small", []byte("a"), true)
	if err != nil {
		t.Fatal(err)
	}
	to, err := st.CreateNode(ctx, "big", []byte("b"), true)
	if err != nil {
		t.Fatal(err)
	}
	begin := func() {
		t.Helper()
		if err := st.SetSetting(ctx, settingHomeMove, homeMoveRecord{HomeMove: HomeMove{Attempt: "one", FromID: from.ID, ToID: to.ID, State: homeMoveRunning, Step: "check", UpdatedAt: time.Now()},
			Token: tokenSum("token"), Term: 1}); err != nil {
			t.Fatal(err)
		}
	}
	report := func(token string, in protocol.HomeMoverReport) (int, protocol.HomeMoverAnswer) {
		t.Helper()
		b, _ := json.Marshal(in)
		r := httptest.NewRequest(http.MethodPost, "/api/home/move", strings.NewReader(string(b)))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.homeMoverReport(w, r)
		var a protocol.HomeMoverAnswer
		_ = json.Unmarshal(w.Body.Bytes(), &a)
		return w.Code, a
	}
	cancel := func() int {
		w := httptest.NewRecorder()
		s.cancelHomeMove(w, httptest.NewRequest(http.MethodPost, "/", nil).WithContext(context.WithValue(ctx, userKey, &Principal{Kind: "session", UserID: owner.ID})))
		return w.Code
	}
	state := func() HomeMove {
		t.Helper()
		m, _, err := s.homeMove(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return m.HomeMove
	}

	begin()
	if c, _ := report("wrong", protocol.HomeMoverReport{Attempt: "one", Step: "prepare"}); c != http.StatusGone {
		t.Fatalf("a wrong token: %d", c)
	}
	if c, _ := report("token", protocol.HomeMoverReport{Attempt: "two", Step: "prepare"}); c != http.StatusGone {
		t.Fatalf("another attempt: %d", c)
	}
	if c, a := report("token", protocol.HomeMoverReport{Attempt: "one", Step: "prepare", Detail: "Buckets", Percent: 40}); c != 200 || a.Cancelled {
		t.Fatalf("a report: %d %+v", c, a)
	}
	if m := state(); m.Detail != "Buckets" || m.Percent != 40 {
		t.Fatalf("%+v", m)
	}
	if !s.upgradeUnderWay(ctx) {
		t.Error("an update may start beside a move")
	}
	// Cancelled first: the mover is told, and does not get its go-ahead.
	if c := cancel(); c != http.StatusNoContent {
		t.Fatalf("cancel: %d", c)
	}
	if _, a := report("token", protocol.HomeMoverReport{Attempt: "one", Step: "hold", Hold: true}); !a.Cancelled || a.Held {
		t.Fatalf("after a cancel: %+v", a)
	}
	// Work under way: it waits, and can still be cancelled.
	begin()
	s.longRequests.Store(1)
	if _, a := report("token", protocol.HomeMoverReport{Attempt: "one", Step: "hold", Hold: true}); !a.Held || len(a.WaitsFor) != 1 {
		t.Fatalf("work under way: %+v", a)
	}
	if m := state(); m.Step != "hold" {
		t.Fatalf("step %q", m.Step)
	}
	s.longRequests.Store(0)
	// The go-ahead first: the cancel comes too late.
	if _, a := report("token", protocol.HomeMoverReport{Attempt: "one", Step: "hold", Hold: true}); !a.Held || len(a.WaitsFor) != 0 {
		t.Fatalf("nothing under way: %+v", a)
	}
	if c := cancel(); c != http.StatusConflict {
		t.Fatalf("a cancel after the go-ahead: %d", c)
	}
	if _, a := report("token", protocol.HomeMoverReport{Attempt: "one", Step: "switch", Error: "the line was cut"}); a.Cancelled {
		t.Fatalf("%+v", a)
	}
	if m := state(); m.State != homeMoveFailed || m.Error != "the line was cut" || s.held() {
		t.Fatalf("%+v, held %v", m, s.held())
	}

	// A mover that is gone for good does not keep updates away for ever.
	begin()
	if _, err := st.db.Exec(ctx, `UPDATE settings SET value = jsonb_set(value, '{updatedAt}', to_jsonb($2::text)) WHERE key = $1`, settingHomeMove, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	s.startedAt = time.Now().Add(-time.Hour)
	s.tendHomeMove(ctx)
	if m := state(); m.State != homeMoveFailed {
		t.Fatalf("a silent move: %+v", m)
	}
}

// After a move the old home's server leads on to the new one, whatever name or address a visitor or a
// server still has; the new one answers itself (ADR 0115).
func TestAFormerHomeLeadsToTheNewOne(t *testing.T) {
	st := newTestStore(t)
	ctx := t.Context()
	var nodes []Node
	for i, name := range []string{"small", "big", "third"} {
		n, err := st.CreateNode(ctx, name, hashToken(name), true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.SetNodeMesh(ctx, n.ID, fmt.Sprintf("%043d=", i+1), fmt.Sprintf("192.0.2.%d:51820", i+1)); err != nil {
			t.Fatal(err)
		}
		n, _ = st.GetNode(ctx, n.ID)
		nodes = append(nodes, n)
	}
	small, big, third := nodes[0], nodes[1], nodes[2]
	s := newDomainsServer(t, st, "panel.example.com", "apps.example.com")
	s.cfg.BootstrapNodeName, s.cfg.StorageAdminToken = "big", "token"
	if err := st.SetSetting(ctx, settingHome, homeSetting{Term: 1, From: &small.ID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if !s.loadDomains(ctx) || !s.loadDoor(ctx) || !s.loadHome(ctx) {
		t.Fatal("settings not loaded")
	}
	if err := s.settleHome(ctx); err != nil {
		t.Fatal(err)
	}
	h := s.home()
	if h.Fresh || h.MovedAt == nil || h.TCPNode == nil || *h.TCPNode != small.ID || !slices.Equal(h.Former, []uuid.UUID{small.ID}) || !slices.Equal(h.Copies, []uuid.UUID{small.ID}) {
		t.Fatalf("%+v", h)
	}
	up := func(n Node, host string) string {
		t.Helper()
		ds, err := s.desiredState(ctx, n.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range ds.Routes {
			if r.Host == host {
				return strings.Join(r.Upstreams, ",")
			}
		}
		return ""
	}
	door := fmt.Sprintf("10.127.0.%d:%d", *big.MeshIndex, protocol.HomeDoorPort)
	for _, n := range []Node{small, third} {
		if got := up(n, "panel.example.com"); got != door {
			t.Errorf("the dashboard on %s leads to %q, want %q", n.Name, got, door)
		}
	}
	if got := up(big, "panel.example.com"); got == "" || got == door {
		t.Errorf("the dashboard on the home leads to %q", got)
	}
	for n, want := range map[*Node]string{&small: door, &big: "", &third: ""} {
		if ds, err := s.desiredState(ctx, n.ID); err != nil || ds.HomeDoor != want {
			t.Errorf("%s passes on to %q (%v), want %q", n.Name, ds.HomeDoor, err, want)
		}
	}
	if err := s.forgetFormerHome(ctx, small.ID); err != nil {
		t.Fatal(err)
	}
	if h := s.home(); h.TCPNode != nil || len(h.Former)+len(h.Copies) != 0 || h.Term != 1 {
		t.Fatalf("after removing the old server: %+v", h)
	}
}
