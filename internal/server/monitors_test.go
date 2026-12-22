package server

import "testing"

// A monitor nobody named is called what it watches for, also after that changes; a name someone
// chose stays.
func TestMonitorNames(t *testing.T) {
	n := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		name  string
		saved Monitor
		in    monitorInput
		want  string
	}{
		{"new", Monitor{Comparison: "above"}, monitorInput{Metric: "cpu_percent", Threshold: n(80)}, "CPU above 80%"},
		{"a fraction", Monitor{Comparison: "above"}, monitorInput{Metric: "http_error_rate", Threshold: n(0.5)}, "Failed requests above 0.5%"},
		{"one", Monitor{}, monitorInput{Metric: "http_requests", Comparison: "below", Threshold: n(1)}, "Fewer than 1 request a minute"},
		{"several", Monitor{Comparison: "above"}, monitorInput{Metric: "restarts", Threshold: n(2)}, "More than 2 restarts"},
		{"given", Monitor{Comparison: "above"}, monitorInput{Name: " Checkout is slow ", Metric: "http_p95_ms", Threshold: n(800)}, "Checkout is slow"},
		{"changed", Monitor{Name: "CPU above 80%", Metric: "cpu_percent", Comparison: "above", Threshold: 80}, monitorInput{Threshold: n(90)}, "CPU above 90%"},
		{"changed, named the older way", Monitor{Name: "memory_mb above 512", Metric: "memory_mb", Comparison: "above", Threshold: 512}, monitorInput{Metric: "memory_percent", Threshold: n(90)}, "Memory above 90%"},
		{"changed, with a name of its own", Monitor{Name: "Checkout is slow", Metric: "http_p95_ms", Comparison: "above", Threshold: 800}, monitorInput{Threshold: n(900)}, "Checkout is slow"},
	} {
		m := c.saved
		if err := c.in.apply(&m); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if m.Name != c.want {
			t.Errorf("%s: named %q, want %q", c.name, m.Name, c.want)
		}
	}
	for metric := range monitorMetrics {
		if monitorName(metric, "above", 3) == metric+" above 3" {
			t.Errorf("%s has no words of its own", metric)
		}
	}
}
