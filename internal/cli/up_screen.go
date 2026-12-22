package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/servera-build/servera/internal/cli/tui"
	"github.com/servera-build/servera/internal/words"
)

// process is a few steps redrawn in place while they run, and the lines the current one prints
// (a build's last lines) in a quiet box under it.
type process struct {
	mu    sync.Mutex
	title string
	facts []string
	steps []tui.Step
	since time.Time
	tail  []string
	extra func() string // more under the steps (a copy's bar)
	live  *tui.Live
}

func newProcess(title string, facts []string, labels ...string) *process {
	p := &process{title: title, facts: facts}
	for _, l := range labels {
		p.steps = append(p.steps, tui.Step{Label: l, State: "todo"})
	}
	ui()
	p.live = tui.NewLive(os.Stderr, termWidth, p.render)
	return p
}

func (p *process) render(frame int) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.draw(frame, 3)
}

func (p *process) draw(frame, tailLines int) string {
	var b strings.Builder
	b.WriteString(tui.Header(p.title, p.facts...) + "\n")
	b.WriteString(tui.Steps(p.steps, frame))
	if p.extra != nil {
		if x := p.extra(); x != "" {
			b.WriteString("    " + x + "\n")
		}
	}
	if n := len(p.tail); n > 0 && tailLines > 0 {
		w := termWidth()
		if w <= 0 || w > 100 {
			w = 100
		}
		lines := p.tail[max(0, n-tailLines):]
		for i, l := range lines {
			lines[i] = ansi.Truncate(l, w-10, "…")
		}
		b.WriteString("\n" + tui.Box(lines, w-8) + "\n")
	}
	return b.String()
}

// at moves the process to step i: the ones before are done, with how long the last one took.
func (p *process) at(i int, detail string) {
	p.mu.Lock()
	now := time.Now()
	for j := range p.steps {
		switch {
		case j < i && p.steps[j].State != "done":
			if p.steps[j].State == "now" {
				p.steps[j].Took = now.Sub(p.since)
			}
			p.steps[j].State = "done"
		case j == i && p.steps[j].State != "now":
			p.steps[j].State, p.since, p.tail = "now", now, nil
		}
	}
	if i < len(p.steps) && detail != "" {
		p.steps[i].Detail = detail
	}
	p.mu.Unlock()
	p.live.Refresh()
}

// state sets step i to how its deployment is, for steps that go on at the same time.
func (p *process) state(i int, status string) {
	p.mu.Lock()
	s := &p.steps[i]
	switch status {
	case "active", "completed":
		s.State, s.Detail = "done", ""
	case "failed", "crashed", "cancelled", "removed":
		s.State, s.Detail = "failed", ""
	case "building", "deploying":
		s.State, s.Detail = "now", status
	default:
		s.Detail = status
	}
	p.mu.Unlock()
	p.live.Refresh()
}

// label renames step i (Building → Built) once it is done.
func (p *process) label(i int, l string) {
	p.mu.Lock()
	p.steps[i].Label = l
	p.mu.Unlock()
}

func (p *process) detail(i int, d string) {
	p.mu.Lock()
	p.steps[i].Detail = d
	p.mu.Unlock()
}

func (p *process) line(l string) {
	p.mu.Lock()
	for _, part := range strings.Split(strings.TrimRight(l, "\n"), "\n") {
		if strings.TrimSpace(part) != "" {
			p.tail = append(p.tail, ansi.Strip(part))
		}
	}
	if len(p.tail) > 40 {
		p.tail = p.tail[len(p.tail)-40:]
	}
	p.mu.Unlock()
}

// done ends the process: every step done, and then the lines that stay.
func (p *process) done(after ...string) {
	p.at(len(p.steps), "")
	p.mu.Lock()
	p.tail, p.extra = nil, nil
	final := p.draw(0, 0) + "\n" + strings.Join(after, "\n")
	p.mu.Unlock()
	p.live.Stop(final)
}

// fail ends the process at its current step, keeping the step's last lines so the cause shows.
func (p *process) fail(after ...string) {
	p.mu.Lock()
	for j := range p.steps {
		if p.steps[j].State == "now" {
			p.steps[j].State = "failed"
		}
	}
	p.extra = nil
	final := p.draw(0, 15) + "\n" + strings.Join(after, "\n")
	p.mu.Unlock()
	p.live.Stop(final)
}

