package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// configured is an installation with these services on its canvas. As the real one, it makes a database
// with its volume, and refuses a second volume.
func configured(t *testing.T, services string, volumes map[string]string) *[]string {
	t.Helper()
	made := 0
	return installation(t, func(method, path string, body map[string]any) (int, string) {
		id, isVolume := strings.CutSuffix(strings.TrimPrefix(path, "/services/"), "/volumes")
		switch {
		case strings.HasSuffix(path, "/canvas"):
			return http.StatusOK, `{"services":[` + services + `]}`
		case path == "/templates":
			return http.StatusOK, `[{"key":"postgres","mountPath":"/var/lib/postgresql"},{"key":"valkey","mountPath":"/data"},{"key":"redis","mountPath":"/data"}]`
		case strings.HasSuffix(path, "/tcp-proxies") && method == http.MethodGet:
			return http.StatusOK, `[]`
		case method == http.MethodPost && path == "/projects/p1/services":
			made++
			id := fmt.Sprintf("new%d", made)
			if body["template"] != nil {
				volumes[id] = "the template's"
			}
			return http.StatusCreated, fmt.Sprintf(`{"id":%q,"name":%q}`, id, body["name"])
		case method == http.MethodPost && isVolume:
			if volumes[id] != "" {
				return http.StatusConflict, `{"error":"the service already has a volume"}`
			}
			volumes[id] = fmt.Sprint(body["mountPath"])
			return http.StatusCreated, `{}`
		case method == http.MethodGet && strings.HasSuffix(path, "/deployments"):
			if strings.HasPrefix(path, "/services/new") {
				return http.StatusOK, `[]`
			}
			return http.StatusOK, `[{"id":"d1","status":"active"}]`
		}
		return shop(method, path, body)
	})
}

