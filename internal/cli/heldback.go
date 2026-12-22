package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/servera-build/servera/internal/cli/tui"
	"github.com/servera-build/servera/internal/words"
)

// What the first visit of a deployment saw (ADR 0105), for whoever deployed it: the pages that are
// broken with both answers, what the app printed meanwhile, and how to deploy it all the same.

// DeploymentCheck is the check of a deployment, as the API sends it.
type DeploymentCheck struct {
	Result string        `json:"result"`
	Why    string        `json:"why,omitempty"`
	Pages  []CheckedPage `json:"pages"`
	Leaks  []CheckedLeak `json:"leaks,omitempty"`
	At     string        `json:"at,omitempty"`
}

type CheckedPage struct {
	Host   string   `json:"host,omitempty"`
	Path   string   `json:"path"`
	Before int      `json:"before"`
	After  int      `json:"after"`
	MS     int64    `json:"ms"`
	Broken bool     `json:"broken,omitempty"`
	Note   string   `json:"note,omitempty"`
	Lines  []string `json:"lines,omitempty"`
}

type CheckedLeak struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Before bool   `json:"before,omitempty"`
}

// heldBack reports whether a deployment was not switched because of what its first visit saw.
func heldBack(d Deployment) bool { return d.Check != nil && d.Check.Result == "held" }

// heldStatus is the state of such a deployment in a list.
func heldStatus() string {
	if forPeople() {
		ui()
		return tui.Word(words.Word{Label: "Held back", Tone: "warning"})
	}
	return yell("held back")
}

const anywayCommand = "servera redeploy --anyway"

// heldLines are what a held deployment's sentence leaves out, a line each: every broken page with both
// answers and what the app printed while it was opened, and every secret with the place it was read in.
func heldLines(c *DeploymentCheck) []string {
	if c == nil {
		return nil
	}
	answer := func(status int) string {
		if status == 0 {
			return "no answer"
		}
		return fmt.Sprint(status)
	}
	var out []string
	for _, p := range c.Pages {
		if !p.Broken {
			continue
		}
		out = append(out, fmt.Sprintf("%s%s: %s before, %s now", p.Host, p.Path, answer(p.Before), answer(p.After)))
		for _, l := range p.Lines {
			out = append(out, "  "+strings.TrimRight(l, "\r\n"))
		}
	}
	for _, l := range c.Leaks {
		if l.Before {
			continue
		}
		out = append(out, fmt.Sprintf("%s: anyone can read it in %s", l.Name, l.Path))
	}
	return out
}

// heldNote is all of that with the way on, for a tool's answer: the agent that deployed gets the page,
// both answers and the lines as the result of its own call.
func heldNote(d Deployment) string {
	var b strings.Builder
	b.WriteString(d.StatusDetail + "\n")
	for _, l := range heldLines(d.Check) {
		b.WriteString("\n" + l)
	}
	b.WriteString("\n\nFix it and deploy again. To deploy it all the same: redeploy with anyway=true, once the person agrees.")
	return b.String()
}

// redeployOf deploys a service's newest deployment again; anyway deploys the one that was held back, the
// same image, without opening its pages first.
func redeployOf(ctx context.Context, tg *target, anyway bool) (Deployment, error) {
	var d Deployment
	deps, err := listDeployments(ctx, tg, 1)
	if err != nil {
		return d, err
	}
	if len(deps) == 0 {
		return d, errors.New("the service has no deployment yet: use `servera up` or `servera redeploy --from-source`")
	}
	path := "/deployments/" + deps[0].ID + "/redeploy"
	if anyway {
		if !heldBack(deps[0]) {
			return d, errors.New("the last deployment was not held back: there is nothing to deploy anyway")
		}
		path += "?unchecked=true"
	}
	return d, tg.client.Do(ctx, http.MethodPost, path, nil, &d)
}

// ended is a deployment that comes to no other end by itself.
func ended(status string) bool {
	switch status {
	case "active", "failed", "crashed", "cancelled", "removed", "skipped":
		return true
	}
	return false
}

// followToEnd is watchDeployment that does not give up when its connection breaks (Servera restarts, a
// network goes away): it asks for the deployment itself until that has ended.
func followToEnd(ctx context.Context, cl *Client, depID string, line func(LogLine), state func(Deployment)) (*Deployment, error) {
	last, err := watchDeployment(ctx, cl, depID, line, state)
	refused := func() bool { // it is not ours to see, or gone
		var e *APIError
		return errors.As(err, &e) && e.Status >= 400 && e.Status < 500
	}
	for try := 0; !ended(last.Status) && ctx.Err() == nil && !refused() && try < 150; {
		select {
		case <-ctx.Done():
			continue
		case <-time.After(2 * time.Second):
		}
		var res struct {
			Deployment json.RawMessage `json:"deployment"`
		}
		if err = cl.Do(ctx, http.MethodGet, "/deployments/"+depID, nil, &res); err != nil {
			try++
			continue
		}
		try = 0
		var now Deployment
		if err = json.Unmarshal(res.Deployment, &now); err != nil {
			return last, err
		}
		if now.Status != last.Status && state != nil {
			state(now)
		}
		last = &now
	}
	if ctx.Err() != nil {
		return last, ctx.Err()
	}
	if ended(last.Status) {
		err = nil
	}
	return last, err
}
