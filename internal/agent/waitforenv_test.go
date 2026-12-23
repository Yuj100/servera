package agent

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// A one-off command waits for an environment that is on its way to this node, and for no other.
func TestWaitForEnv(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nets := []protocol.Network{{Name: "servera-env-a"}}
		a := &Agent{}
		took := func(network string) time.Duration {
			began := time.Now()
			a.waitForEnv(t.Context(), network)
			return time.Since(began)
		}
		if d := took("servera-env-a"); d != 0 {
			t.Errorf("waited %s without a desired state", d)
		}
		a.desired = &protocol.DesiredState{Networks: nets}
		if d := took("servera-env-b"); d != 0 {
			t.Errorf("waited %s for a network nobody announced", d)
		}
		go func() {
			time.Sleep(2 * time.Second)
			a.setEnvsReady(nets)
		}()
		if d := took("servera-env-a"); d < 2*time.Second || d > 3*time.Second {
			t.Errorf("waited %s for one that was ready after 2 s", d)
		}
		if d := took("servera-env-a"); d != 0 {
			t.Errorf("waited %s for one that is ready", d)
		}
		a.setEnvsReady(nil)
		if d := took("servera-env-a"); d < envWait || d > envWait+time.Second {
			t.Errorf("waited %s for one that never is", d)
		}
	})
}