func configFile(t *testing.T, text string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "servera.json")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// The guide's own example makes everything in it, in an empty project and at the first attempt.
func TestTheGuidesConfigApplies(t *testing.T) {
	guide, err := os.ReadFile("../../docs/guides/config-as-code.md")
	if err != nil {
		t.Fatal(err)
	}
	_, example, _ := strings.Cut(string(guide), "The file looks like this:\n\n```json\n")
	example, _, _ = strings.Cut(example, "```")
	volumes := map[string]string{}
	sent := configured(t, "", volumes)
	out, err := said(t, "config", "apply", "-y", "-f", configFile(t, example))
	if err != nil || strings.Contains(out, "add-volume") {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, id := range []string{"new1", "new2"} { // Postgres and api
		if !strings.Contains(strings.Join(*sent, ", "), "POST /services/"+id+"/deployments") {
			t.Errorf("%s was not deployed: %q", id, *sent)
		}
	}
}

// A pulled Redis names its template "redis", which add -d takes for Valkey.
func TestConfigMakesTheDatabaseItNames(t *testing.T) {
	for file, want := range map[string]string{"redis": "redis", "valkey": "valkey", "postgresql": "postgres"} {
		if got := fileTemplate(file); got != want {
			t.Errorf("template %q makes %q, not %q", file, got, want)
		}
	}
}

func TestConfigVolumes(t *testing.T) {
	const web = `{"service":{"id":"s1","name":"web"},"config":{},"volumes":[%s]}`
	at := func(paths ...string) string {
		var vs []string
		for _, p := range paths {
			vs = append(vs, `{"mountPath":"`+p+`"}`)
		}
		return fmt.Sprintf(web, strings.Join(vs, ","))
	}
	for name, tc := range map[string]struct{ live, service, adds, refused string }{
		"the first":               {at(), `"web": {"volumes": ["/data"]}`, "add-volume             /data", ""},
		"the same twice":          {at(), `"web": {"volumes": ["/data", "/data"]}`, "add-volume             /data", ""},
		"as it is":                {at("/data"), `"web": {"volumes": ["/data"]}`, "", ""},
		"several, as they are":    {at("/data", "/files"), `"web": {"volumes": ["/files", "/data"]}`, "", ""},
		"one with a new service":  {"", `"web": {"volumes": ["/data"]}`, "add-volume             /data", ""},
		"a database's own":        {"", `"db": {"template": "postgresql", "volumes": ["/var/lib/postgresql"]}`, "", ""},
		"a second":                {at("/data"), `"web": {"volumes": ["/data", "/files"]}`, "", "web: its volume is at /data, and apply neither moves it nor adds another: take /files out of its volumes"},
		"another path":            {at("/data"), `"web": {"volumes": ["/files"]}`, "", "take /files out"},
		"two at once":             {at(), `"web": {"volumes": ["/data", "/files"]}`, "", "web: apply gives a service one volume, and the file lists /data, /files: keep one of them"},
		"a database's, elsewhere": {"", `"db": {"template": "redis", "volumes": ["/var/lib/redis"]}`, "", "db: its volume is at /data"},
	} {
		sent := configured(t, tc.live, map[string]string{})
		// "a" comes first in the plan: it must not be made when what follows cannot be.
		file := configFile(t, `{"project":"shop","services":{"a": {"variables": {"K": "v"}}, `+tc.service+`}}`)
		out, err := said(t, "config", "plan", "-f", file)
		if tc.refused == "" && (err != nil || !strings.Contains(out, tc.adds) || strings.Count(out, "add-volume") != strings.Count(tc.adds, "add-volume")) ||
			tc.refused != "" && (err == nil || !strings.Contains(err.Error(), tc.refused)) {
			t.Errorf("%s: plan: %v\n%s", name, err, out)
		}
		out, err = said(t, "config", "apply", "-y", "-f", file)
		if tc.refused == "" && err != nil || tc.refused != "" && (err == nil || !strings.Contains(err.Error(), tc.refused) || len(*sent) != 0) {
			t.Errorf("%s: apply: %v, sent %q\n%s", name, err, *sent, out)
		}
	}
}

// Passed over in silence, a key would be missing from the environment while the plan says that it matches.
func TestConfigRefusesUnknownKeys(t *testing.T) {
	for text, want := range map[string]string{
		`{"project":"shop","services":{"web":{"variabels":{"K":"v"}}}}`:                                         "services.web.variabels is not a key this CLI knows. Did you mean variables? A newer one may know it: run servera upgrade",
		`{"project":"shop","services":{"web":{"domains":[{"generated":true},{"hostname":"a","protected":1}]}}}`: "services.web.domains[1].protected is not a key this CLI knows. There are hostname, generated, port.",
		// How a later release can keep an older CLI from reading its files.
		`{"format":2,"project":"shop","services":{}}`: "format is not a key this CLI knows. There are project, environment,",
		// Known: what editors use, any case, as before, and the settings, which the server checks.
		`{"$schema":"x","Project":"shop","environment":"production","sharedVariables":{"any":"v"},"services":{"web":{"tcpproxies":[1],"config":{"deploy":{"newer":1}},"variables":{"any":"v"}}}}`: "",
	} {
		_, err := readDoc(configFile(t, text), targetFlags{})
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), "servera.json: "+want)) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestConfigPlanAsJSON(t *testing.T) {
	configured(t, `{"service":{"id":"s1","name":"web"},"config":{"source":{"type":"image","image":"nginx:1.27"}}},{"service":{"id":"s2","name":"api"},"config":{}}`, map[string]string{})
	for text, want := range map[string]string{
		`{}`: `{"project":"shop","environment":"production","actions":[],"deploys":[]}`,
		`{"web":{"config":{"source":{"image":"nginx:1.28"}}},"api":{"variables":{"K":"v"}},"new":{}}`: `{"project":"shop","environment":"production","actions":[` +
			`{"service":"api","kind":"set-variables","detail":"K"},{"service":"new","kind":"create-service","detail":"empty service"},` +
			`{"service":"web","kind":"update-config","detail":"source.image"}],"deploys":[{"service":"api","fromSource":false},{"service":"web","fromSource":true}]}`,
	} {
		out, err := said(t, "config", "plan", "--json", "-f", configFile(t, `{"project":"shop","services":`+text+`}`))
		var plan iacPlan
		if err := json.Unmarshal([]byte(out), &plan); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got, _ := json.Marshal(plan); err != nil || string(got) != want || strings.Contains(out, "null") {
			t.Errorf("%s: %v\n got %s\nwant %s", text, err, got, want)
		}
	}
}

