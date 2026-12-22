package server

import (
	"context"
	"errors"
	"testing"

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
	if err := rs.run(t.Context(), svc, env, "import", nil, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if st := rs.of(svc, env); st.Kind != "import" || st.Error != "" || st.FinishedAt == nil {
		t.Fatalf("the next one: %+v", st)
	}
}
