package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// The command is run as the agent runs it, by a shell, against a server that says what it got.
func TestRequestCommand(t *testing.T) {
	for _, tool := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs " + tool)
		}
	}
	var got *http.Request
	var body string
	tries, status := 0, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got, body = r, string(raw)
		tries++
		if r.URL.Path == "/second" && tries < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "the answer")
	}))
	defer srv.Close()
	env := map[string]string{"TOKEN": `s'e"c$(x)`, "BASE": srv.URL}
	send := func(r model.RequestConfig) (string, error) {
		t.Helper()
		cmd, err := requestCommand(&r, env)
		if err != nil {
			t.Fatal(err)
		}
		tries = 0
		out, err := exec.Command("sh", "-c", cmd).CombinedOutput()
		return string(out), err
	}

	out, err := send(model.RequestConfig{URL: "${{BASE}}/a?ids[]=1", Method: "POST", Headers: []string{"Authorization: Bearer ${{ TOKEN }}"}, Body: `{"it":"isn't $HOME"}`})
	if err != nil || !strings.Contains(out, "the answer") || !strings.Contains(out, "HTTP 200 in ") {
		t.Fatalf("%v: %s", err, out)
	}
	if got.Method != "POST" || got.URL.RawQuery != "ids[]=1" || got.Header.Get("Authorization") != "Bearer "+env["TOKEN"] ||
		got.Header.Get("Content-Type") != "application/json" || body != `{"it":"isn't $HOME"}` {
		t.Errorf("sent %s %s %v %q", got.Method, got.URL, got.Header, body)
	}
	if out, err := send(model.RequestConfig{URL: srv.URL + "/second", Retries: 1}); err != nil || tries != 2 || got.Method != "GET" {
		t.Errorf("a second try: %v after %d: %s", err, tries, out)
	}
	for _, status = range []int{http.StatusNotFound, http.StatusFound} {
		if out, err := send(model.RequestConfig{URL: srv.URL}); err == nil || tries != 1 {
			t.Errorf("%d passed for a success after %d: %s", status, tries, out)
		}
	}
	for _, url := range []string{"https://example.com/${{NOPE}}", "https://example.com/${{api.TOKEN}}", "file://${{TOKEN}}"} {
		if cmd, err := requestCommand(&model.RequestConfig{URL: url}, env); err == nil {
			t.Errorf("%s became %s", url, cmd)
		}
	}
}

func TestRequestConfig(t *testing.T) {
	check := func(schedule string, r *model.RequestConfig) error {
		c := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceHTTP, Request: r}}
		c.Deploy.CronSchedule = schedule
		return c.Validate()
	}
	const hourly = "0 * * * *"
	if err := check(hourly, &model.RequestConfig{URL: "https://example.com", Method: "PUT", Headers: []string{"X-Key: a b", "X-Other:c"}, Retries: 10}); err != nil {
		t.Error(err)
	}
	if check("", &model.RequestConfig{URL: "https://example.com"}) == nil || check(hourly, nil) == nil {
		t.Error("no schedule or no request is fine")
	}
	for _, r := range []model.RequestConfig{
		{}, {URL: "ftp://example.com"}, {URL: "https://"}, {URL: "https://example.com/a b"},
		{URL: "https://example.com", Method: "HEAD"}, {URL: "https://example.com", Retries: 11}, {URL: "https://example.com", TimeoutSeconds: -1},
		{URL: "https://example.com", Headers: []string{"@/etc/passwd"}}, {URL: "https://example.com", Headers: []string{"X: a\nY: b"}}, {URL: "https://example.com", Headers: []string{"X:"}},
		{URL: "https://example.com", Body: strings.Repeat("a", 65<<10)},
	} {
		if check(hourly, &r) == nil {
			t.Errorf("%.80v is fine", r)
		}
	}
}
