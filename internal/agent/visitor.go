package agent

import (
	_ "embed"
	"maps"
	"net/http"
	"strings"
)

// ---- what a visitor sees when an app cannot answer ---------------------------------------------
//
// A browser gets a page that says what is the matter in a few words and opens the app by itself
// once it answers. It does not name Servera: the address is the app's. Programs keep their plain
// answers: only a GET that accepts HTML gets a page.

//go:embed visitor.html
var visitorHTML string

// pageHeader marks these pages, so the script in them knows the app's own answer from another one.
const pageHeader = "X-Servera-Page"

func visitorPage(title, body, waits string) string {
	return strings.NewReplacer("TITLE", title, "BODY", body, "WAITS", waits).Replace(visitorHTML)
}

var (
	// The agent holds the question until the app is awake, so the page asks again at once.
	wakingPage = visitorPage("Waking Up", "<i></i>", "0")
	awayPage   = visitorPage("Not Answering", "<p>This page opens by itself when it is back.</p>", "2,3,5,10,30")
	busyPage   = visitorPage("Too Many Requests", "<p>This page opens by itself in a moment.</p>", "10,20,30,60")
	emptyPage  = visitorPage("Nothing Is Here Yet", "", "5,10,30,60")
)

// wantsPage says whether r is a browser opening a page.
func wantsPage(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html")
}

// browsers is wantsPage as a matcher of the edge.
var browsers = obj{"method": []string{http.MethodGet}, "header": obj{"Accept": []string{"*text/html*"}}}

// pageAnswer is the edge's answer with a page; status may be a placeholder.
func pageAnswer(status any, page string, headers obj) obj {
	all := obj{}
	maps.Copy(all, headers)
	maps.Copy(all, obj{
		"Content-Type":  []string{"text/html; charset=utf-8"},
		"Cache-Control": []string{"no-store"},
		pageHeader:      []string{"1"},
	})
	return obj{"handler": "static_response", "status_code": status, "headers": all, "body": page}
}

// pageOr answers browsers with the page and everything else with plain. The page keeps plain's other
// headers: a crawler asks for HTML too, and Retry-After tells it to come back.
func pageOr(page string, plain obj) obj {
	headers, _ := plain["headers"].(obj)
	return obj{"handler": "subroute", "routes": []obj{
		{"match": []obj{browsers}, "handle": []obj{pageAnswer(plain["status_code"], page, headers)}, "terminal": true},
		{"handle": []obj{plain}},
	}}
}

// errorPages is what browsers get when a service does not answer the edge, or a client is turned
// away by its rate limit; without it they would show an empty page.
func errorPages() obj {
	page := func(html string, statuses ...string) obj {
		match := obj{"vars": obj{"{http.error.status_code}": statuses}}
		for k, v := range browsers {
			match[k] = v
		}
		return obj{"match": []obj{match}, "handle": []obj{pageAnswer("{http.error.status_code}", html, nil)}, "terminal": true}
	}
	return obj{"routes": []obj{
		page(awayPage, "502", "503", "504"),
		page(busyPage, "429"),
	}}
}
