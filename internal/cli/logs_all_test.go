package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// A stack trace is one message: what another service wrote in between stands after it.
func TestLogsOfAllServicesKeepAStackTraceWhole(t *testing.T) {
	line := func(ms int, text string) string {
		return fmt.Sprintf(`{"ts":"2026-03-01T10:00:00.%03dZ","line":%q}`, ms, text)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lines := []string{line(2, "GET /"), line(500, "GET /next")}
		if strings.Contains(r.URL.Path, "/s1/") {
			lines = []string{line(1, "TypeError: x is undefined"), line(3, "    at main (x.js:1)"), line(4, "    at run (x.js:9)")}
		}
		_, _ = fmt.Fprintf(w, `{"lines":[%s]}`, strings.Join(lines, ","))
	}))
	defer srv.Close()
	api, web := CanvasService{}, CanvasService{}
	api.Service.ID, api.Service.Name, web.Service.ID, web.Service.Name = "s1", "api", "s2", "web"
	outR, outW, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = outW
	err := allServiceLogs(t.Context(), &target{client: &Client{URL: srv.URL, HTTP: srv.Client()}}, []CanvasService{web, api}, 200, false, false, func(LogLine) bool { return true }, false)
	os.Stdout = stdout
	outW.Close()
	out, _ := io.ReadAll(outR)
	want := "api  TypeError: x is undefined\napi      at main (x.js:1)\napi      at run (x.js:9)\nweb  GET /\nweb  GET /next\n"
	if err != nil || string(out) != want {
		t.Errorf("%v\n%s\nwant\n%s", err, out, want)
	}
}
