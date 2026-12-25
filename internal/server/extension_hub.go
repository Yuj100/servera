package server

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/ids"
)

// What waits for an extension, in memory (ADR 0129). Nothing here has to survive a restart: a place
// that is not known any more is answered with everything the extension may hear, and what was pressed
// before is withdrawn (startPresses).

const (
	extensionWait   = 50 * time.Second // the longest /next waits
	extensionSilent = 2 * time.Minute  // without a sign of life it does not answer
	heardEvery      = 15 * time.Second // how often its sign of life is written down

	extensionCalls   = 300 // a minute
	extensionWrites  = 60  // of pages, a minute
	extensionAtOnce  = 10  // calls, those that wait among them
	extensionChanges = 20  // of the value of one variable, an hour

	// What changes comes in bursts, such as the steps of a deployment: they are told as one.
	extensionGathers = 300 * time.Millisecond
)

type extensionHub struct {
	mu    sync.Mutex
	lines map[uuid.UUID]*extensionLine
	rests map[string]time.Time // by the hash of a token that called too often: refused until then without a look at the database
}

// extensionLine is one extension's: how far it has heard, what was pressed, and how much it asked.
type extensionLine struct {
	calls, writes, changes *limiter

	mu      sync.Mutex
	open    int               // calls that are not answered yet
	epoch   string            // of this run of the control plane, so that a place of another is unknown
	seq     uint64            // grows with every change
	changed map[string]uint64 // topic → the seq of its last change; "" is what it only has to wake for
	wake    chan struct{}     // closed at every change and press, then a new one
	turn    *extensionTurn    // the /next that waits now
	lead    extensionToken    // the newest deployment that asked
	leadAt  time.Time         // when it last did
	queue   []uuid.UUID       // presses to hand out, oldest first
	inputs  map[uuid.UUID]map[string]any
	heard   time.Time
	written time.Time
	silence *time.Timer
}

// extensionTurn is one /next that waits. Its end is a newer one.
type extensionTurn struct {
	aside bool
	ended bool
}

func (h *extensionHub) line(id uuid.UUID) *extensionLine {
	h.mu.Lock()
	defer h.mu.Unlock()
	l := h.lines[id]
	if l == nil {
		l = &extensionLine{calls: newLimiter(extensionCalls, time.Minute), writes: newLimiter(extensionWrites, time.Minute), changes: newLimiter(extensionChanges, time.Hour),
			epoch: strings.ReplaceAll(ids.New().String(), "-", ""), changed: map[string]uint64{}, wake: make(chan struct{}), inputs: map[uuid.UUID]map[string]any{}}
		if h.lines == nil {
			h.lines = map[uuid.UUID]*extensionLine{}
		}
		h.lines[id] = l
	}
	return l
}

// known is a line that is there already: one that was never made has nobody to tell.
func (h *extensionHub) known(id uuid.UUID) *extensionLine {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lines[id]
}

func (h *extensionHub) forget(id uuid.UUID) {
	h.mu.Lock()
	l := h.lines[id]
	delete(h.lines, id)
	h.mu.Unlock()
	if l != nil {
		l.mu.Lock()
		if l.silence != nil {
			l.silence.Stop()
		}
		l.wakeLocked()
		l.mu.Unlock()
	}
}

// rest notes that a token called too often, and resting how much longer it is refused.
func (h *extensionHub) rest(hash []byte, d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rests == nil {
		h.rests = map[string]time.Time{}
	}
	h.rests[string(hash)] = time.Now().Add(d)
}

func (h *extensionHub) resting(hash []byte) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	until, ok := h.rests[string(hash)]
	left := time.Until(until)
	if ok && left <= 0 {
		delete(h.rests, string(hash))
	}
	return max(left, 0)
}

// enter lets a call in, unless too many are open: each may hold a goroutine and a connection to the
// database, which are there for everybody.
func (l *extensionLine) enter() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open >= extensionAtOnce {
		return false
	}
	l.open++
	return true
}

func (l *extensionLine) leave() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.open--
}

