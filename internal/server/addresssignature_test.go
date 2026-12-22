package server

import (
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

// Routes are sent out again when an address they lead to is another one: a replica's, or the agent's own
// in a network, where it answers for the functions there.
func TestAddressesThatRoutesAreMadeFrom(t *testing.T) {
	of := func(replica, agent string) string {
		return addressSignature(protocol.NodeStatus{
			Workloads:    []protocol.WorkloadStatus{{Name: "srv-web-1-0", IP: replica}},
			NetworkAddrs: map[string]string{"servera-env-1": agent, "servera-env-2": "10.0.2.3"},
		})
	}
	was := of("10.0.1.4", "10.0.1.3")
	if of("10.0.1.4", "10.0.1.3") != was {
		t.Error("the same addresses are sent out again")
	}
	if of("10.0.1.5", "10.0.1.3") == was || of("10.0.1.4", "10.0.1.9") == was {
		t.Error("a new address is not sent out")
	}
}
