package server

import (
	"errors"
	"strings"
	"testing"
)

// What a person reads of a loss: which tables, about how many rows, and what else happened then.
func TestWhatALossSays(t *testing.T) {
	gone := func(names ...string) (out []lostTable) {
		for _, n := range names {
			out = append(out, lostTable{Database: "app", Schema: "public", Name: n, Rows: 1000})
		}
		return out
	}
	change := func(tables []lostTable, f func(*lostTable)) []lostTable {
		for i := range tables {
			f(&tables[i])
		}
		return tables
	}
	empty := func(l *lostTable) { l.Emptied = true }
	uncounted := func(l *lostTable) { l.Rows = -1 }
	database := func(l *lostTable) { l.NoDatabase = true }
	deploy := []LossContext{{Text: "A deploy of api was running"}, {Text: "Ada had opened a shell in postgres"}}
	for _, c := range []struct {
		tables        []lostTable
		during        []LossContext
		title, detail string
	}{
		{gone("users"), nil, "The table users disappeared from postgres", "About 1,000 rows."},
		{gone("users"), deploy, "The table users disappeared from postgres", "About 1,000 rows. A deploy of api was running."},
		{change(gone("users"), uncounted), nil, "The table users disappeared from postgres", ""},
		{change(gone("users"), uncounted), deploy, "The table users disappeared from postgres", "A deploy of api was running."},
		{change(gone("users"), empty), nil, "The table users in postgres lost its rows", "About 1,000 rows."},
		{change(gone("users"), func(l *lostTable) { l.Rows = 97798 }), nil, "The table users disappeared from postgres", "About 97,800 rows."},
		{gone("users", "orders"), nil, "2 tables disappeared from postgres", "users and orders, about 2,000 rows."},
		{gone("a", "b", "c", "d"), nil, "4 tables disappeared from postgres", "a, b, c and d, about 4,000 rows."},
		{gone("a", "b", "c", "d", "e"), nil, "5 tables disappeared from postgres", "a, b, c and 2 more, about 5,000 rows."},
		{gone(strings.Split(strings.Repeat("t ", 1499)+"t", " ")...), nil, "1,500 tables disappeared from postgres", "t, t, t and 1,497 more, about 1,500,000 rows."},
		{change(gone("a", "b"), empty), nil, "2 tables in postgres lost their rows", "a and b, about 2,000 rows."},
		{append(change(gone("a", "b"), empty), gone("c")...), nil, "3 tables in postgres lost their rows", "a, b and c, about 3,000 rows."},
		{change(gone("a", "b"), database), nil, "The database app disappeared from postgres", "a and b, about 2,000 rows."},
		{append(change(gone("a"), database), gone("b")...), nil, "2 tables disappeared from postgres", "a and b, about 2,000 rows."},
	} {
		if title, detail := lossTitle(c.tables, "postgres"), lossDetail(c.tables, c.during); title != c.title || detail != c.detail {
			t.Errorf("%q, %q\nwant %q, %q", title, detail, c.title, c.detail)
		}
	}
	for in, want := range map[string]string{"the disk is full": "the disk is full.", "It is gone.\n": "It is gone.", "": "something went wrong."} {
		if got := reason(errors.New(in)); got != want {
			t.Errorf("reason %q: %q, want %q", in, got, want)
		}
	}
}

// Two have to agree, and about no more than there was.
func TestExcused(t *testing.T) {
	meant := func(tables ...string) DataLoss { return DataLoss{lost: censusLost(tables...)} }
	once, twice := []DataLoss{meant("report 500")}, []DataLoss{meant("report 500"), meant("report 480", "drafts 4")}
	for _, c := range []struct {
		what   string
		tables []lostTable
		before []DataLoss
		want   bool
	}{
		{"nobody said so", censusLost("report 500"), nil, false},
		{"said once", censusLost("report 500"), once, false},
		{"said twice", censusLost("report 510"), twice, true},
		{"with another beside it", censusLost("report 510", "users 9"), twice, false},
		{"with twice as many rows", censusLost("report 1000"), twice, false},
		{"with rows that nobody counted", censusLost("report -1"), twice, false},
	} {
		if got := excused(c.tables, c.before); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
	}
}
