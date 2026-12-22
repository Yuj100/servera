package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A restore goes on when the one who asked leaves, runs alone, and says how it ended.
func TestRestoresRunToTheirEnd(t *testing.T) {
	var rs restores
	svc, env := uuid.New(), uuid.New()
	if rs.of(svc, env) != nil {
		t.Fatal("nothing was restored yet")
	}
	ctx, leave := context.WithCancel(t.Context())
	started, finish, done := make(chan struct{}), make(chan error), make(chan error)
	go func() {
		done <- rs.run(ctx, svc, env, "backup", nil, func(ctx context.Context) error {
			close(started)
			err := <-finish
			if ctx.Err() != nil {
				t.Error("the restore was cancelled with its request")
			}
			return err
		})
	}()
	<-started
	leave()
	if st := rs.of(svc, env); st == nil || st.Kind != "backup" || st.FinishedAt != nil {
		t.Fatalf("while it runs: %+v", st)
	}
	if err := rs.run(t.Context(), svc, env, "import", nil, func(context.Context) error { t.Error("two at once"); return nil }); !errors.Is(err, errRestoring) {
		t.Fatalf("a second one: %v", err)
	}
	if err := rs.run(t.Context(), svc, uuid.New(), "backup", nil, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("in another environment: %v", err)
	}
	finish <- errors.New("no such extension")
	if err := <-done; err == nil {
		t.Fatal("the error was lost")
	}
	if st := rs.of(svc, env); st.FinishedAt == nil || st.Error != "no such extension" {
		t.Fatalf("after it: %+v", st)
	}
	rs.short(svc, env, nil)
	if st := rs.of(svc, env); st.Short {
		t.Fatalf("one that has ended is not changed: %+v", st)
	}
	reached := time.Date(2026, 12, 22, 5, 54, 50, 0, time.UTC)
	if err := rs.run(t.Context(), svc, env, "moment", nil, func(context.Context) error { rs.short(svc, env, &reached); return nil }); err != nil {
		t.Fatal(err)
	}
	if st := rs.of(svc, env); !st.Short || !st.Reached.Equal(reached) || st.Error != "" {
		t.Fatalf("one that ends before its moment: %+v", st)
	}
	if err := rs.run(t.Context(), svc, env, "import", nil, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if st := rs.of(svc, env); st.Kind != "import" || st.Short || st.Error != "" || st.FinishedAt == nil {
		t.Fatalf("the next one: %+v", st)
	}
}

func TestRestoredName(t *testing.T) {
	at := time.Date(2026, 12, 22, 5, 20, 11, 0, time.UTC)
	for given, want := range map[string]string{
		"":                      "22 Dec 05:20 UTC orders",
		"  08:20 orders ":       "08:20 orders",
		strings.Repeat("ş", 70): strings.Repeat("ş", 64),
	} {
		if got := restoredName(given, Service{Name: "orders"}, at); got != want {
			t.Errorf("%q became %q, want %q", given, got, want)
		}
	}
}

func TestRestoredNameOfARestoredOne(t *testing.T) {
	at := time.Date(2026, 12, 22, 5, 20, 11, 0, time.UTC)
	for _, name := range []string{"orders", "21 Dec 05:20 UTC orders", "11:56 orders", "3 Dec 11:56 orders"} {
		if got := restoredName("", Service{Name: name}, at); got != "22 Dec 05:20 UTC orders" {
			t.Errorf("of %q: %q", name, got)
		}
	}
}

func TestPastMoment(t *testing.T) {
	now := time.Date(2026, 12, 22, 5, 20, 11, 400_000_000, time.UTC)
	for _, c := range []struct {
		target, want time.Time
		refused      bool
	}{
		{target: now.Add(-time.Hour), want: now.Add(-time.Hour)},
		// A browser whose clock is ahead means now.
		{target: now.Add(5 * time.Second), want: now.Truncate(time.Second)},
		{target: now.Add(2 * time.Minute), refused: true},
	} {
		got, err := pastMoment(c.target, now)
		if (err != nil) != c.refused || (err == nil && !got.Equal(c.want)) {
			t.Errorf("pastMoment(%s) = %s, %v; want %s", c.target, got, err, c.want)
		}
	}
}
