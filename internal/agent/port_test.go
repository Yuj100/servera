package agent

import (
	"slices"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

func TestListeningPorts(t *testing.T) {
	const table = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:2328 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1
   1: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 2
   2: 0B00007F:A1B3 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 3
   3: 020013AC:2328 030013AC:C350 01 00000000:00000000 00:00000000 00000000     0        0 4
  sl  local_address                         remote_address                        st tx_queue rx_queue
   0: 00000000000000000000000000000000:0050 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 5
   1: 00000000000000000000000001000000:0BB8 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 6
   2: 00000000000000000000000000000000:2328 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 7
`
	if got := listeningPorts(table); !slices.Equal(got, []int{80, 9000}) {
		t.Errorf("listens on %v", got)
	}
}

// The port counts only while requests go there, and another one is looked at afresh.
func TestPortOfAWorkload(t *testing.T) {
	p := portState{port: 8080, silent: true, listening: []int{9000}}
	p.set(protocol.Workload{Port: 8080, WaitForPort: true})
	if !p.silent {
		t.Error("the same port was forgotten")
	}
	p.set(protocol.Workload{Port: 8080})
	if p.port != 0 || p.silent {
		t.Errorf("no requests go there: %+v", p)
	}
}
