package cli

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// With --json, stdout has a JSON object a line and nothing else; what is for people goes to stderr.
func TestFunctionsKeepTheirWordsOutOfTheJSON(t *testing.T) {
	const code = `{"runtime":"bun","files":[{"path":"index.ts","content":"export default {}"}]}`
	installation(t, func(method, path string, body map[string]any) (int, string) {
		switch {
		case strings.HasSuffix(path, "/canvas"):
			return http.StatusOK, `{"services":[{"service":{"id":"s1","name":"web"},"config":{"source":{"type":"code"}}}]}`
		case path == "/functions/runtimes":
			return http.StatusOK, `[{"key":"bun"}]`
		case path == "/projects/p1/services":
			return http.StatusCreated, `{"id":"s1","name":"hello"}`
		case strings.HasSuffix(path, "/code"):
			return http.StatusOK, code
		case path == "/services/s1/deployments":
			return http.StatusCreated, `{"id":"d1"}`
		case path == "/deployments/d1/logs":
			return http.StatusOK, "event: logs\ndata: [{\"line\":\"started\"}]\n\nevent: deployment\ndata: {\"id\":\"d1\",\"status\":\"active\"}\n\nevent: end\ndata: {}\n\n"
		}
		return shop(method, path, body)
	})
	dir := filepath.Join(t.TempDir(), "hello")
	for _, c := range []struct{ args, words string }{
		{"functions new hello --dir " + dir, "Created function"}, // makes the folder that push reads
		{"functions push --dir " + dir, "Pushed"},
	} {
		args := strings.Fields(c.args)
		out, said, code := runCaught(t, append(args, "--json")...)
		if code != 0 || !strings.Contains(said, c.words) || !strings.Contains(out, "started") {
			t.Errorf("%s: %d\nstdout: %s\nstderr: %s", c.args, code, out, said)
		}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if !json.Valid([]byte(line)) {
				t.Errorf("%s: not JSON: %s", c.args, line)
			}
		}
	}
	if out, _, _ := runCaught(t, "functions", "push", "--dir", dir); !strings.Contains(out, "Pushed") {
		t.Errorf("without --json: %s", out)
	}
}