func (l *extensionLine) wakeLocked() {
	close(l.wake)
	l.wake = make(chan struct{})
}

// change marks a topic as changed and wakes the /next that waits.
func (l *extensionLine) change(topic string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	l.changed[topic] = l.seq
	l.wakeLocked()
}

// begin takes the turn of the /next that waited before, which ends. While an update is on its way two
// deployments ask: the older one steps aside, or each would end the other's call without a pause.
func (l *extensionLine) begin(tok extensionToken) *extensionTurn {
	l.mu.Lock()
	defer l.mu.Unlock()
	if tok.CreatedAt.Before(l.lead.CreatedAt) && time.Since(l.leadAt) < extensionSilent {
		return &extensionTurn{aside: true}
	}
	l.lead, l.leadAt = tok, time.Now()
	if l.turn != nil {
		l.turn.ended = true
		l.wakeLocked()
	}
	l.turn = &extensionTurn{}
	return l.turn
}

// leader is the deployment an older one steps aside for, and deposed says that its token has ended.
func (l *extensionLine) leader() extensionToken {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lead
}

func (l *extensionLine) deposed(tok extensionToken) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lead.ID == tok.ID {
		l.lead, l.leadAt = extensionToken{}, time.Time{}
	}
}

func (l *extensionLine) end(t *extensionTurn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.turn == t {
		l.turn = nil
	}
}

// extensionNews is what a line has for a place.
type extensionNews struct {
	cursor  string
	topics  func(topic string) bool // whether it changed since the place
	unknown bool                    // the place is not known: everything may have
	due     bool                    // there is something to answer with
	ended   bool                    // a newer /next took over
	wake    <-chan struct{}
}

func (l *extensionLine) news(t *extensionTurn, after string) extensionNews {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := extensionNews{cursor: fmt.Sprintf("c_%s_%d", l.epoch, l.seq), wake: l.wake, ended: t.ended}
	if t.aside {
		n.cursor = after
		return n
	}
	epoch, place, _ := strings.Cut(strings.TrimPrefix(after, "c_"), "_")
	seq, err := strconv.ParseUint(place, 10, 64)
	n.unknown = epoch != l.epoch || err != nil || seq > l.seq
	n.due = n.unknown || l.seq > seq || len(l.queue) > 0
	since := map[string]bool{}
	for topic, at := range l.changed {
		since[topic] = at > seq
	}
	n.topics = func(topic string) bool { return n.unknown || since[topic] }
	return n
}

// press keeps what was answered until the extension takes it.
func (l *extensionLine) press(id uuid.UUID, input map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.queue = append(l.queue, id)
	l.inputs[id] = input
	l.wakeLocked()
}

// take empties the queue, for the /next whose turn it still is.
func (l *extensionLine) take(t *extensionTurn) (presses []uuid.UUID, inputs map[uuid.UUID]map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t.ended || t.aside || len(l.queue) == 0 {
		return nil, nil
	}
	presses, inputs = l.queue, l.inputs
	l.queue, l.inputs = nil, map[uuid.UUID]map[string]any{}
	return presses, inputs
}

// withdraw forgets a press that nobody took.
func (l *extensionLine) withdraw(id uuid.UUID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.inputs, id)
	for i, waiting := range l.queue {
		if waiting == id {
			l.queue = append(l.queue[:i:i], l.queue[i+1:]...)
			return
		}
	}
}

func (l *extensionLine) lastHeard() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.heard
}

// ---- what the rest of Servera tells an extension -----------------------------------------------

// extensionHears says whether a topic is among those an extension may hear.
func (e *extension) hears(topic string) bool {
	switch topic {
	case topicServices:
		return e.may(mayServices) || e.may(mayLogs)
	case topicVariables:
		return e.may(mayOwnVariables)
	case topicBuilds:
		return e.may(mayBuildServers)
	}
	return topic == topicSettings
}

var extensionTopics = []string{topicServices, topicVariables, topicSettings, topicBuilds}

