package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A script that asks for JSON learns of a failure as a person does: the JSON is whole, and the exit code
// is the one without --json.
func TestJSONKeepsTheExitCode(t *testing.T) {
	was := followEvery
	followEvery = time.Millisecond
	defer func() { followEvery = was }()
	const replaces = `{"zone":"example.com","hash":"h1","changes":[{"action":"update","before":{"type":"CNAME","content":"a"},"after":{"type":"CNAME","content":"b"}}]}`
	const loss = `{"id":"l1","state":"open","copy":{"state":"ready"}`
	for name, c := range map[string]struct {
		args    string
		answers map[string]string // by method and path; one that begins with "!" is an error
		fails   bool
	}{
		"a test restore that failed": {"backup drill", map[string]string{
			"POST /services/s1/backups/drills": `{"id":"t1","status":"running"}`,
			"GET /services/s1/backups/drills":  `[{"id":"t1","status":"failed","detail":"the file is damaged"}]`}, true},
		"a test restore that passed": {"backup drill", map[string]string{
			"POST /services/s1/backups/drills": `{"id":"t1","status":"running"}`,
			"GET /services/s1/backups/drills":  `[{"id":"t1","status":"succeeded","detail":"restored 3 tables","durationMs":5}]`}, false},
		"DNS that waits for a yes": {"domain dns shop.example.com", map[string]string{
			"GET /services/s1/domains": `[{"id":"d1","hostname":"shop.example.com"}]`, "GET /domains/d1/cloudflare": replaces}, true},
		"DNS that is set by hand": {"domain dns shop.example.com", map[string]string{
			"GET /services/s1/domains": `[{"id":"d1","hostname":"shop.example.com"}]`, "GET /domains/d1/cloudflare": `!{"error":"no token"}`}, true},
		"DNS that is there": {"domain dns shop.example.com", map[string]string{
			"GET /services/s1/domains": `[{"id":"d1","hostname":"shop.example.com"}]`, "GET /domains/d1/cloudflare": `{"done":true,"changes":[]}`}, false},
		"a webhook that did not arrive": {"webhook test", map[string]string{
			"GET /projects/p1/webhooks": `{"webhooks":[{"id":"h1"}]}`, "POST /webhooks/h1/test": `{"statusCode":500,"error":"HTTP 500","durationMs":3}`}, true},
		"a webhook that arrived": {"webhook test", map[string]string{
			"GET /projects/p1/webhooks": `{"webhooks":[{"id":"h1"}]}`, "POST /webhooks/h1/test": `{"statusCode":200,"durationMs":3}`}, false},
		"a list that cannot be read": {"status", map[string]string{"GET /needs": `!{"error":"internal error"}`}, true},
		"a list that can":            {"status", map[string]string{"GET /needs": `{"state":"fine","rows":[]}`}, false},
		"tables nobody watches": {"db missing -s web", map[string]string{
			"GET /projects/p1/losses": `[]`, "GET /services/s1/recovery": `{"pitr":false}`}, true},
		"no table is missing": {"db missing -s web", map[string]string{
			"GET /projects/p1/losses": `[]`, "GET /services/s1/recovery": `{"pitr":true}`}, false},
		"a copy that could not be made": {"db reopen", map[string]string{
			"GET /projects/p1/losses": `[{"id":"l1","state":"open"}]`, "POST /losses/l1/reopen": `{"id":"l1","copy":{"state":"failed","detail":"no space"}}`}, true},
		"tables that cannot come back": {"db bring-back --dry-run", map[string]string{
			"GET /projects/p1/losses": `[` + loss + `}]`, "GET /losses/l1/bring-back": `{"problem":"no space"}`}, true},
		"tables that did not come back": {"db bring-back -y", map[string]string{
			"GET /projects/p1/losses": `[` + loss + `}]`, "GET /losses/l1/bring-back": `{}`,
			"POST /losses/l1/bring-back": loss + `,"bringBack":{"state":"failed","detail":"no space"}}`}, true},
	} {
		installation(t, func(method, path string, body map[string]any) (int, string) {
			answer, ok := c.answers[method+" "+path]
			if text, broken := strings.CutPrefix(answer, "!"); broken {
				return http.StatusInternalServerError, text
			} else if ok {
				return http.StatusOK, text
			}
			return shop(method, path, body)
		})
		_, plain := said(t, strings.Fields(c.args)...)
		out, err := said(t, append(strings.Fields(c.args), "--json")...)
		if (plain != nil) != c.fails || (err != nil) != c.fails {
			t.Errorf("%s: %v without --json, %v with it", name, plain, err)
		}
		if !json.Valid([]byte(out)) {
			t.Errorf("%s: not JSON: %s", name, out)
		}
	}
}

// The function's status is in the JSON, so an answer of 500 is no failure of the command there.
func TestInvokeWithJSONLeavesTheStatusToTheReader(t *testing.T) {
	installation(t, func(method, path string, body map[string]any) (int, string) {
		switch {
		case strings.HasSuffix(path, "/canvas"):
			return http.StatusOK, `{"services":[{"service":{"id":"s1","name":"web"},"config":{"source":{"type":"code"}}}]}`
		case path == "/services/s1/invoke":
			return http.StatusOK, `{"status":500,"body":"broken"}`
		}
		return shop(method, path, body)
	})
	var exit *exitError
	if _, err := said(t, "functions", "invoke"); err == nil || errors.As(err, &exit) {
		t.Errorf("in words: %v", err)
	}
	if out, err := said(t, "functions", "invoke", "--json"); err != nil || !strings.Contains(out, `"status": 500`) {
		t.Errorf("as JSON: %v\n%s", err, out)
	}
}
