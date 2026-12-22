package server

import (
	"testing"
	"time"
)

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
