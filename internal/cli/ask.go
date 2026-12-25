package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/servera-build/servera/internal/words"
)

// Ask first (ADR 0108), the side that asks. What would lose data or open it to strangers waits for a
// person's yes: the server holds the call with 409 and names the question in a header. The call then
// waits here and is sent again, byte for byte, after the yes. Every command and every tool goes this
// way, so none of them has to know about it.

const (
	approvalHeader = "X-Servera-Approval"
	agentHeader    = "X-Servera-Agent"
)

var (
	errRefused    = errors.New("Refused. Do not try another way.")
	errUnanswered = errors.New("Nobody answered in time, so it was refused. Nothing was changed.")
)

// How long the one who asks waits. The server ends a question after ten minutes; the rest is for a
// server that restarts in the meantime.
var (
	askFor     = 11 * time.Minute
	askAgain   = 2 * time.Second // after a failed look at the question
	askLook    = 25              // seconds the server holds a look at the question
	askTimeout = 40 * time.Second
)

// caller is who makes a call: what it says it is, and how it is told that it waits.
type caller struct {
	agent   string
	waiting func(line string, waited time.Duration)
}

type callerKey struct{}

func withCaller(ctx context.Context, c caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

func callerOf(ctx context.Context) caller {
	c, _ := ctx.Value(callerKey{}).(caller)
	return c
}

// agentName is the coding agent a call is made by, as far as it says so itself: SERVERA_AGENT, the
// name an MCP client gives, or what an agent sets for the commands it runs. It is shown in a question
// and in the activity log, and nothing depends on it.
func agentName(ctx context.Context) string {
	name := firstNonEmpty(os.Getenv("SERVERA_AGENT"), callerOf(ctx).agent, runningAgent(os.Getenv))
	if name == "" {
		name, _, _ = strings.Cut(os.Getenv("AI_AGENT"), "_") // claude-code_2-1-341_agent
	}
	name = strings.TrimSpace(strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f {
			return ' '
		}
		return c
	}, name))
	return words.Cut(name, 80)
}

// sign puts on a request who makes it.
func (c *Client) sign(ctx context.Context, h http.Header) {
	if c.Token != "" {
		h.Set("Authorization", "Bearer "+c.Token)
	}
	// With its version, so that a server can tell an old CLI from a current one. Each keeps what it says
	// for as long as it is installed.
	h.Set("User-Agent", "servera-cli/"+Version+" ("+runtime.GOOS+"/"+runtime.GOARCH+")")
	if a := agentName(ctx); a != "" {
		h.Set(agentHeader, a)
	}
}

// heldFor is the question an answer names, when the call it answers waits for a person.
func heldFor(resp *http.Response) string {
	if resp == nil || resp.StatusCode != http.StatusConflict {
		return ""
	}
	return resp.Header.Get(approvalHeader)
}

// waitForYes returns when a person has allowed a held call. Every other end is an error. A server
// that restarts in between is waited for: the question is stored there.
func (c *Client) waitForYes(ctx context.Context, id string) error {
	start := time.Now()
	var line string
	for look := 0; ; {
		var q struct {
			State     string    `json:"state"`
			URL       string    `json:"url"`
			ExpiresAt time.Time `json:"expiresAt"`
		}
		now, err := c.lookAt(ctx, id, look, &q)
		var ae *APIError
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &ae) && ae.Status < 500 && ae.Status != http.StatusTooManyRequests:
			return err // the question or the token is gone
		case err != nil:
			if time.Since(start) > askFor {
				return errUnanswered
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(askAgain):
			}
			continue
		}
		switch q.State {
		case "allowed":
			return nil
		case "refused":
			return errRefused
		case "waiting":
		default:
			return errUnanswered
		}
		if line == "" {
			left := max(int(q.ExpiresAt.Sub(now).Round(time.Minute)/time.Minute), 1)
			line = fmt.Sprintf("Waiting for your yes: %s (%s)", q.URL, words.Plural(left, "minute", "minutes"))
			if callerOf(ctx).waiting == nil {
				fmt.Fprintln(os.Stderr, line)
			}
		}
		if tell := callerOf(ctx).waiting; tell != nil {
			tell(line, time.Since(start))
		}
		look = askLook
	}
}

// lookAt reads a question. With wait the server answers when it is decided, or after so many
// seconds. now is the server's clock: this machine's may be off.
func (c *Client) lookAt(ctx context.Context, id string, wait int, out any) (now time.Time, err error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	path := "/approvals/" + url.PathEscape(id)
	if wait > 0 {
		path += fmt.Sprintf("?wait=%d", wait)
	}
	resp, err := c.req(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return now, err
	}
	if now, err = http.ParseTime(resp.Header.Get("Date")); err != nil {
		now = time.Now()
	}
	return now, readJSON(resp, out)
}

// dialExec opens a shell or a command in a service's container. What needs a yes waits here, before
// anything runs and outside the time the command itself may take.
func dialExec(ctx context.Context, tg *target, params url.Values) (*websocket.Conn, error) {
	params.Set("environment", tg.env.ID)
	u := strings.Replace(tg.client.URL, "http", "ws", 1) + "/api/v1/services/" + tg.service.Service.ID + "/exec?" + params.Encode()
	for {
		h := http.Header{}
		tg.client.sign(ctx, h)
		dial, cancel := context.WithTimeout(ctx, time.Minute)
		ws, resp, err := websocket.Dial(dial, u, &websocket.DialOptions{HTTPHeader: h})
		cancel()
		if err == nil {
			ws.SetReadLimit(16 << 20)
			return ws, nil
		}
		if id := heldFor(resp); id != "" {
			if err := tg.client.waitForYes(ctx, id); err != nil {
				return nil, err
			}
			continue
		}
		if resp != nil && resp.Body != nil {
			raw, _ := io.ReadAll(resp.Body)
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(raw, &e) == nil && e.Error != "" {
				return nil, errors.New(e.Error)
			}
		}
		return nil, err
	}
}

// mcpCaller is an MCP client: the name it gave when it connected (or gives with each request, in the
// protocol's newer versions), and its progress messages, which also keep it from giving up while a
// question waits.
func mcpCaller(ctx context.Context, req *mcp.CallToolRequest) caller {
	c := caller{waiting: func(string, time.Duration) {}}
	if req == nil || req.Params == nil {
		return c
	}
	if info, ok := req.Params.Meta[mcp.MetaKeyClientInfo].(map[string]any); ok {
		title, _ := info["title"].(string)
		name, _ := info["name"].(string)
		c.agent = firstNonEmpty(title, name)
	}
	if req.Session == nil {
		return c
	}
	if p := req.Session.InitializeParams(); c.agent == "" && p != nil && p.ClientInfo != nil {
		c.agent = firstNonEmpty(p.ClientInfo.Title, p.ClientInfo.Name)
	}
	if token := req.Params.GetProgressToken(); token != nil {
		c.waiting = func(line string, waited time.Duration) {
			_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Message: line, Progress: waited.Seconds()})
		}
	}
	return c
}
