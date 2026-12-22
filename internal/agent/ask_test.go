package agent

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// The edge asks about a name while the agent still waits for its first desired state: it is told once
// that is here, not that the name is unknown.
func TestFirstDesiredIsWaitedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &Agent{kick: make(chan struct{}, 1)}
		want := &protocol.DesiredState{Revision: 7}
		go func() {
			time.Sleep(2 * time.Second)
			a.setDesired(want)
		}()
		if got := a.firstDesired(t.Context(), askPatience); got != want {
			t.Fatalf("two seconds after the start: %v", got)
		}
		began := time.Now()
		if got := a.firstDesired(t.Context(), askPatience); got != want || time.Since(began) != 0 {
			t.Errorf("once it is here it took %s: %v", time.Since(began), got)
		}
		if got := (&Agent{}).firstDesired(t.Context(), askPatience); got != nil || time.Since(began) != askPatience {
			t.Errorf("without one, after %s: %v", time.Since(began), got)
		}
	})
}
