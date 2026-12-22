package server

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// An alert says what is measured now, with its unit, in the words of the one list.
func TestMetricText(t *testing.T) {
	for metric, want := range map[string]string{
		"cpu_percent":     "91% CPU",
		"memory_mb":       "91 MB of memory",
		"memory_percent":  "91% of its memory",
		"restarts":        "91 restarts",
		"http_error_rate": "91.2% failed requests",
		"http_p95_ms":     "91 ms for 95% of requests",
		"http_requests":   "91 requests a minute",
	} {
		if got := metricText(metric, 91.2); got != want {
			t.Errorf("%s: %q, want %q", metric, got, want)
		}
	}
	for metric := range monitorMetrics {
		if got := metricText(metric, 91.2); metric != "http_requests" && got == metricText("http_requests", 91.2) {
			t.Errorf("%s has no words of its own", metric)
		}
	}
	threshold := 80.0
	err := monitorInput{Metric: "cpu", Threshold: &threshold}.apply(&Monitor{})
	if err == nil || !strings.Contains(err.Error(), "cpu_percent, http_error_rate, http_p95_ms, http_requests, memory_mb, memory_percent, restarts") {
		t.Errorf("a wrong metric: %v", err)
	}
}

func TestChatText(t *testing.T) {
	for typ, want := range map[string]string{
		EventNodeOffline:         "🔴 nas\nhttps://x",
		EventNodeDiskLow:         "🟡 nas\nhttps://x",
		EventDeploymentSucceeded: "🟢 nas\nhttps://x",
		EventTest:                "nas\nhttps://x",
	} {
		if got := chatText(&Event{ID: uuid.New(), Type: typ, Message: "nas", URL: "https://x"}); got != want {
			t.Errorf("%s: %q, want %q", typ, got, want)
		}
	}
}
