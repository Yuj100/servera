package server

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/protocol"
)

// Names derived from ids must stay unique for ids created in the same millisecond.
func TestNamesAreUniqueForCloseIDs(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 10000; i++ {
		id := ids.New()
		for _, n := range []string{workloadName("postgres", id, 0), networkName(id)} {
			if seen[n] {
				t.Fatalf("duplicate name %s", n)
			}
			seen[n] = true
		}
	}
	if n := workloadName("a-very-long-service-name-that-goes-on", ids.New(), 9); len(n) > 63 {
		t.Fatalf("container name too long: %d", len(n))
	}
}

func TestHashIgnoresHealthSettings(t *testing.T) {
	w := protocol.Workload{Name: "a", Image: "img", Env: map[string]string{"A": "1"}, Port: 80}
	h1 := hashWorkload(w)
	w.WaitForPort = true
	w.Healthcheck = &protocol.Healthcheck{Path: "/health", Timeout: 60}
	if hashWorkload(w) != h1 {
		t.Fatal("health settings must not change the workload hash")
	}
	w.Env["A"] = "2"
	if hashWorkload(w) == h1 {
		t.Fatal("env changes must change the workload hash")
	}
}

func TestLongNamesThatBeginAlikeHaveAddressesOfTheirOwn(t *testing.T) {
	env := uuid.New()
	a, b := "postgres-restored-2026-12-22-14-02-11", "postgres-restored-2026-12-21-09-00-00"
	seen := map[string]bool{}
	for _, n := range []string{addressName(a, false, env), addressName(a, true, env), addressName(b, true, env), addressName("postgres-restored-20", true, env), addressName("postgres", true, env), addressName(a, true, uuid.New())} {
		if seen[n] || len(n) > 63 {
			t.Errorf("%s: twice, or too long for a host name", n)
		}
		seen[n] = true
	}
	if n := addressName("postgres", true, env); n != addressName("postgres", false, env) || !strings.HasPrefix(n, "srv-addr-postgres-") {
		t.Errorf("a short name needs no mark: %s", n)
	}
}
