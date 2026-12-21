package server

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// A dropped connection fails streams at once but keeps finite jobs for the node's return; the
// timer of one drop never fails a job that a reconnect adopted and a later drop orphaned again.
func TestOrphanedRequestsSurviveReconnects(t *testing.T) {
	old := orphanGrace
	orphanGrace = 150 * time.Millisecond
	defer func() { orphanGrace = old }()

	h := newHub(nil)
	node := uuid.New()
	build := &pendingRequest{kind: protocol.RequestBuild, done: make(chan protocol.Result, 1)}
	logs := &pendingRequest{kind: protocol.RequestLogs, done: make(chan protocol.Result, 1)}
	first := &agentConn{nodeID: node, pending: map[string]*pendingRequest{"b": build, "l": logs}}

	h.orphan(node, first)
	select {
	case r := <-logs.done:
		if r.Error == "" {
			t.Fatal("log stream ended without an error")
		}
	default:
		t.Fatal("the log stream was not failed when its connection dropped")
	}
	select {
	case <-build.done:
		t.Fatal("the build failed at once")
	default:
	}

	// The node is back 100 ms later: the build is answered on the new connection.
	time.Sleep(100 * time.Millisecond)
	second := &agentConn{nodeID: node, pending: map[string]*pendingRequest{}}
	h.mu.Lock()
	h.adoptLocked(node, second)
	h.mu.Unlock()
	if second.get("b") != build {
		t.Fatal("the reconnect did not adopt the build")
	}
	// It drops again right away; the first drop's timer fires 50 ms later and must not fail it.
	h.orphan(node, second)
	time.Sleep(80 * time.Millisecond)
	select {
	case <-build.done:
		t.Fatal("an earlier drop's timer failed a request orphaned again")
	default:
	}
	// Its own drop's timer does, once the grace is over.
	time.Sleep(150 * time.Millisecond)
	select {
	case r := <-build.done:
		if r.Error != "agent disconnected" {
			t.Fatalf("result = %+v", r)
		}
	default:
		t.Fatal("the build never failed after the node stayed away")
	}
}

// The old connection is often noticed dead only after the node's new one registered: its jobs go
// to the new connection, not into an orphan list nobody adopts any more.
func TestOrphanAfterNewConnectionHandsJobsOver(t *testing.T) {
	h := newHub(nil)
	node := uuid.New()
	build := &pendingRequest{kind: protocol.RequestBuild, done: make(chan protocol.Result, 1)}
	old := &agentConn{nodeID: node, pending: map[string]*pendingRequest{"b": build}}
	cur := &agentConn{nodeID: node, pending: map[string]*pendingRequest{}}
	h.mu.Lock()
	h.agents[node] = cur
	h.mu.Unlock()
	h.orphan(node, old)
	if cur.get("b") != build {
		t.Fatal("the build was not handed to the node's new connection")
	}
	if len(h.orphans[node]) != 0 {
		t.Fatal("the build was orphaned although the node is connected")
	}
}

// A copy between servers goes on through a dropped connection, but a job of an agent that restarted
// is over: it fails when the new process connects, and a service stopped for it runs again at once.
// An agent from before v0.1.0-rc.42 ends its copies with the connection.
func TestJobsOfARestartedAgentFail(t *testing.T) {
	h := newHub(nil)
	node := uuid.New()
	job := func(kind string) *pendingRequest {
		return &pendingRequest{kind: kind, done: make(chan protocol.Result, 1)}
	}
	failed := func(p *pendingRequest) bool {
		select {
		case r := <-p.done:
			return r.Error != ""
		default:
			return false
		}
	}
	cp, build := job(protocol.RequestVolumeSend), job(protocol.RequestBuild)
	h.orphan(node, &agentConn{nodeID: node, boot: "one", pending: map[string]*pendingRequest{"c": cp, "b": build}})
	same := &agentConn{nodeID: node, boot: "one", pending: map[string]*pendingRequest{}}
	h.mu.Lock()
	h.adoptLocked(node, same)
	h.mu.Unlock()
	if failed(cp) || failed(build) || len(same.pending) != 2 {
		t.Fatal("the same agent came back and lost its jobs")
	}
	h.orphan(node, same)
	restarted := &agentConn{nodeID: node, boot: "two", pending: map[string]*pendingRequest{}}
	h.mu.Lock()
	h.adoptLocked(node, restarted)
	h.mu.Unlock()
	if !failed(cp) || !failed(build) || len(restarted.pending) != 0 {
		t.Fatal("a restarted agent is still waited for")
	}
	cp, build = job(protocol.RequestVolumeSend), job(protocol.RequestBuild)
	h.orphan(node, &agentConn{nodeID: node, pending: map[string]*pendingRequest{"c": cp, "b": build}})
	if !failed(cp) || failed(build) {
		t.Fatal("an older agent's copy ends with its connection, its build does not")
	}
}

// A connection that replaces another has its jobs before the agent is heard on it: the first thing
// the agent says there may be the result of one of them.
func TestReplacingConnectionTakesTheJobs(t *testing.T) {
	send := &pendingRequest{kind: protocol.RequestVolumeSend, done: make(chan protocol.Result, 1)}
	logs := &pendingRequest{kind: protocol.RequestLogs, done: make(chan protocol.Result, 1)}
	old := &agentConn{boot: "one", pending: map[string]*pendingRequest{"s": send, "l": logs}}
	ac := &agentConn{boot: "one", pending: map[string]*pendingRequest{}}
	ac.takeOver(old)
	if ac.take("s") != send || old.take("s") != nil || old.take("l") != logs || ac.take("l") != nil {
		t.Fatal("the copy goes to the new connection, the log stream ends with the old one")
	}
}
