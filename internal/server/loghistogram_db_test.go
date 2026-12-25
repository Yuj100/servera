package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The bars of the histogram stand on round times, and the first one counts its whole step.
func TestLogHistogramStandsOnRoundTimes(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, ws, err := store.CreateOwner(ctx, "histogram@example.com", "Owner", hashPassword("secret-pass-123"))
	if err != nil {
		t.Fatal(err)
	}
	proj, env, err := store.CreateProject(ctx, ws.ID, "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := store.CreateService(ctx, NewService{ProjectID: proj.ID, Name: "api", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	sess := "histogram-sess-" + uuid.NewString()
	if err := store.CreateSession(ctx, hashToken(sess), owner.ID, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: "v-test", PanelDomain: "servera.test"},
		loginLimiter: newLimiter(100, time.Minute), accountLimiter: newLimiter(100, time.Minute),
	}
	noon := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	for _, l := range []struct {
		after time.Duration
		level string
	}{
		{5 * time.Second, LevelInfo}, // before the range, in its first minute
		{40 * time.Second, LevelError},
		{61 * time.Second, LevelInfo},
		{59 * time.Minute, LevelWarn},
		{2 * time.Hour, LevelInfo}, // after it
	} {
		if _, err := store.db.Exec(ctx, `INSERT INTO service_logs (ts, environment_id, service_id, stream, level, message) VALUES ($1,$2,$3,'stdout',$4,'x')`,
			noon.Add(l.after), env.ID, svc.ID, l.level); err != nil {
			t.Fatal(err)
		}
	}
	histogram := func(steps string) logHistogramResponse {
		t.Helper()
		q := url.Values{"environment": {env.ID.String()}, "from": {noon.Add(30 * time.Second).Format(time.RFC3339)}, "until": {noon.Add(time.Hour).Format(time.RFC3339)}}
		if steps != "" {
			q.Set("steps", steps)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+proj.ID.String()+"/logs/histogram?"+q.Encode(), nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		var got logHistogramResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := histogram("")
	if got.Step != "1m0s" || len(got.Buckets) != 60 {
		t.Fatalf("got %d steps of %s, want 60 of 1m0s", len(got.Buckets), got.Step)
	}
	for i, want := range map[int]logHistogramBucket{
		0:  {TS: noon, Error: 1, Info: 1},
		1:  {TS: noon.Add(time.Minute), Info: 1},
		59: {TS: noon.Add(59 * time.Minute), Warn: 1},
	} {
		b := got.Buckets[i]
		if !b.TS.Equal(want.TS) || b.Error != want.Error || b.Warn != want.Warn || b.Info != want.Info {
			t.Errorf("step %d: got %+v, want %+v", i, b, want)
		}
	}
	// The dashboard asks for as many as its width can hold.
	if finer := histogram("120"); finer.Step != "30s" || len(finer.Buckets) != 119 {
		t.Errorf("got %d steps of %s, want 119 of 30s", len(finer.Buckets), finer.Step)
	}
	// More than the most gives the most, 240; fewer than the least gives the usual.
	if most := histogram("100000"); most.Step != "15s" {
		t.Errorf("got steps of %s for too many, want 15s", most.Step)
	}
	if few := histogram("5"); few.Step != "1m0s" {
		t.Errorf("got steps of %s for too few, want the usual 1m0s", few.Step)
	}
}
