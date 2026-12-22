package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

func TestReadBackupInPieces(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "backups")
	if err := os.MkdirAll(filepath.Join(dir, "env"), 0o700); err != nil {
		t.Fatal(err)
	}
	want := []byte("0123456789")
	for p, data := range map[string][]byte{filepath.Join(dir, "env", "a.dump"): want, filepath.Join(root, "secret"): []byte("no")} {
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var got []byte
	for off := int64(0); ; {
		r, err := readBackup(dir, protocol.ReadBackupRequest{Location: "env/a.dump", Offset: off, Length: 4})
		if err != nil {
			t.Fatal(err)
		}
		if r.Size != 10 {
			t.Fatalf("size = %d", r.Size)
		}
		if len(r.Data) == 0 {
			break
		}
		got, off = append(got, r.Data...), off+int64(len(r.Data))
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("read %q", got)
	}
	for _, loc := range []string{"../secret", "env/../../secret", "env", "", "env/gone.dump"} {
		if r, err := readBackup(dir, protocol.ReadBackupRequest{Location: loc, Length: 10}); err == nil {
			t.Errorf("%q was read: %q", loc, r.Data)
		}
	}
}
