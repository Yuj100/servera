package server

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// A program may print a zero byte, which Postgres takes in no text: what it is part of ends all the same,
// and the lines beside it are kept.
func TestZeroBytesInWhatAProgramPrints(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx := t.Context()
	const printed = "read \x00\x01header\xff"
	const kept = "read \x01header�"

	dep := Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: "manual"}
	if err := f.store.CreateDeployment(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	if err := f.store.AppendLogs(ctx, dep.ID, "build", []LogLine{{TS: time.Now(), Line: "one"}, {TS: time.Now(), Line: printed}}); err != nil {
		t.Fatal(err)
	}
	if lines, err := f.store.DeploymentLogs(ctx, dep.ID, 0, 9); err != nil || len(lines) != 2 || lines[1].Line != kept {
		t.Errorf("the deployment's log: %+v (%v)", lines, err)
	}
	if ok, err := f.store.FailDeployment(ctx, dep.ID, printed); err != nil || !ok {
		t.Fatalf("the deployment does not end: %v", err)
	}
	if d, err := f.store.GetDeployment(ctx, dep.ID); err != nil || d.Status != StatusFailed || d.StatusDetail != kept {
		t.Errorf("the deployment: %s %q (%v)", d.Status, d.StatusDetail, err)
	}

	run, err := f.store.StartCronRun(ctx, CronRun{ServiceID: f.service.ID, EnvironmentID: f.env.ID, Trigger: cronBySchedule, Status: cronRunning})
	if err != nil {
		t.Fatal(err)
	}
	run.Status, run.Detail, run.Output = cronFailed, printed, printed
	if err := f.store.FinishCronRun(ctx, run); err != nil {
		t.Errorf("the run does not end: %v", err)
	}

	// One line of one service took the whole batch with it, every other service's too.
	s := &Server{store: f.store, log: slog.New(slog.DiscardHandler), logQueue: make(chan []protocol.ShippedLog, 1), logFlush: 10 * time.Millisecond}
	writer, stop := context.WithCancel(ctx)
	defer stop()
	go s.runLogWriter(writer)
	service := uuid.New()
	line := func(text string) protocol.ShippedLog {
		return protocol.ShippedLog{TS: time.Now(), ServiceID: service.String(), EnvironmentID: f.env.ID.String(), Stream: "stdout", Line: text}
	}
	s.ingestLogs([]protocol.ShippedLog{line("ready"), line(`{"msg":"key \u0000","path":"C:\\u0000","id":"a\u0000b"}`)})
	var got string
	for range 200 {
		_ = f.store.db.QueryRow(ctx, `SELECT string_agg(message || coalesce(attributes->>'id' || (attributes->>'path'), ''), '|' ORDER BY id) FROM service_logs WHERE service_id=$1`, service).Scan(&got)
		if got != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if want := fmt.Sprintf(`ready|key ab%s`, `C:\u0000`); got != want {
		t.Errorf("stored %q, want %q", got, want)
	}
}
