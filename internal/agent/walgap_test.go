package agent

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/offsite"
	"github.com/servera-build/servera/internal/protocol"
)

// A part of the archive that is missing after a base backup is found, and the time from which it is
// whole again.
func TestWholeSince(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".shipped"), 0o700); err != nil {
		t.Fatal(err)
	}
	began := time.Date(2026, 12, 22, 5, 0, 0, 0, time.UTC)
	seg := func(n string) string { return "0000000100000000000000" + n }
	put := func(name string, minute int) {
		t.Helper()
		f := filepath.Join(dir, name)
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		at := began.Add(time.Duration(minute) * time.Minute)
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(name string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	sh := func(script string, args ...string) (string, error) { return shell(t, nil, "", script, args...) }
	want := func(what string, req protocol.ShipWALRequest, minute int) {
		t.Helper()
		got := wholeSince(t.Context(), sh, dir, req)
		if minute < 0 && got != nil || minute >= 0 && (got == nil || !got.Equal(began.Add(time.Duration(minute)*time.Minute))) {
			t.Errorf("%s: whole since %v, want minute %d", what, got, minute)
		}
	}
	here := protocol.ShipWALRequest{}
	want("an empty archive", here, -1)
	put(seg("01"), 1) // before the first base backup: not needed, as is the gap after it
	put(".shipped/"+seg("03")+".gz", 3)
	put(".shipped/"+seg("04")+".gz", 4)
	put(".shipped/"+seg("05")+".gz", 5)
	put(seg("06"), 6)
	want("no base backup yet", here, -1)
	put(".shipped/"+seg("03")+".00000028.backup", 3)
	want("whole from its base backup on", here, -1)
	remove(".shipped/" + seg("04") + ".gz")
	want("one is missing", here, 5)
	remove(".shipped/" + seg("05") + ".gz")
	want("two are missing", here, 6)

	away := protocol.ShipWALRequest{Prefix: "wal/e/s", Offsite: &offsite.Target{Type: "sftp", SFTP: &offsite.SFTPConfig{Host: "127.0.0.1", Port: 1, User: "u", Password: "p", InsecureIgnoreHostKey: true}}}
	want("the storage does not say", away, -1)
	walGaps.Store(away.Prefix, walGap{here: seg("04") + " " + seg("05"), everywhere: seg("04"), seen: time.Now()})
	want("one of them is there", away, 6)
	walGaps.Store(away.Prefix, walGap{here: seg("04") + " " + seg("05"), seen: time.Now()})
	want("both are there", away, -1)

	put(".shipped/"+seg("04")+".gz", 4)
	put(seg("05"), 5)
	want("found again", here, -1)

	broken := func(string, ...string) (string, error) { return "", errors.New("the container is gone") }
	if got := wholeSince(t.Context(), broken, dir, here); got != nil {
		t.Errorf("nothing was read, and it says %v", got)
	}
}
