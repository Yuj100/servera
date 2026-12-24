package agent

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// What an agent left that was killed while it copied a log file does not hold back the log for good.
func TestLeftBinlogCopyIsMadeAgain(t *testing.T) {
	dir, location := t.TempDir(), "binlog/env/db/binlog.000003"
	target := filepath.Join(dir, location)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, left := range []string{target + ".partial", target} {
		if err := os.WriteFile(left, []byte("ha"), 0o600); err != nil {
			t.Fatal(err)
		}
		removeBinlogCopy(dir, location)
		if _, err := writeBackupFile(dir, location, func(w io.Writer) error { _, err := io.WriteString(w, "whole"); return err }); err != nil {
			t.Fatalf("%s was left: %v", filepath.Base(left), err)
		}
		if got, err := os.ReadFile(target); err != nil || string(got) != "whole" {
			t.Errorf("%q %v", got, err)
		}
	}
}
