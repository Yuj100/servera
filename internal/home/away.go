package home

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"
)

// Away answers for a control plane that has stepped aside: a page for people, which looks again by
// itself, and 503 with Retry-After for programs. now says how far the move is.
func Away(now func() Progress) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := now()
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Retry-After", "5")
		h.Set("X-Servera-Moving", "1")
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/healthz" || !strings.Contains(r.Header.Get("Accept"), "text/html") {
			h.Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Servera is moving to another server. It is back in a moment.", "moving": p})
			return
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = awayPage.Execute(w, map[string]any{"To": p.To, "Expected": expected(p)})
	})
}

func expected(p Progress) string {
	if p.ExpectedSeconds <= 0 || p.Since.IsZero() {
		return ""
	}
	switch left := time.Until(p.Since.Add(time.Duration(p.ExpectedSeconds) * time.Second)); {
	case left <= 0:
		return "Almost there"
	case left < 90*time.Second:
		return "About a minute"
	default:
		return fmt.Sprintf("About %d minutes", int(left.Minutes()+0.5))
	}
}

var awayPage = template.Must(template.New("away").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta http-equiv="refresh" content="4"><meta name="color-scheme" content="light dark"><title>Servera is moving</title>
<style>
:root{--bg:#fff;--ink:#111;--soft:#6b6b70}
@media(prefers-color-scheme:dark){:root{--bg:#0c0c0e;--ink:#f5f5f7;--soft:#98989f}}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--bg);color:var(--ink);font:16px/1.5 -apple-system,BlinkMacSystemFont,Inter,"Segoe UI",sans-serif}
main{text-align:center;padding:24px}h1{font-size:28px;letter-spacing:-.02em;margin:0 0 6px;font-weight:600}p{margin:0;color:var(--soft)}
</style></head><body><main><h1>Servera is moving{{if .To}} to {{.To}}{{end}}</h1><p>{{if .Expected}}{{.Expected}}. {{end}}Your apps keep running.</p></main></body></html>`))
