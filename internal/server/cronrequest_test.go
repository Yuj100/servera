package server

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/model"
)

// The command is run as the agent runs it, by a shell, against a server that says what it got.
func TestRequestCommand(t *testing.T) {
	for _, tool := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs " + tool)
		}
	}
	var mu sync.Mutex // held while the server answers
	var got *http.Request
	var body string
	tries, status := 0, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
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
		mu.Lock()
		tries = 0
		mu.Unlock()
		out, err := exec.Command("sh", "-c", cmd).CombinedOutput()
		mu.Lock()
		defer mu.Unlock()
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

// What goes over the wire when there is no body: some servers answer 411 to a POST that does not say so.
func TestRequestWithoutABody(t *testing.T) {
	for _, tool := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs " + tool)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	heads := make(chan string, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			var head strings.Builder
			for r := bufio.NewReader(c); !strings.HasSuffix(head.String(), "\r\n\r\n"); {
				line, err := r.ReadString('\n')
				head.WriteString(line)
				if err != nil {
					break
				}
			}
			_, _ = io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
			c.Close()
			heads <- strings.ToLower(head.String())
		}
	}()
	for _, tc := range []struct {
		method        string
		headers       []string
		body          string
		length, typed string // empty: not sent
	}{
		{method: "POST", length: "0"},
		{method: "PUT", length: "0"},
		{method: "PATCH", length: "0", headers: []string{"X-Key: a"}},
		{method: "POST", length: "0", body: "${{EMPTY}}"},
		{method: "POST", length: "0", headers: []string{"content-type: application/xml"}, typed: "application/xml"},
		{method: "GET"},
		{method: "DELETE"},
		{method: "POST", length: "2", body: "{}", typed: "application/json"},
	} {
		cmd, err := requestCommand(&model.RequestConfig{URL: "http://" + ln.Addr().String(), Method: tc.method, Headers: tc.headers, Body: tc.body}, map[string]string{"EMPTY": ""})
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("sh", "-c", cmd).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", tc.method, err, out)
		}
		head := <-heads
		for name, want := range map[string]string{"content-length": tc.length, "content-type": tc.typed} {
			_, got, _ := strings.Cut(head, "\r\n"+name+": ")
			if got, _, _ = strings.Cut(got, "\r\n"); got != want {
				t.Errorf("%s %v %q: %s is %q, want %q", tc.method, tc.headers, tc.body, name, got, want)
			}
		}
	}
}

// A variable's value can make a header what the settings would refuse. The run says which, not the value.
func TestRequestHeadersOnceFilledIn(t *testing.T) {
	env := map[string]string{"OK": "s3cret", "LINES": "s3cret\nX-Admin: yes", "CR": "s3cret\r", "EMPTY": "", "BLANK": " \t"}
	for _, tc := range []struct{ header, says string }{
		{"Authorization: Bearer ${{OK}}", ""},
		{"Authorization: Bearer ${{EMPTY}}", ""},
		{"Authorization: Bearer ${{ LINES }}", "the header Authorization uses ${{ LINES }}, which has a line break in it"},
		{"X-Key: ${{CR}}", "the header X-Key uses ${{CR}}"},
		{"X-Key: ${{EMPTY}}", "the header X-Key is empty"},
		{"X-Key: ${{BLANK}}", "the header X-Key is empty"},
		{"${{EMPTY}}: a", "the header ${{EMPTY}} has no valid name"},
		{"X-Key: ${{NOPE}}", "uses ${{NOPE}}, which is not a variable"},
	} {
		cmd, err := requestCommand(&model.RequestConfig{URL: "https://example.com", Headers: []string{tc.header}}, env)
		switch {
		case tc.says == "" && err != nil:
			t.Errorf("%s: %v", tc.header, err)
		case tc.says != "" && err == nil:
			t.Errorf("%s became %s", tc.header, cmd)
		case err != nil && (!strings.Contains(err.Error(), tc.says) || strings.Contains(err.Error(), "s3cret")):
			t.Errorf("%s: %v", tc.header, err)
		}
	}
}