// stop ends the process where it is (Ctrl-C): what is on screen stays, the cursor comes back.
func (p *process) stop() {
	p.mu.Lock()
	final := p.draw(0, 0)
	p.mu.Unlock()
	p.live.Stop(final)
}

// upForPeople is `servera up` in a terminal: its steps in place, the build's last lines while it
// builds, then where it is live, and its logs.
func upForPeople(ctx context.Context, tg *target, dir, message string, honourIgnore bool) error {
	p := newProcess("Deploying "+tg.project.Name+" / "+tg.service.Service.Name,
		[]string{tg.env.Name, hostOf(tg.client.URL)}, "Packing", "Uploading", "Building", "Starting")
	defer p.stop()
	p.at(0, "")
	archive, files, err := packDirectory(dir, honourIgnore)
	if err != nil {
		p.fail()
		return err
	}
	p.label(0, "Packed")
	p.detail(0, fmt.Sprintf("%s, %s", plural(files, "file"), words.Bytes(float64(len(archive)))))
	p.at(1, "")
	d, err := uploadArchive(ctx, tg, archive, message)
	if err != nil {
		p.fail()
		return err
	}
	p.label(1, "Uploaded")
	final, err := p.follow(ctx, tg, d.ID, 2)
	if final == nil {
		return err
	}
	url := ""
	if len(tg.service.Domains) > 0 {
		url = tg.client.address(tg.service.Domains[0])
	}
	p.done("  "+tui.Done(tg.service.Service.Name+" is live", url), "  "+tui.Note("Its logs follow; Ctrl-C stops watching, the service keeps running.", ""), "")
	_ = tg.client.Stream(ctx, "/services/"+tg.service.Service.ID+"/logs"+q("environment", tg.env.ID, "tail", "50"), func(ev string, data []byte) bool {
		if ev == "logs" {
			var ls []LogLine
			if json.Unmarshal(data, &ls) == nil {
				for _, l := range ls {
					printLog(l, false)
				}
			}
		}
		return ev != "error"
	})
	return nil
}

// follow watches a deployment to its end: step i is its build, the next one its start. It returns nil when
// that ended the screen: it did not go live (an error with it), or Ctrl-C stopped the watching.
func (p *process) follow(ctx context.Context, tg *target, id string, i int) (*Deployment, error) {
	p.at(i, "")
	final, err := followToEnd(ctx, tg.client, id, func(l LogLine) { p.line(l.Line) }, func(dep Deployment) {
		switch dep.Status {
		case "building":
			p.at(i, "")
		case "deploying":
			p.label(i, "Built")
			p.at(i+1, "")
		}
	})
	if err != nil {
		if ctx.Err() != nil {
			p.stop()
			showErr(tui.Note("Stopped watching; the deployment goes on:", "servera logs -b "+id))
			return nil, nil
		}
		p.fail()
		return nil, err
	}
	if final.Status != "active" {
		p.failed(*final)
		return nil, &exitError{code: 1}
	}
	p.label(i, "Built")
	p.label(i+1, "Started")
	if name := serverName(ctx, tg, final.NodeID); name != "" {
		p.detail(i+1, "on "+name)
	}
	return final, nil
}

// failed ends the screen of a deployment that did not go live, with why. One that was held back shows what
// is broken instead of the log's last lines: they say the same.
func (p *process) failed(d Deployment) {
	log := tui.Note("The whole log:", "servera logs -b "+d.ID)
	if heldBack(d) {
		p.mu.Lock()
		p.tail = nil
		p.mu.Unlock()
		what, why, _ := strings.Cut(d.StatusDetail, ": ")
		p.fail(tui.Failed(what, why), "", "  "+strings.Join(heldLines(d.Check), "\n  "), "", tui.Note("Deploy it all the same:", anywayCommand), log)
		return
	}
	why := words.Why(d.StatusDetail).String()
	if why == "" {
		why = "The deployment ended " + d.Status + "."
	}
	p.fail(tui.Failed("Not deployed", why), log)
}

// serverName is a node's name when the installation has more than one server; "" otherwise.
func serverName(ctx context.Context, tg *target, nodeID string) string {
	if nodeID == "" {
		return ""
	}
	var ns []struct{ ID, Name string }
	if tg.client.Do(ctx, "GET", "/nodes", nil, &ns) != nil || len(ns) < 2 {
		return ""
	}
	for _, n := range ns {
		if n.ID == nodeID {
			return n.Name
		}
	}
	return ""
}
