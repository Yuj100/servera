package agent

import (
	"testing"
	"time"
)

// The old home finishes the work on the new server within seconds; only one that stays away is replaced.
func TestTheNewHomeFinishesAloneOnlyWhenLeft(t *testing.T) {
	for name, c := range map[string]struct {
		v    *receiver
		want bool
	}{
		"not ready":                {&receiver{}, false},
		"just let go":              {&receiver{st: receiverState{Ready: true, Gone: true, GoneAt: time.Now().Add(-10 * time.Second)}}, false},
		"let go, then left":        {&receiver{st: receiverState{Ready: true, Gone: true, GoneAt: time.Now().Add(-aloneAfter - time.Second)}}, true},
		"finished, then restarted": {&receiver{st: receiverState{Ready: true, Gone: true, Finished: true, GoneAt: time.Now().Add(-time.Hour)}}, false},
		"finished already":         {&receiver{left: true, st: receiverState{Ready: true, Gone: true, GoneAt: time.Now().Add(-time.Hour)}}, false},
	} {
		if got := c.v.leftAlone(t.Context()); got != c.want {
			t.Errorf("%s: left alone = %v, want %v", name, got, c.want)
		}
	}
}