// A variable can spoil the URL too: what is said names it, and not what it holds.
func TestRequestURLOnceFilledIn(t *testing.T) {
	env := map[string]string{"KEY": "s3cret\n", "SPACE": "s3 cret", "BASE": "s3cret.example.com", "OK": "fine"}
	for url, says := range map[string]string{
		"https://example.com/${{OK}}":                        "",
		"https://example.com/run?key=${{KEY}}&a=${{OK}}":     "the request uses ${{KEY}} in its URL, with a space or a line break in the value: a URL has none",
		"https://example.com/${{ SPACE }}/${{KEY}}/${{KEY}}": "the request uses ${{ SPACE }} and ${{KEY}} in its URL, with a space",
		"${{BASE}}/jobs/${{OK}}":                             "the request uses ${{BASE}} and ${{OK}} in its URL, which is no http:// or https:// address once filled in",
	} {
		cmd, err := requestCommand(&model.RequestConfig{URL: url}, env)
		switch {
		case says == "" && err != nil:
			t.Errorf("%s: %v", url, err)
		case says != "" && err == nil:
			t.Errorf("%s became %s", url, cmd)
		case err != nil && (!strings.HasPrefix(err.Error(), says) || strings.Contains(err.Error(), "cret")):
			t.Errorf("%s: %v", url, err)
		}
	}
}

// What no variable can be called would go to the other server as it is written.
func TestRequestNamesNoVariable(t *testing.T) {
	env := map[string]string{"OK": "fine", "TEXT": "${{NOT-A-NAME}}"}
	for _, tc := range []struct {
		r   model.RequestConfig
		ref string
	}{
		{model.RequestConfig{URL: "https://x.dev", Headers: []string{"Authorization: Bearer ${{CRON-TOKEN}}"}}, "${{CRON-TOKEN}}"},
		{model.RequestConfig{URL: "https://x.dev", Method: "POST", Body: `{"a":"${{A-B}}"}`}, "${{A-B}}"},
		{model.RequestConfig{URL: "https://x.dev/${{API-KEY}}"}, "${{API-KEY}}"},
		{model.RequestConfig{URL: "https://x.dev/${{ api-key }}"}, "${{ api-key }}"},
		{model.RequestConfig{URL: "https://x.dev/${{OK}"}, "${{OK}"},
		{model.RequestConfig{URL: "https://x.dev/${{OK}}", Method: "POST", Body: "${{TEXT}} $ {{OK}} ${OK}"}, ""}, // a value is sent as it is
	} {
		cmd, err := requestCommand(&tc.r, env)
		if tc.ref == "" && err != nil || tc.ref != "" && (err == nil || !strings.HasPrefix(err.Error(), "the request uses "+tc.ref+", which is not the name of a variable")) {
			t.Errorf("%+v: %v, %s", tc.r, err, cmd)
		}
	}
}

// The settings allow 64 KiB, but variables and quotes can make more of it than one argument may be.
func TestRequestTooLongForACommand(t *testing.T) {
	env := map[string]string{"A": strings.Repeat("a", 70_000), "HALF": strings.Repeat("a", 60_000)}
	for body, says := range map[string]string{
		"${{A}}":                    "",
		"${{HALF}}${{HALF}}":        "",
		"${{A}}${{A}}":              "the request is too long once its variables are filled in: 138 KiB, and at most 127 KiB can be sent",
		strings.Repeat("'", 60_000): "the request is too long",
	} {
		cmd, err := requestCommand(&model.RequestConfig{URL: "https://example.com", Method: "POST", Body: body}, env)
		switch {
		case says == "" && (err != nil || len(cmd) > 127<<10):
			t.Errorf("%.20s: %d bytes, %v", body, len(cmd), err)
		case says != "" && (err == nil || !strings.HasPrefix(err.Error(), says)):
			t.Errorf("%.20s: %d bytes, %v", body, len(cmd), err)
		}
	}
}

