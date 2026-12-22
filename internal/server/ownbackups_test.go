package server

import (
	"strconv"
	"strings"
	"testing"
)

func TestKeepOwnBackups(t *testing.T) {
	// Newest first: g is a good backup, c one whose copy elsewhere failed, x one that failed itself.
	records := func(s string) (list []controlPlaneBackup) {
		for i, r := range s {
			b := controlPlaneBackup{Location: string(r) + strconv.Itoa(i), Offsite: "none"}
			switch r {
			case 'c':
				b.Offsite, b.Error = "failed", "no route to host"
			case 'x':
				b.Error = "no node online"
			}
			list = append(list, b)
		}
		return list
	}
	said := func(list []controlPlaneBackup) string {
		var s strings.Builder
		for _, b := range list {
			s.WriteString(b.Location[:1])
		}
		return s.String()
	}
	for _, c := range []struct{ name, list, keep, old string }{
		{"nothing yet", "g", "g", ""},
		{"the fifteenth goes", strings.Repeat("g", 15), strings.Repeat("g", 14), "g"},
		{"a failed copy is a good backup", strings.Repeat("c", 15), strings.Repeat("c", 14), "c"},
		{"weeks of failures delete no good one", strings.Repeat("x", 20) + strings.Repeat("g", 14), strings.Repeat("x", 14) + strings.Repeat("g", 14), "xxxxxx"},
		{"failures in between", "xg" + strings.Repeat("g", 13) + "xg", "xg" + strings.Repeat("g", 13), "xg"},
	} {
		keep, old := keepOwnBackups(records(c.list))
		if said(keep) != c.keep || said(old) != c.old {
			t.Errorf("%s: kept %q and dropped %q, want %q and %q", c.name, said(keep), said(old), c.keep, c.old)
		}
	}
}
