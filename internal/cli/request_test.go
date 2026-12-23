package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/servera-build/servera/internal/model"
)

// requestShop is an installation that refuses a new service as the server does, and keeps what it is sent.
func requestShop(t *testing.T) *[]map[string]any {
	t.Helper()
	created := &[]map[string]any{}
	installation(t, func(method, path string, body map[string]any) (int, string) {
		switch {
		case method == http.MethodPost && path == "/projects/p1/services":
			var in struct {
				Source       model.SourceConfig `json:"source"`
				CronSchedule string             `json:"cronSchedule"`
			}
			raw, _ := json.Marshal(body)
			_ = json.Unmarshal(raw, &in)
			cfg := model.ServiceConfig{Source: in.Source}
			cfg.Deploy.CronSchedule = in.CronSchedule
			if err := cfg.Validate(); err != nil {
				said, _ := json.Marshal(map[string]string{"error": err.Error()})
				return http.StatusUnprocessableEntity, string(said)
			}
			*created = append(*created, body)
			return http.StatusCreated, `{"id":"s9","name":"ping"}`
		case method == http.MethodPut && path == "/services/s9/config":
			*created = append(*created, body)
		case strings.HasSuffix(path, "/tcp-proxies"):
			return http.StatusOK, `[]`
		}
		return shop(method, path, body)
	})
	return created
}

// A request is refused without its schedule, so config as code creates it with one.
func TestConfigCreatesARequest(t *testing.T) {
	created := requestShop(t)
	file := writeTS(t, map[string]string{"servera.ts": `
import { defineConfig, service } from "servera/config";
export default defineConfig({ project: "shop", services: [
  service("ping", { source: { request: { url: "https://example.com/daily", method: "POST" } }, deploy: { cronSchedule: "0 6 * * *" } }),
  service("proxy", { source: { image: "nginx:1.27" } }),
] });`})
	out, err := said(t, "config", "plan", "-f", file)
	if err != nil || !strings.Contains(out, "request to https://example.com/daily") || !strings.Contains(out, "image source nginx:1.27") || strings.Contains(out, "nil") {
		t.Errorf("the plan: %v\n%s", err, out)
	}
	if _, err := said(t, "config", "apply", "-y", "--no-deploy", "-f", file); err != nil {
		t.Fatal(err)
	}
	if len(*created) == 0 || (*created)[0]["cronSchedule"] != "0 6 * * *" {
		t.Fatalf("created %v", *created)
	}
	for _, body := range *created {
		if src, _ := body["source"].(map[string]any); src["type"] == "image" && body["cronSchedule"] != nil {
			t.Errorf("an image got a schedule: %v", body)
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "servera.json"), []byte(`{"project":"shop","services":{"ping":{"config":{"source":{"type":"http","request":{"url":"https://example.com"}}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := said(t, "config", "apply", "-y", "-f", filepath.Join(filepath.Dir(file), "servera.json")); err == nil || !strings.Contains(err.Error(), "cronSchedule is required") {
		t.Errorf("without a schedule: %v", err)
	}
}

func TestAddARequest(t *testing.T) {
	created := requestShop(t)
	want := map[string]any{"type": "http", "request": map[string]any{"url": "https://example.com/daily", "method": "POST"}}
	check := func(how string) {
		t.Helper()
		if len(*created) != 1 {
			t.Fatalf("%s: %d created", how, len(*created))
		}
		body := (*created)[0]
		if !reflect.DeepEqual(body["source"], want) || body["cronSchedule"] != "0 6 * * *" || body["deploy"] != true {
			t.Errorf("%s: %v", how, body)
		}
		*created = nil
	}
	if _, err := said(t, "add", "--url", "https://example.com/daily", "--method", "post", "--cron", "0 6 * * *"); err != nil {
		t.Fatal(err)
	}
	check("servera add")
	for args, says := range map[string]string{
		"--url https://example.com": "--cron",
		"-s web --cron @daily":      "--cron goes with",
		"-i nginx --method POST":    "--method goes with --url",
	} {
		if _, err := said(t, append([]string{"add"}, strings.Fields(args)...)...); err == nil || !strings.Contains(err.Error(), says) || len(*created) != 0 {
			t.Errorf("add %s: %v, %d created", args, err, len(*created))
		}
	}

	ct, st := mcp.NewInMemoryTransports()
	ss, err := NewMCPServer().Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "some-agent", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	call := func(args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "create-service", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := call(map[string]any{"url": "https://example.com/daily", "method": "post", "cronSchedule": "0 6 * * *"}); res.IsError {
		t.Fatalf("%v", res.Content[0])
	}
	check("create-service")
	if res := call(map[string]any{"url": "https://example.com/daily"}); !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "cronSchedule is required") {
		t.Errorf("without a schedule: %v", res.Content[0])
	}
}