// extensionChanged tells an extension to look again at a topic. Whether it may hear it is decided when it
// is told.
func (s *Server) extensionChanged(_ context.Context, id uuid.UUID, topic string) {
	if l := s.extensions.known(id); l != nil {
		l.change(topic)
	}
}

// extensionWakes lets the /next that waits answer now: the extension is to leave.
func (s *Server) extensionWakes(id uuid.UUID) { s.extensionChanged(context.Background(), id, "") }

// extensionsSeeing tells the extensions that were given a project, or the one of a service, to look again at
// a topic.
func (s *Server) extensionsSeeing(ctx context.Context, of uuid.UUID, topic string) {
	s.extensions.mu.Lock()
	nobody := len(s.extensions.lines) == 0
	s.extensions.mu.Unlock()
	if nobody { // whoever begins to ask is told everything
		return
	}
	seeing, err := s.store.extensionsWhere(ctx, `id IN (SELECT extension_id FROM extension_projects
		WHERE project_id = $1 OR project_id = (SELECT project_id FROM services WHERE id = $1))`, of)
	if err != nil {
		s.log.Warn("tell the extensions of a change", "err", err)
		return
	}
	for _, id := range seeing {
		s.extensionChanged(ctx, id, topic)
	}
}

// extensionsLook tells every extension to look at its services again: a server is lost, or is back.
func (s *Server) extensionsLook() {
	s.extensions.mu.Lock()
	lines := slices.Collect(maps.Values(s.extensions.lines))
	s.extensions.mu.Unlock()
	for _, l := range lines {
		l.change(topicServices)
	}
}

// The changes of a project (livechanges.go) that an extension's lists can show.
var servicesChange = map[string]bool{"service": true, "deployment": true, "domain": true, "environment": true, "project": true}

// extensionsFollow passes a change in a project on: to the extensions that see it, and to the pages of the
// one whose own it is.
func (s *Server) extensionsFollow(ctx context.Context, c liveChange) {
	if c.Project == nil || !servicesChange[c.Kind] || c.Action == extensionVariablesChanged { // which no list of theirs shows
		return
	}
	s.extensionsSeeing(ctx, *c.Project, topicServices)
	if c.Kind == "project" { // its name, or that it is gone
		s.extensionsSeeing(ctx, *c.Project, topicSettings)
	}
	own, err := s.store.extensionsWhere(ctx, `project_id = $1`, *c.Project)
	if err != nil {
		s.log.Warn("look for the extension of a project", "err", err)
		return
	}
	for _, id := range own {
		s.publishExtension(id, "extension.state")
		s.extensionWakes(id) // the deployment that waits may have ended, or the one it stepped aside for
	}
}

// publishExtension tells open screens that an extension's pages, state or presses changed.
func (s *Server) publishExtension(id uuid.UUID, action string) {
	s.live.publish(liveChange{Kind: "extension", Action: action, Target: &id})
}

// extensionHeard notes a sign of life. Screens are told when it begins to answer, and when it has not for
// too long: their buttons depend on it.
func (s *Server) extensionHeard(ctx context.Context, e *extension, l *extensionLine) {
	now := time.Now()
	l.mu.Lock()
	before := l.heard
	if before.IsZero() && e.HeardAt != nil {
		before = *e.HeardAt
	}
	l.heard = now
	write := now.Sub(l.written) >= heardEvery
	if write {
		l.written = now
	}
	if l.silence == nil {
		id := e.ID
		l.silence = time.AfterFunc(extensionSilent+time.Second, func() { s.publishExtension(id, "extension.silent") })
	} else {
		l.silence.Reset(extensionSilent + time.Second)
	}
	l.mu.Unlock()
	if write {
		if _, err := s.store.db.Exec(ctx, `UPDATE extensions SET heard_at=$2 WHERE id=$1`, e.ID, now); err != nil {
			s.log.Warn("note that an extension was heard from", "extension", e.Name, "err", err)
		}
	}
	if now.Sub(before) >= extensionSilent {
		s.publishExtension(e.ID, "extension.answers")
	}
}
