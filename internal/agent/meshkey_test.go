package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The mesh key reaches wg on stdin, never as a file or an argument: Ubuntu's AppArmor profile for
// wg refuses a key in /tmp, also inside a container since Docker 29.10.2, and the mesh stayed down.
func TestMeshKeyGoesInOnStdin(t *testing.T) {
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	wg := "#!/bin/sh\necho \"wg $*\" >>" + log + "\ncase \"$*\" in *private-key*) echo \"stdin $(cat)\" >>" + log + ";; esac\n"
	// Deleting a rule fails, as it does once no copy of it is left.
	ipt := "#!/bin/sh\ncase \"$*\" in *\" -D \"*) exit 1;; esac\n"
	for name, script := range map[string]string{"wg": wg, "ip": "#!/bin/sh\necho \"ip $*\" >>" + log + "\n",
		"iptables": ipt, "iptables-nft": ipt, "iptables-legacy": ipt,
		"iptables-restore": ipt, "iptables-nft-restore": ipt, "iptables-legacy-restore": ipt} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if err := MeshApply(strings.NewReader(`{"privateKey":"c2VjcmV0LWtleQ==","mesh":{"index":1,"address":"10.127.0.1/16","listenPort":51820}}`)); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(log)
	got := string(raw)
	if !strings.Contains(got, "wg set "+MeshInterface+" private-key /dev/stdin listen-port 51820\nstdin c2VjcmV0LWtleQ==\n") {
		t.Errorf("the key did not go in on stdin:\n%s", got)
	}
	if strings.Count(got, "c2VjcmV0LWtleQ==") != 1 {
		t.Errorf("the key shows up in a command line:\n%s", got)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("files left behind: %v", left)
	}
}
