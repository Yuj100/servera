package server

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestApartStartsLoopsOneAfterAnother(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		at := make([]time.Duration, 3)
		loop := func(i int) func(context.Context) {
			return func(context.Context) { at[i] = time.Since(began) }
		}
		apart(t.Context(), time.Second, loop(0), loop(1), loop(2))
		time.Sleep(3 * time.Second)
		synctest.Wait()
		for i, got := range at {
			if want := time.Duration(i) * time.Second; got != want {
				t.Errorf("loop %d started after %v, want %v", i, got, want)
			}
		}
	})
}

func TestApartStartsNothingAfterTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithCancel(t.Context())
		started := 0
		apart(ctx, time.Second, func(context.Context) { started++ }, func(context.Context) { t.Error("started after the end") })
		synctest.Wait()
		end()
		time.Sleep(3 * time.Second)
		if started != 1 {
			t.Errorf("%d loops started before the end, want 1", started)
		}
	})
}
