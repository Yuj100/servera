package server

import (
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRereadLogLevels(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	env, svc := uuid.New(), uuid.New()
	add := func(stream, level, line string, attrs any) {
		t.Helper()
		if _, err := store.db.Exec(ctx, `INSERT INTO service_logs (ts, environment_id, service_id, stream, level, message, attributes) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			time.Now(), env, svc, stream, level, line, attrs); err != nil {
			t.Fatal(err)
		}
	}
	add("stderr", LevelError, "Starting up on port 80", nil)
	add("stderr", LevelError, "(node:8) DeprecationWarning: old", nil)
	add("stderr", LevelError, "panic: nil map", nil)
	add("stderr", LevelError, "db down", `{"logger":"db"}`) // said so itself, in a field
	add("stdout", LevelError, "said by its level", nil)

	s := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	levels := func() map[string]string {
		t.Helper()
		rows, err := store.db.Query(ctx, `SELECT message, level FROM service_logs WHERE service_id=$1`, svc)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var m, l string
			if err := rows.Scan(&m, &l); err != nil {
				t.Fatal(err)
			}
			out[m] = l
		}
		return out
	}
	s.rereadLogLevels(ctx)
	got := levels()
	for line, want := range map[string]string{
		"Starting up on port 80": LevelInfo, "(node:8) DeprecationWarning: old": LevelWarn, "panic: nil map": LevelError,
		"db down": LevelError, "said by its level": LevelError,
	} {
		if got[line] != want {
			t.Errorf("%q: got %s, want %s", line, got[line], want)
		}
	}
	// Once: what is stored from now on has its own level.
	add("stderr", LevelError, "stays", nil)
	s.rereadLogLevels(ctx)
	if got := levels()["stays"]; got != LevelError {
		t.Errorf("read again a second time: %s", got)
	}
}
