package agent

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/offsite"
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

// A backup is read only when it is whole, and what is wrong with it is said in words.
func TestBackupIsWhole(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.dump"), []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	const sha = "84d89877f0d4041efb6bf91a16f0248f2fd573e6af05c19f96bedb9f882f7882"
	away := &protocol.OffsiteRef{Target: offsite.Target{Type: "sftp", SFTP: &offsite.SFTPConfig{Host: "127.0.0.1", Port: 1, User: "u", Password: "p", InsecureIgnoreHostKey: true}}, Key: "a.dump.age"}
	for _, c := range []struct {
		location, sha, want string
		elsewhere           *protocol.OffsiteRef
	}{
		{"a.dump", sha, "", nil},
		{"a.dump", sha, "", away},
		{"a.dump", strings.Repeat("0", 64), "the backup's file on this server is damaged, and no copy of it is kept elsewhere", nil},
		{"gone.dump", sha, "the backup's file is not on this server, and no copy of it is kept elsewhere", nil},
		{"gone.dump", sha, "the backup's file is not on this server, and its copy elsewhere could not be read: ", away},
		{"", sha, "the backup's copy elsewhere could not be read: ", away},
	} {
		path, done, err := localOrOffsite(t.Context(), dir, c.location, c.sha, c.elsewhere)
		if err == nil {
			done()
		}
		got := fmt.Sprint(err)
		if c.elsewhere != nil && err != nil {
			got = got[:min(len(got), len(c.want))] // then what the storage said
		}
		if c.want == "" && (err != nil || path != filepath.Join(dir, c.location)) || c.want != "" && got != c.want {
			t.Errorf("%q: %s, %s", c.location, path, got)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}
