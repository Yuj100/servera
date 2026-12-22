package server

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseLogLine(t *testing.T) {
	cases := []struct {
		line       string
		level, msg string
		attrs      map[string]any
	}{
		{`{"level":"info","msg":"scheduler: job ok","name":"post_fanout","durationMs":43}`, "info", "scheduler: job ok",
			map[string]any{"name": "post_fanout", "durationMs": 43.0}},
		{`{"level":50,"message":"db down"}`, "error", "db down", nil},
		{`{"severity":"WARNING","event":"slow"}`, "warn", "slow", nil},
		{`{"level":"info","msg":"retrying after TypeError: x"}`, "info", "retrying after TypeError: x", nil},
		{`{"msg":"TypeError: x"}`, "error", "TypeError: x", nil},
		{`{"route":"/x"}`, "info", `{"route":"/x"}`, map[string]any{"route": "/x"}},
		{`{"t":{"$date":"2026-12-08T08:31:15Z"},"s":"W","c":"CONTROL","ctx":"main","msg":"Access control is not enabled"}`, "warn", "Access control is not enabled",
			map[string]any{"t": map[string]any{"$date": "2026-12-08T08:31:15Z"}, "c": "CONTROL", "ctx": "main"}},
		{"panic: nil map", "error", "panic: nil map", nil},
		{"{not json", "info", "{not json", nil},
	}
	for _, c := range cases {
		level, msg, attrs := parseLogLine(c.line)
		if level != c.level || msg != c.msg || !reflect.DeepEqual(attrs, c.attrs) {
			t.Fatalf("%q: got %q %q %v", c.line, level, msg, attrs)
		}
	}
}

func TestParseLogQuery(t *testing.T) {
	got := parseLogQuery(`timeout @service:api -@level:info "connection reset" OR @route:/api/*`)
	want := [][]logTerm{
		{{Value: "timeout"}, {Key: "service", Value: "api"}, {Negate: true, Key: "level", Value: "info"}, {Value: "connection reset"}},
		{{Key: "route", Value: "/api/*"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if g := parseLogQuery("  AND  "); len(g) != 0 {
		t.Fatalf("empty query: %+v", g)
	}
}

func TestSQLFilter(t *testing.T) {
	ids := func(name string) []string {
		if name == "api" {
			return []string{"11111111-1111-1111-1111-111111111111"}
		}
		return nil
	}
	where, args, err := sqlFilter(parseLogQuery(`50%_off @service:api OR -@route:/api/* @ghost:x`), []any{"env"}, ids)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, "message ILIKE $2") || !strings.Contains(where, "service_id = ANY($3::uuid[])") ||
		!strings.Contains(where, "NOT COALESCE(attributes->>$4 ILIKE $5, FALSE)") || !strings.Contains(where, " OR ") {
		t.Fatalf("where: %s", where)
	}
	if args[1] != `%50\%\_off%` || args[4] != "/api/%" {
		t.Fatalf("args escaped and wildcarded: %#v", args)
	}
	// An unknown service matches nothing rather than everything.
	where, _, _ = sqlFilter(parseLogQuery(`@service:nope`), nil, ids)
	if !strings.Contains(where, "FALSE") {
		t.Fatalf("unknown service: %s", where)
	}
	// Field names cannot carry SQL.
	if _, _, err := sqlFilter(parseLogQuery(`@a'b:1`), nil, ids); err == nil {
		t.Fatal("bad field name accepted")
	}
}

func TestLineText(t *testing.T) {
	if got := lineText("plain", nil); got != "plain" {
		t.Fatal(got)
	}
	got := lineText("scheduler: job ok", []byte(`{"name":"post_fanout","durationMs":43,"note":"two words"}`))
	if got != `scheduler: job ok durationMs=43 name=post_fanout note="two words"` {
		t.Fatalf("got %q", got)
	}
}