// Left out, automatic deploys are on where a service gets its repository, and stay as they are afterwards.
func TestConfigLeavesAutomaticDeploysAsTheyAre(t *testing.T) {
	const off, on = `"repo":"acme/web","autoDeploy":false`, `"repo":"acme/web","autoDeploy":true`
	live := func(source string) string {
		return `{"service":{"id":"s1","name":"web"},"config":{"source":{` + source + `}}}`
	}
	for name, tc := range map[string]struct {
		live, source string
		sent         any // autoDeploy in the settings sent; "" when none are
	}{
		"a new service":              {"", `repo: "acme/web"`, true},
		"a new service, off":         {"", `repo: "acme/web", autoDeploy: false`, false},
		"switched off since":         {live(`"type":"repo",` + off), `repo: "acme/web"`, ""},
		"switched off, a new branch": {live(`"type":"repo",` + off), `repo: "acme/web", branch: "next"`, nil},
		"switched on by the file":    {live(`"type":"repo",` + off), `repo: "acme/web", autoDeploy: true`, true},
		"on already":                 {live(`"type":"repo",` + on), `repo: "acme/web"`, ""},
		"an image before":            {live(`"type":"image","image":"nginx:1.27","autoDeploy":false`), `repo: "acme/web"`, true},
		"an upload before":           {live(`"type":"","autoDeploy":false`), `repo: "acme/web"`, true},
		"an image before, off":       {live(`"type":"image","image":"nginx:1.27","autoDeploy":false`), `repo: "acme/web", autoDeploy: false`, false},
		"an image":                   {live(`"type":"","autoDeploy":false`), `image: "nginx:1.27"`, nil},
	} {
		var got any = ""
		installation(t, func(method, path string, body map[string]any) (int, string) {
			switch {
			case strings.HasSuffix(path, "/canvas"):
				return http.StatusOK, `{"services":[` + tc.live + `]}`
			case strings.HasSuffix(path, "/tcp-proxies"):
				return http.StatusOK, `[]`
			case path == "/projects/p1/services":
				return http.StatusCreated, `{"id":"s1","name":"web"}`
			case strings.HasSuffix(path, "/config") && method != http.MethodGet:
				src, _ := body["source"].(map[string]any)
				got = src["autoDeploy"]
			}
			return shop(method, path, body)
		})
		file := writeTS(t, map[string]string{"servera.ts": `import { defineConfig, service } from "servera/config";
export default defineConfig({ project: "shop", services: [service("web", { source: { ` + tc.source + ` } })] });`})
		if out, err := said(t, "config", "apply", "-y", "--no-deploy", "-f", file); err != nil || got != tc.sent {
			t.Errorf("%s: sent %v, not %v, %v\n%s", name, got, tc.sent, err, out)
		}
	}
}

// Arguments that run without a shell come back as the list they are, and a file that starts the service another
// way takes them away.
func TestConfigKeepsStartArgs(t *testing.T) {
	const live = `{"source":{"type":"image","image":"traefik/whoami:v1.11.0"},"deploy":{"startArgs":["/whoami","--port","${{PORT}}","--name","it's $HOME"]}}`
	saved := ""
	installation(t, func(method, path string, body map[string]any) (int, string) {
		switch {
		case strings.HasSuffix(path, "/canvas"):
			return http.StatusOK, `{"services":[{"service":{"id":"s1","name":"web"},"config":` + live + `}]}`
		case strings.HasSuffix(path, "/tcp-proxies"):
			return http.StatusOK, `[]`
		case path == "/services/s1/config":
			if method == http.MethodPut {
				deploy, _ := json.Marshal(body["deploy"])
				saved = string(deploy)
			}
			return http.StatusOK, live
		}
		return shop(method, path, body)
	})
	for _, name := range []string{"servera.json", "servera.ts"} {
		file := filepath.Join(t.TempDir(), name)
		if out, err := said(t, "config", "pull", "-f", file); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		text, _ := os.ReadFile(file)
		if out, err := said(t, "config", "plan", "-f", file); err != nil || !strings.Contains(out, "No changes") || !strings.Contains(string(text), "startArgs") {
			t.Errorf("%s does not say what runs: %v\n%s\n%s", name, err, out, text)
		}
	}
	for deploy, want := range map[string]string{
		`{"startCommand":"/whoami --port $PORT"}`: `{"startArgs":[],"startCommand":"/whoami --port $PORT"}`,
		`{"startArgs":["/whoami"]}`:               `{"startArgs":["/whoami"]}`,
	} {
		out, err := said(t, "config", "apply", "-y", "--no-deploy", "-f", configFile(t, `{"project":"shop","services":{"web":{"config":{"deploy":`+deploy+`}}}}`))
		if err != nil || saved != want {
			t.Errorf("%s: %v, saved %s, not %s\n%s", deploy, err, saved, want, out)
		}
	}
}
