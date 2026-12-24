package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// templateShop is an installation with a saved template, Shop, and a built-in one, n8n. It keeps what it is sent.
func templateShop(t *testing.T) *map[string]map[string]any {
	t.Helper()
	got := &map[string]map[string]any{}
	installation(t, func(method, path string, body map[string]any) (int, string) {
		if method != http.MethodGet {
			(*got)[method+" "+path] = body
		}
		switch method + " " + path {
		case "GET /me":
			return 200, `{"workspaces":[{"id":"w1","name":"Acme"},{"id":"w2","name":"Not mine to list"}]}`
		case "GET /projects/p1":
			return 200, `{"project":{"id":"p1","workspaceId":"w1"},"environments":[{"id":"e1","name":"production"}]}`
		case "GET /stacks":
			return 200, `[{"key":"n8n","name":"n8n","description":"Workflows","category":"Automation"}]`
		case "GET /templates":
			return 200, `[{"key":"postgres","name":"PostgreSQL"}]`
		case "GET /workspaces/w1/templates":
			return 200, `[{"id":"t1","name":"Shop","description":"","services":[{"name":"api"},{"name":"worker"}],"asks":[{"id":"api.STRIPE_API_KEY","key":"STRIPE_API_KEY","secret":true,"for":["api"]}]},
				{"id":"t2","name":"n8n","description":"ours","services":[],"asks":[]}]`
		case "GET /workspaces/w2/templates":
			return 403, `{"error":"forbidden"}`
		case "POST /projects/p1/templates/t1", "POST /projects/p1/stacks/n8n":
			return 201, `[{"id":"s8","name":"api"},{"id":"s9","name":"worker"}]`
		case "GET /projects/p1/template":
			return 200, `{"values":[{"places":[{"service":"api","key":"JWT_SECRET"},{"service":"worker","key":"JWT_SECRET"}],"secret":true,"suggested":"generate"},
				{"places":[{"service":"api","key":"NOTE"}],"value":"hello","suggested":"keep"},{"places":[{"service":"","key":"REGION"}],"value":"eu","suggested":"keep"}]}`
		case "POST /projects/p1/template":
			return 201, `{"id":"t3","name":"Mine","services":[],"asks":[]}`
		case "DELETE /workspaces/w1/templates/t1":
			return 204, ``
		}
		return shop(method, path, body)
	})
	return got
}

func TestSavedTemplatesInTheCLI(t *testing.T) {
	got := templateShop(t)
	out, err := said(t, "templates")
	for _, want := range []string{"api, worker", "servera add -t Shop", "servera add -t t2", "servera add -t n8n", "servera add -d postgres"} {
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("templates: %v, no %q in\n%s", err, want, out)
		}
	}

	if _, err := said(t, "add", "-t", "shop"); err == nil || !strings.Contains(err.Error(), "Shop asks for api.STRIPE_API_KEY") {
		t.Errorf("without its answer: %v", err)
	}
	if _, err := said(t, "add", "-t", "shop", "-v", "STRIPE_API_KEY=a", "-v", "STRIPE_KEY=b"); err == nil || !strings.Contains(err.Error(), "does not ask for STRIPE_KEY") {
		t.Errorf("an answer it did not ask for: %v", err)
	}
	if len(*got) != 0 {
		t.Fatalf("something was made: %v", *got)
	}
	for _, given := range []string{"STRIPE_API_KEY=sk=1", "api.STRIPE_API_KEY=sk=1"} {
		clear(*got)
		out, err := said(t, "add", "-t", "shop", "-v", given)
		if raw, _ := json.Marshal((*got)["POST /projects/p1/templates/t1"]); err != nil || !strings.Contains(out, "worker") || string(raw) != `{"answers":{"api.STRIPE_API_KEY":"sk=1"}}` {
			t.Errorf("%s: %v, sent %s\n%s", given, err, raw, out)
		}
	}
	clear(*got)
	if _, err := said(t, "add", "-t", "n8n"); err != nil || (*got)["POST /projects/p1/stacks/n8n"] == nil {
		t.Errorf("the built-in template goes first: %v, %v", err, *got)
	}

	clear(*got)
	if _, err := said(t, "templates", "save", "Mine", "-y", "--ask", "api.NOTE", "--ask", "NOPE"); err == nil || !strings.Contains(err.Error(), "NOPE") || len(*got) != 0 {
		t.Errorf("a variable that is not there: %v, %v", err, *got)
	}
	if _, err := said(t, "templates", "save", "Mine"); err == nil || len(*got) != 0 {
		t.Errorf("saved without a yes: %v", err)
	}
	_, err = said(t, "templates", "save", "Mine", "-y", "--ask", "NOTE")
	raw, _ := json.Marshal((*got)["POST /projects/p1/template"])
	if want := `{"description":"","environmentId":"e1","name":"Mine","values":[{"key":"JWT_SECRET","service":"api","use":"generate"},{"key":"JWT_SECRET","service":"worker","use":"generate"},{"key":"NOTE","service":"api","use":"ask"},{"key":"REGION","service":"","use":"keep"}]}`; err != nil || string(raw) != want {
		t.Errorf("save: %v\n got %s\nwant %s", err, raw, want)
	}

	if _, err := said(t, "templates", "delete", "Shop"); err == nil || (*got)["DELETE /workspaces/w1/templates/t1"] != nil {
		t.Errorf("deleted without a yes: %v", err)
	}
	clear(*got)
	if _, err := said(t, "templates", "delete", "Shop", "-y"); err != nil || len(*got) != 1 {
		t.Errorf("delete: %v, %v", err, *got)
	}
}

func TestSavedTemplatesForAgents(t *testing.T) {
	got := templateShop(t)
	call := agentCall(t)
	text := func(tool string, args map[string]any) (string, bool) {
		res := call(tool, args)
		return res.Content[0].(*mcp.TextContent).Text, res.IsError
	}
	if out, bad := text("describe-template", map[string]any{"template": "shop"}); bad || !strings.Contains(out, `"kind": "saved"`) || !strings.Contains(out, "api.STRIPE_API_KEY") {
		t.Errorf("describe: %s", out)
	}
	if out, bad := text("deploy-template", map[string]any{"template": "Shop"}); !bad || !strings.Contains(out, "ask the person") {
		t.Errorf("without its answer: %s", out)
	}
	if out, bad := text("save-template", map[string]any{"dryRun": true, "values": map[string]string{"NOTE": "ask"}}); bad || !strings.Contains(out, `"use": "ask"`) || len(*got) != 0 {
		t.Errorf("dry run: %s, sent %v", out, *got)
	}
	if out, bad := text("save-template", map[string]any{"values": map[string]string{"NOTE": "forget"}}); !bad || len(*got) != 0 {
		t.Errorf("no such choice: %s", out)
	}
	if out, bad := text("deploy-template", map[string]any{"template": "Shop", "answers": map[string]string{"api.STRIPE_API_KEY": ""}}); bad || (*got)["POST /projects/p1/templates/t1"] == nil {
		t.Errorf("deploy: %s", out)
	}
	if out, bad := text("save-template", map[string]any{}); bad || (*got)["POST /projects/p1/template"]["name"] != "shop" {
		t.Errorf("save: %s", out)
	}
	if out, bad := text("delete-template", map[string]any{"template": "t1"}); bad {
		t.Errorf("delete: %s", out)
	}
}
