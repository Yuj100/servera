package server

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The installer reads the join code with a shell, so the lines it does that with are run here on codes
// made here (scripts/install.sh).
func TestInstallerReadsTheJoinCode(t *testing.T) {
	t.Parallel()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	script, err := os.ReadFile("../../scripts/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(script), "\nif [ -n \"$JOIN_CODE\" ]; then\n")
	body, _, ended := strings.Cut(rest, "\nfi\n")
	if !ok || !ended || !strings.Contains(body, "base64 -d") {
		t.Fatal("the part that reads the join code is not where it was")
	}
	read := func(code string) (string, error) {
		cmd := exec.Command(bash, "-c", `set -euo pipefail
die() { echo "die: $*"; exit 1; }
JOIN_URL="" NO_PUBLIC=0 NODE_TOKEN="" JOIN_CODE=$1
`+body+`
echo "$JOIN_URL|$NO_PUBLIC|$MESH_KEY|$MESH_INDEX|$MESH_OWN|$HOME_INDEX|$HOME_KEY|$HOME_ENDPOINT|$NODE_TOKEN"`, "bash", code)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	for range 40 { // keys of every shape: the alphabet's last two letters differ in a URL
		private, _, err := newMeshKey()
		if err != nil {
			t.Fatal(err)
		}
		_, public, err := newMeshKey()
		if err != nil {
			t.Fatal(err)
		}
		token, _ := newToken("srvnode_")
		for _, c := range []joinCode{
			{PrivateKey: private, Index: 7, Endpoint: "203.0.113.9:51820", HomeIndex: 1, HomeKey: public, Token: token},
			{PrivateKey: private, Index: 112, HomeIndex: 12, HomeKey: public, HomeEndpoint: "198.51.100.4:51820", Token: token},
		} {
			own, home, none := c.Endpoint, c.HomeEndpoint, "0"
			if own == "" {
				own, none = "-", "1"
			}
			if home == "" {
				home = "-"
			}
			want := strings.Join([]string{"http://10.127.0." + itoa(c.HomeIndex) + ":51880", none, private, itoa(c.Index), own, itoa(c.HomeIndex), public, home, token}, "|")
			if got, err := read(c.String()); err != nil || got != want {
				t.Fatalf("read %q (%v)\nwant %q", got, err, want)
			}
		}
	}
	c := joinCode{PrivateKey: strings.Repeat("A", 43) + "=", Index: 2, Endpoint: "203.0.113.9:51820", HomeIndex: 1, HomeKey: strings.Repeat("B", 43) + "=", Token: "srvnode_x"}
	for name, code := range map[string]string{"cut": c.String()[:80], "not one": "hello", "with a command in it": joinCode{PrivateKey: c.PrivateKey, Index: 2, Endpoint: "$(id)", HomeIndex: 1, HomeKey: c.HomeKey, Token: "srvnode_x"}.String()} {
		if got, err := read(code); err == nil || !strings.Contains(got, "not complete") {
			t.Errorf("a code %s: %q", name, got)
		}
	}
}

func TestPublicIPv4(t *testing.T) {
	t.Parallel()
	for _, a := range []string{"203.0.113.9", " 8.8.8.8 "} {
		if _, err := publicIPv4(a); err != nil {
			t.Errorf("%q: %v", a, err)
		}
	}
	for _, a := range []string{"", "example.com", "192.168.1.4", "10.0.0.1", "127.0.0.1", "100.100.1.1", "169.254.1.1", "0.0.0.0", "2001:db8::1", "203.0.113.9:22"} {
		if _, err := publicIPv4(a); err == nil {
			t.Errorf("%q was taken", a)
		}
	}
}
