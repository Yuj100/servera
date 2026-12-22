package server

import (
	"testing"
	"time"
)

func TestPlainReason(t *testing.T) {
	for in, want := range map[string]string{
		"":                                    "",
		"dump exited with code 137: ":         "It ran out of memory.",
		"container was killed: out of memory": "It ran out of memory.",
		"fetch backup: open /var/lib/servera/backups/a.dump: no such file or directory": "The backup's file is not there.",
		"node is offline": "Its server does not answer.",
		"no node online":  "Its server does not answer.",
		"Error response from daemon: OCI runtime failed": "",
		"dump exited with code 1: pg_dump: error":        "",
		"container exited with code 1":                   "It stopped by itself.",
		"the build failed. See its logs.":                "The build failed.",
		"there is no successful backup to restore":       "There is no successful backup to restore.",
	} {
		if got := plainReason(in); got != want {
			t.Errorf("plainReason(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSortNeeds(t *testing.T) {
	now := time.Now()
	rows := []Need{
		{ID: "idea", Rank: needIdea},
		{ID: "old", Rank: needBroken, Since: now.Add(-time.Hour)},
		{ID: "waits", Rank: needWaiting, Since: now},
		{ID: "new", Rank: needBroken, Since: now},
	}
	sortNeeds(rows)
	got := ""
	for _, r := range rows {
		got += r.ID + " "
	}
	if got != "new old waits idea " {
		t.Errorf("order: %s", got)
	}
}
