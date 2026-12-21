package cli

import (
	"math"
	"testing"
)

func TestHeaderRow(t *testing.T) {
	if !headerRow([]string{dim("NAME"), "SERVICES", "ID"}) {
		t.Error("capitals (dimmed or not) are a header")
	}
	if headerRow([]string{"api", "2", "01a2"}) || headerRow(nil) || headerRow([]string{"NAME", ""}) {
		t.Error("data rows are not a header")
	}
}

func TestRatio(t *testing.T) {
	for _, c := range []struct {
		sent, total string
		want        float64
	}{{"512.0 MB", "1.0 GB", 0.5}, {"0 KB", "10 KB", 0}, {"5 KB", "0 KB", 0}} {
		if got := ratio(c.sent, c.total); math.Abs(got-c.want) > 0.001 {
			t.Errorf("ratio(%q, %q) = %v, want %v", c.sent, c.total, got, c.want)
		}
	}
}

// Off a terminal (tests, pipes) every screen is the plain text scripts read.
func TestNotForPeopleOffATerminal(t *testing.T) {
	if forPeople() || moving() {
		t.Fatal("a test's stdout is no terminal")
	}
	if got := statusColor("active"); got != "active" {
		t.Errorf("statusColor = %q", got)
	}
}
