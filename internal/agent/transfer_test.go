package agent

import (
	"context"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestVolumeTransfer(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	big := make([]byte, 3<<20+17)
	_, _ = rand.Read(big)
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "pgdata", "base"), 0o700))
	must(os.WriteFile(filepath.Join(src, "pgdata", "base", "16384"), big, 0o600))
	must(os.WriteFile(filepath.Join(src, "PG_VERSION"), []byte("18\n"), 0o644))
	must(os.Symlink("pgdata/base", filepath.Join(src, "link")))
	// The volume's own folder is its program's too: whose it is and what they may do in it.
	must(os.Chmod(src, 0o771|os.ModeSticky))
	group := os.Getgid()
	if groups, _ := os.Getgroups(); len(groups) > 1 && os.Getuid() != 0 {
		group = groups[len(groups)-1] // one that a new folder does not get by itself
	}
	must(os.Chown(src, -1, group))

	addr := freeAddr(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	recvErr := make(chan error, 1)
	go func() { recvErr <- VolumeReceiveMain(ctx, addr, "secret-token", dst, false) }()

	// A stranger with the wrong token is rejected and does not end the receiver.
	time.Sleep(200 * time.Millisecond)
	if c, err := net.Dial("tcp", addr); err == nil {
		_, _ = c.Write([]byte(transferMagic + "wrong\n"))
		c.Close()
	}
	if err := VolumeSendMain(ctx, addr, "secret-token", src); err != nil {
		t.Fatal(err)
	}
	if err := <-recvErr; err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "pgdata", "base", "16384"))
	if err != nil || len(got) != len(big) || string(got) != string(big) {
		t.Fatalf("large file differs: %v", err)
	}
	if target, err := os.Readlink(filepath.Join(dst, "link")); err != nil || target != "pgdata/base" {
		t.Fatalf("symlink: %q %v", target, err)
	}
	if st, _ := os.Stat(filepath.Join(dst, "pgdata", "base", "16384")); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode not preserved: %v", st.Mode())
	}
	if st, _ := os.Stat(dst); st.Mode()&(os.ModePerm|os.ModeSticky) != 0o771|os.ModeSticky || int(st.Sys().(*syscall.Stat_t).Gid) != group {
		t.Fatalf("the volume's own folder: %v of group %d, want group %d", st.Mode(), st.Sys().(*syscall.Stat_t).Gid, group)
	}
}

func TestVolumeReceiveRefusesNonEmpty(t *testing.T) {
	dst := t.TempDir()
	_ = os.WriteFile(filepath.Join(dst, "existing"), []byte("x"), 0o600)
	if err := VolumeReceiveMain(context.Background(), freeAddr(t), "t", dst, false); err == nil {
		t.Fatal("expected refusal for a non-empty target")
	}
}