// The server that is called may say when to ask again, but not hold the job for hours.
func TestRequestRetryAfter(t *testing.T) {
	for _, tool := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs " + tool)
		}
	}
	for after, want := range map[string]int32{"1": 2, "3600": 1} {
		var tries atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			tries.Add(1)
			w.Header().Set("Retry-After", after)
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		cmd, err := requestCommand(&model.RequestConfig{URL: srv.URL, Retries: 1, TimeoutSeconds: 3600}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(cmd, "'--retry-max-time' '600'") || !strings.Contains(cmd, "'--max-time' '3600'") {
			t.Errorf("the command: %s", cmd)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		out, err := exec.CommandContext(ctx, "sh", "-c", cmd).CombinedOutput()
		// The status curl ends with is asked only where it waited: some versions, 8.18 among them, end with 0
		// when they give up on a Retry-After. The one of requestImage does not, and cron-request-test.sh
		// checks that with the image itself.
		if ctx.Err() != nil || err == nil && want > 1 || tries.Load() != want || !strings.Contains(string(out), "HTTP 503 in ") {
			t.Errorf("Retry-After: %s was asked %d times, want %d: %v, %s", after, tries.Load(), want, err, out)
		}
		cancel()
		srv.Close()
	}
}

func TestAnswerLog(t *testing.T) {
	run := func(batches ...[]string) []string {
		a := &answerLog{left: 20}
		var out []LogLine
		for _, b := range batches {
			ls := make([]LogLine, len(b))
			for i, l := range b {
				ls[i].Line = l
			}
			out = append(out, a.keep(ls)...)
		}
		var lines []string
		for _, l := range append(out, a.end()...) {
			lines = append(lines, l.Line)
		}
		return lines
	}
	const rest, ok = "The rest of the answer is left out: the log keeps 64 KiB of each run", "HTTP 200 in 0.1 s"
	const failed, status = "curl: (22) The requested URL returned error: 500", "HTTP 500 in 1.25 s"
	for name, tc := range map[string]struct {
		got, want []string
	}{
		"short":                 {run([]string{"a"}, []string{ok}), []string{"a", ok}},
		"many lines":            {run([]string{"0123456789", "0123456789", "x"}, []string{"y"}, []string{ok}), []string{"0123456789", "012345678", rest, ok}},
		"one long line":         {run([]string{strings.Repeat("é", 50), ok}), []string{strings.Repeat("é", 10), rest, ok}},
		"half a character":      {run([]string{"a" + strings.Repeat("é", 50)}), []string{"a" + strings.Repeat("é", 9), rest}},
		"only the end too much": {run([]string{"0123456789"}, []string{ok}), []string{"0123456789", ok}},
		"failed, tried again": {run([]string{"0123456789", failed, "HTTP 200 in 9 s", "0123456789"}, []string{failed, "0123456789", status}),
			[]string{"0123456789", rest, failed, status}},
	} {
		if !slices.Equal(tc.got, tc.want) {
			t.Errorf("%s: %q, want %q", name, tc.got, tc.want)
		}
	}
}

// What a request sends is a setting: while its image is not there yet, a deployment has no other code.
func TestRequestDeploymentChanges(t *testing.T) {
	request := Deployment{Config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceHTTP}}}
	before := request
	before.Source.Digest = "sha256:a"
	if deploymentChanges(request, before).Code {
		t.Error("a request not deployed yet has other code than the one before")
	}
	before.Config.Source = model.SourceConfig{Type: model.SourceImage, Image: "nginx"}
	if !deploymentChanges(request, before).Code {
		t.Error("a request in place of an image has the same code")
	}
}

func TestRequestConfig(t *testing.T) {
	check := func(schedule string, r *model.RequestConfig) error {
		c := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceHTTP, Request: r}}
		c.Deploy.CronSchedule = schedule
		return c.Validate()
	}
	const hourly = "0 * * * *"
	if err := check(hourly, &model.RequestConfig{URL: "https://example.com/${{ A }}/${{B}}"}); err != nil {
		t.Error(err)
	}
	if err := check(hourly, &model.RequestConfig{URL: "https://example.com", Method: "PUT", Headers: []string{"X-Key: a b", "X-Other:c"}, Retries: 10}); err != nil {
		t.Error(err)
	}
	if check("", &model.RequestConfig{URL: "https://example.com"}) == nil || check(hourly, nil) == nil {
		t.Error("no schedule or no request is fine")
	}
	for _, r := range []model.RequestConfig{
		{}, {URL: "https://example.com/a b/${{OK}}"}, {URL: "ftp://example.com"}, {URL: "https://"}, {URL: "https://example.com/a b"},
		{URL: "https://example.com", Method: "HEAD"}, {URL: "https://example.com", Retries: 11}, {URL: "https://example.com", TimeoutSeconds: -1},
		{URL: "https://example.com", Headers: []string{"@/etc/passwd"}}, {URL: "https://example.com", Headers: []string{"X: a\nY: b"}}, {URL: "https://example.com", Headers: []string{"X:"}},
		{URL: "https://example.com", Body: strings.Repeat("a", 65<<10)},
	} {
		if check(hourly, &r) == nil {
			t.Errorf("%.80v is fine", r)
		}
	}
}
