package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
		case method == http.MethodPost && path == "/services/s9/deployments":
			*created = append(*created, map[string]any{"deployed": true})
			return http.StatusCreated, `{"id":"d9"}`
		case method == http.MethodPut && path == "/services/s9/config":
			*created = append(*created, body)
		case strings.HasSuffix(path, "/tcp-proxies"):
			return http.StatusOK, `[]`
		}
		return shop(method, path, body)
	})
	return created
}

// A plan is printed in CI logs: what a URL may hold as a secret is not in it.
func TestAPlanHidesARequestsSecrets(t *testing.T) {
	for url, want := range map[string]string{
		"https://me:pw@x.dev/a?key=s3cret": "request to https://x.dev/a",
		"https://x.dev/daily":              "request to https://x.dev/daily",
	} {
		if got := sourceDetail(map[string]any{"type": "http", "request": map[string]any{"url": url}}); got != want {
			t.Errorf("%s: %s", url, got)
		}
	}
}

// A redeploy repeats the code of the last deployment. A service whose change asks for another image or
// another build is deployed from what the file says instead, and the plan says which it is.
func TestApplyDeploysAnotherSource(t *testing.T) {
	const deploy = `, "deploy": {"cronSchedule": "@daily"}}`
	const image, request = `{"source": {"type": "image", "image": "nginx"}` + deploy, `{"source": {"type": "http", "request": {"url": "https://a.dev"}}` + deploy
	const repo = `{"source": {"type": "repo", "repo": "acme/shop", "branch": "main", "autoDeploy": true}, "build": {"builder": "railpack"}` + deploy
	const code = `{"source": {"type": "code", "runtime": "node", "bundle": "aa", "mode": "http"}` + deploy
	const upload = `{"source": {"type": "", "autoDeploy": false}` + deploy
	const fromSource, again = "/services/s1/deployments", "/deployments/d1/redeploy"
	with := func(cfg, old, new string) string {
		if !strings.Contains(cfg, old) {
			t.Fatalf("no %s in %s", old, cfg)
		}
		return strings.Replace(cfg, old, new, 1)
	}
	for name, tc := range map[string]struct{ live, file, want string }{
		"another image":                   {image, with(image, `"nginx"`, `"nginx:1.28"`), fromSource},
		"another image and schedule":      {image, with(with(image, `"nginx"`, `"nginx:1.28"`), "@daily", "@hourly"), fromSource},
		"an image's window for updates":   {image, with(image, `"nginx"`, `"nginx", "autoUpdate": {"startHour": 2, "endHour": 4}`), again},
		"a build setting beside an image": {image, `{"build": {"buildCommand": "make"}}`, again},
		"another repository":              {repo, with(repo, "acme/shop", "acme/web"), fromSource},
		"another branch":                  {repo, with(repo, "main", "next"), fromSource},
		"another directory":               {repo, with(repo, `"main"`, `"main", "rootDir": "web"`), fromSource},
		"another builder":                 {repo, with(repo, "railpack", "dockerfile"), fromSource},
		"built on a build server":         {repo, with(repo, `"railpack"`, `"railpack", "buildServer": true`), again},
		"no deploy on push":               {repo, with(repo, "true", "false"), again},
		"a repository's replicas":         {repo, `{"deploy": {"replicas": 2}}`, again},
		"a function's files":              {code, with(code, "aa", "bb"), fromSource},
		"a function's runtime":            {code, with(code, "node", "bun"), fromSource},
		"a function's mode":               {code, with(code, "http", "worker"), fromSource},
		"a function's schedule":           {code, with(code, "@daily", "@hourly"), again},
		"another build of an upload":      {upload, `{"build": {"dockerfilePath": "web/Dockerfile"}}`, fromSource},
		"an upload's schedule":            {upload, with(upload, "@daily", "@hourly"), again},
		"a request in place of an image":  {image, request, "/services/s1/deployments"},
		"an image in place of a request":  {request, image, "/services/s1/deployments"},
		"another URL":                     {request, strings.Replace(request, "a.dev", "b.dev", 1), "/services/s1/deployments"},
		"another schedule":                {request, strings.Replace(request, "@daily", "@hourly", 1), "/deployments/d1/redeploy"},
	} {
		sent := installation(t, func(method, path string, body map[string]any) (int, string) {
			switch {
			case strings.HasSuffix(path, "/canvas"):
				return http.StatusOK, `{"services":[{"service":{"id":"s1","name":"ping"},"config":` + tc.live + `}]}`
			case strings.HasSuffix(path, "/tcp-proxies"):
				return http.StatusOK, `[]`
			case method == http.MethodGet && path == "/services/s1/config":
				return http.StatusOK, tc.live
			case method == http.MethodGet && path == "/services/s1/deployments":
				return http.StatusOK, `[{"id":"d1","status":"active"}]`
			}
			return shop(method, path, body)
		})
		file := filepath.Join(t.TempDir(), "servera.json")
		if err := os.WriteFile(file, []byte(`{"project":"shop","services":{"ping":{"config":`+tc.file+`}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		says, not := "deployed from its source", "redeployed with its current code"
		if tc.want == again {
			says, not = not, says
		}
		if out, err := said(t, "config", "plan", "-f", file); err != nil || !strings.Contains(out, says) || strings.Contains(out, not) {
			t.Errorf("%s: the plan: %v\n%s", name, err, out)
		}
		if out, err := said(t, "config", "apply", "-y", "-f", file); err != nil || strings.Join(*sent, ", ") != "PUT /services/s1/config, POST "+tc.want {
			t.Errorf("%s: sent %q, %v\n%s", name, *sent, err, out)
		}
		if out, err := said(t, "config", "apply", "-y", "--no-deploy", "-f", file); err != nil || strings.Contains(out, "deployed") {
			t.Errorf("%s: without a deployment: %v\n%s", name, err, out)
		}
	}
}

// An empty value says what the server says by leaving the key out: nothing changes, and nothing is
// deployed. Not so where a setting that is left out is on, or has a default.
func TestAnEmptyValueChangesNothing(t *testing.T) {
	const live = `{"source":{"type":"repo","repo":"acme/shop","autoDeploy":false},"build":{},"deploy":{"resources":{}},"networking":{},"backup":{}}`
	for file, changes := range map[string]bool{
		`{"source": {"rootDir": "", "branch": "", "watchPaths": []}}`:               false,
		`{"build": {"spaFallback": false, "buildCommand": ""}}`:                     false,
		`{"deploy": {"replicas": 0, "resources": {"cpus": 0}, "startCommand": ""}}`: false,
		`{"source": {"repo": ""}}`:                                                  true,
		`{"source": {"autoDeploy": true}}`:                                          true,
		`{"deploy": {"pageCheck": false}}`:                                          true,
		`{"deploy": {"overlapSeconds": 0}}`:                                         true,
		`{"backup": {"pitr": false}}`:                                               true,
		`{"deploy": {"scale": {}}}`:                                                 true,
	} {
		sent := configured(t, `{"service":{"id":"s1","name":"web"},"config":`+live+`}`, map[string]string{})
		out, err := said(t, "config", "apply", "-y", "-f", configFile(t, `{"project":"shop","services":{"web":{"config":`+file+`}}}`))
		if err != nil || (len(*sent) > 0) != changes {
			t.Errorf("%s: sent %q, %v\n%s", file, *sent, err, out)
		}
	}
}

// ownWhenEmpty names every plain setting of which the server tells an empty value from none.
func TestOwnWhenEmpty(t *testing.T) {
	var own []string
	var walk func(prefix string, t reflect.Type)
	walk = func(prefix string, t reflect.Type) {
		for i := range t.NumField() {
			key, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			switch f := t.Field(i).Type; {
			case f.Kind() == reflect.Struct:
				walk(prefix+key+".", f)
			case f.Kind() == reflect.Pointer && f.Elem().Kind() == reflect.Struct:
				walk(prefix+key+".", f.Elem())
			case f.Kind() == reflect.Pointer:
				own = append(own, prefix+key)
			}
		}
	}
	walk("", reflect.TypeFor[model.ServiceConfig]())
	slices.Sort(own)
	if want := slices.Sorted(slices.Values(ownWhenEmpty)); !slices.Equal(own, want) {
		t.Errorf("the settings have %q, the list %q", own, want)
	}
}

// A service without a source is left for an upload. Any other refusal of a deployment is said as it is.
func TestApplySaysWhyNothingWasDeployed(t *testing.T) {
	for live, want := range map[string]string{
		`{"source":{"type":"repo","repo":"acme/shop","branch":"refs/pull/7/head"}}`: "run its commit in the project's settings",
		`{"source":{"type":""}}`: "",
	} {
		installation(t, func(method, path string, body map[string]any) (int, string) {
			switch {
			case strings.HasSuffix(path, "/canvas"):
				return http.StatusOK, `{"services":[{"service":{"id":"s1","name":"web"},"config":` + live + `}]}`
			case strings.HasSuffix(path, "/tcp-proxies"):
				return http.StatusOK, `[]`
			case path == "/services/s1/config":
				return http.StatusOK, live
			case method == http.MethodPost && path == "/services/s1/deployments":
				return http.StatusUnprocessableEntity, `{"error":"run its commit in the project's settings"}`
			}
			return shop(method, path, body)
		})
		out, err := said(t, "config", "apply", "-y", "-f", configFile(t, `{"project":"shop","services":{"web":{"config":{"build":{"buildCommand":"make"}}}}}`))
		if want == "" && (err != nil || !strings.Contains(out, "web has no source yet")) ||
			want != "" && (err == nil || !strings.Contains(err.Error(), want) || strings.Contains(out, "no source yet")) {
			t.Errorf("%s: %v\n%s", live, err, out)
		}
	}
}

// A variable alone brings no newer image or commit with it.
func TestApplyAVariableRepeatsTheDeployment(t *testing.T) {
	sent := configured(t, `{"service":{"id":"s1","name":"web"},"config":{"source":{"type":"image","image":"nginx:1.27"}}}`, map[string]string{})
	file := configFile(t, `{"project":"shop","services":{"web":{"config":{"source":{"type":"image","image":"nginx:1.27"}},"variables":{"K":"v"}}}}`)
	if out, err := said(t, "config", "apply", "-y", "-f", file); err != nil || strings.Join(*sent, ", ") != "PATCH /services/s1/variables, POST /deployments/d1/redeploy" {
		t.Errorf("sent %q, %v\n%s", *sent, err, out)
	}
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
		if len(*created) != 2 || (*created)[1]["deployed"] != true {
			t.Fatalf("%s: %v", how, *created)
		}
		body := (*created)[0]
		if !reflect.DeepEqual(body["source"], want) || body["cronSchedule"] != "0 6 * * *" || body["deploy"] != false {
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

	call := agentCall(t)
	if res := call("create-service", map[string]any{"url": "https://example.com/daily", "method": "post", "cronSchedule": "0 6 * * *"}); res.IsError {
		t.Fatalf("%v", res.Content[0])
	}
	check("create-service")
	if res := call("create-service", map[string]any{"url": "https://example.com/daily"}); !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "cronSchedule is required") {
		t.Errorf("without a schedule: %v", res.Content[0])
	}
}

// agentCall connects an agent to the MCP server, and calls its tools.
func agentCall(t *testing.T) func(tool string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := NewMCPServer().Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "some-agent", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return func(tool string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
}

// The server deploys a new service in every environment. A cron job does its work once: in the one asked
// for, or else the linked one.
func TestACronJobRunsInOneEnvironment(t *testing.T) {
	var asked []string // what was deployed, by the server at once or by a call
	envs := `[{"id":"e1","name":"production"},{"id":"e2","name":"staging"}]`
	refused := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		switch {
		case r.Method == http.MethodPost && path == "/projects/p1/services":
			var in struct{ Deploy bool }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Deploy {
				asked = append(asked, "everywhere")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"s9","name":"ping"}`)
		case r.Method == http.MethodPost && path == "/services/s9/deployments":
			if refused {
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":"not now"}`)
				return
			}
			asked = append(asked, r.URL.Query().Get("environment"))
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"d9"}`)
		case r.Method == http.MethodGet && path == "/projects/p1":
			_, _ = io.WriteString(w, `{"environments":`+envs+`}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()
	installation(t, shop) // the link and the settings
	t.Setenv("SERVERA_URL", srv.URL)
	const other = "only: it does not run in the project's other environments"
	for _, tc := range []struct{ args, deploys, says string }{
		{"--url https://example.com --cron @daily", "e1", "production " + other},
		{"--url https://example.com --cron @daily -e staging", "e2", "staging " + other},
		{"-i nginx --cron @daily -e staging", "e2", "staging " + other},
		{"-r acme/shop --cron @daily", "e1", "production " + other},
		{"-i nginx", "everywhere", ""},
	} {
		asked = nil
		out, err := said(t, append([]string{"add"}, strings.Fields(tc.args)...)...)
		if err != nil || strings.Join(asked, " ") != tc.deploys || !strings.Contains(out, tc.says) || tc.says == "" && strings.Contains(out, other) {
			t.Errorf("add %s: deployed %q, %v\n%s", tc.args, asked, err, out)
		}
	}
	call := agentCall(t)
	for _, tc := range []struct {
		args          map[string]any
		deploys, only string
	}{
		{map[string]any{"url": "https://example.com", "cronSchedule": "@daily", "environment": "staging"}, "e2", "staging"},
		{map[string]any{"repo": "acme/shop", "cronSchedule": "@daily"}, "e1", "production"},
		{map[string]any{"image": "nginx", "cronSchedule": "@daily", "deploy": false}, "", ""},
		{map[string]any{"name": "later", "cronSchedule": "@daily"}, "", ""}, // no source: nothing to deploy yet
		{map[string]any{"image": "nginx"}, "everywhere", ""},
	} {
		asked = nil
		res := call("create-service", tc.args)
		var made struct{ ID, DeployedOnlyIn string }
		if text := res.Content[0].(*mcp.TextContent).Text; res.IsError || json.Unmarshal([]byte(text), &made) != nil || made.ID != "s9" ||
			made.DeployedOnlyIn != tc.only || strings.Join(asked, " ") != tc.deploys {
			t.Errorf("create-service %v: deployed %q: %s", tc.args, asked, text)
		}
	}
	for _, tc := range []struct {
		args          map[string]any
		deploys, only string
	}{
		{map[string]any{"name": "f", "starter": "cron", "repo": "acme/shop", "environment": "staging"}, "e2", "staging"},
		{map[string]any{"name": "f", "starter": "cron"}, "e1", "production"},
		{map[string]any{"name": "f"}, "everywhere", ""},
	} {
		asked = nil
		res := call("create-function", tc.args)
		var made struct{ ID, DeployedOnlyIn string }
		if text := res.Content[0].(*mcp.TextContent).Text; res.IsError || json.Unmarshal([]byte(text), &made) != nil || made.ID != "s9" ||
			made.DeployedOnlyIn != tc.only || strings.Join(asked, " ") != tc.deploys {
			t.Errorf("create-function %v: deployed %q: %s", tc.args, asked, text)
		}
	}
	envs = `[{"id":"e1","name":"production"}]`
	if out, err := said(t, "add", "--url", "https://example.com", "--cron", "@daily"); err != nil || strings.Contains(out, "only") {
		t.Errorf("with one environment: %v\n%s", err, out)
	}
	refused = true
	if _, err := said(t, "add", "--url", "https://example.com", "--cron", "@daily"); err == nil || !strings.Contains(err.Error(), "ping was created, but could not be deployed in production: not now") {
		t.Errorf("a deployment that cannot begin: %v", err)
	}
}

// A request that becomes an image or a repository leaves nothing behind, its headers least of all.
func TestConnectingASourceEndsTheRequest(t *testing.T) {
	var saved map[string]any
	installation(t, func(method, path string, body map[string]any) (int, string) {
		if path == "/services/s1/config" {
			if method == http.MethodPut {
				saved = body
			}
			return http.StatusOK, `{"source":{"type":"http","request":{"url":"https://example.com","headers":["Authorization: s3cret"]}},"deploy":{"cronSchedule":"@daily"}}`
		}
		return shop(method, path, body)
	})
	call := agentCall(t)
	for _, args := range []map[string]any{{"image": "nginx"}, {"repo": "acme/shop"}} {
		saved = nil
		res := call("connect-service-source", args)
		raw, _ := json.Marshal(saved)
		if res.IsError || saved == nil || strings.Contains(string(raw), "request") || !strings.Contains(string(raw), "@daily") {
			t.Errorf("%v: %s, %v", args, raw, res.Content[0])
		}
	}
}

func TestCronListSaysWhatARequestCalls(t *testing.T) {
	installation(t, func(method, path string, body map[string]any) (int, string) {
		if strings.HasSuffix(path, "/canvas") {
			return http.StatusOK, `{"services":[
				{"service":{"id":"s1","name":"mail"},"config":{"source":{"type":"http","request":{"url":"https://me:s3cret@api.dev/a?key=s3cret","method":"POST","headers":["X: s3cret"],"body":"s3cret"}},"deploy":{"cronSchedule":"@daily"}}},
				{"service":{"id":"s2","name":"report"},"config":{"source":{"type":"image"},"deploy":{"cronSchedule":"@hourly","startCommand":"node report.js"}}}]}`
		}
		return shop(method, path, body)
	})
	for _, flag := range []string{"--json=false", "--json"} {
		out, err := said(t, "cron", "list", flag)
		if err != nil || !strings.Contains(out, "POST https://api.dev/a") || !strings.Contains(out, "node report.js") || strings.Contains(out, "s3cret") {
			t.Errorf("cron list %s: %v\n%s", flag, err, out)
		}
	}
	for raw, want := range map[string]string{
		"https://example.com":              "https://example.com",
		"https://example.com/#top":         "https://example.com/",
		"${{BASE}}/jobs?key=${{KEY}}":      "${{BASE}}/jobs",
		"https://${{USER}}:a@b.dev":        "https://b.dev",
		"https://a@b@c.dev/@someone?x=1#y": "https://c.dev/@someone",
	} {
		if got := openURL(raw); got != want {
			t.Errorf("%s became %s, want %s", raw, got, want)
		}
	}
}
