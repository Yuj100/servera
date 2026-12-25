package server

import (
	"testing"
	"time"
)

// Changes that never pause do not put the list of needs off for good.
func TestNeedsAreNotPutOff(t *testing.T) {
	for since, want := range map[time.Duration]time.Duration{
		0:                          needsSettle,
		needsEvery - time.Second:   time.Second,
		needsEvery:                 0,
		needsEvery + 5*time.Second: 0,
	} {
		if got := needsWait(since); got != want {
			t.Errorf("%s after the last time: %s, not %s", since, got, want)
		}
	}
}
