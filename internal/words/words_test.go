package words

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// The formatters write what words.json says they write; the dashboard and the apps test theirs
// against the same cases.
func TestFormat(t *testing.T) {
	var w struct {
		Format struct {
			Ago []struct {
				Seconds int
				Text    string
			}
			Duration []struct {
				MS   int64
				Text string
			}
			Bytes []struct {
				Bytes float64
				Text  string
			}
			Percent []struct {
				Value float64
				Text  string
			}
			Latency []struct {
				MS   float64
				Text string
			}
			Count []struct {
				Value       int
				Text, Short string
			}
		}
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		t.Fatal(err)
	}
	check := func(kind string, in any, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s(%v) = %q, want %q", kind, in, got, want)
		}
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	for _, c := range w.Format.Ago {
		check("Ago", c.Seconds, Ago(now.Add(-time.Duration(c.Seconds)*time.Second), now), c.Text)
	}
	check("Ago", "months", Ago(time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC), now), "4 Mar 2026")
	for _, c := range w.Format.Duration {
		check("Duration", c.MS, Duration(time.Duration(c.MS)*time.Millisecond), c.Text)
	}
	for _, c := range w.Format.Bytes {
		check("Bytes", c.Bytes, Bytes(c.Bytes), c.Text)
	}
	for _, c := range w.Format.Percent {
		check("Percent", c.Value, Percent(c.Value), c.Text)
	}
	for _, c := range w.Format.Latency {
		check("Latency", c.MS, Latency(c.MS), c.Text)
	}
	for _, c := range w.Format.Count {
		check("Count", c.Value, Count(c.Value), c.Text)
		check("Short", c.Value, Short(c.Value), c.Short)
	}
}

func TestWords(t *testing.T) {
	for _, c := range []struct {
		got  Word
		want string
	}{
		{Service("online", "", false, false), "Online"},
		{Service("online", "", true, false), "Online · last deployment failed"},
		{Service("online", "", true, true), "Online · last deployment was held back"},
		{Service("online", "building", true, false), "Building"},
		{Service("down", "", false, false), "Down"},
		{Service("none", "queued", false, false), "Queued"},
		{Service("unknown", "", false, false), "Cannot reach"},
		{Needs("fine", 0), "All fine"},
		{Needs("needs", 1), "1 needs you"},
		{Needs("needs", 3), "3 need you"},
		{Needs("unknown", 0), "Cannot check"},
	} {
		if c.got.Label != c.want || c.got.Tone == "" {
			t.Errorf("%+v, want %q", c.got, c.want)
		}
	}
}

// The dashboard's copy is this one.
func TestDashboardSaysTheSame(t *testing.T) {
	copied, err := os.ReadFile("../../web/src/lib/words.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(copied, raw) {
		t.Error("web/src/lib/words.json differs from internal/words/words.json: run scripts/sync-words.sh")
	}
}

// Text is shortened between its letters, however many bytes they take.
func TestCut(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{{"shop", 4, "shop"}, {"shops", 4, "sho…"}, {"şşşş", 4, "şşşş"}, {"şşşşş", 4, "şşş…"}, {"", 4, ""}} {
		if got := Cut(c.in, c.n); got != c.want {
			t.Errorf("Cut(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}
