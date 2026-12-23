package model

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every container of the stack is reserved, so a new one is not forgotten.
func TestServerasContainersAreReserved(t *testing.T) {
	name := regexp.MustCompile(`(?m)^\s*container_name:\s*(\S+)`)
	for _, file := range []string{"production/compose.yaml", "production/node-compose.yaml", "dev/compose.yaml"} {
		raw, err := os.ReadFile("../../deploy/" + file)
		if err != nil {
			t.Fatal(err)
		}
		found := name.FindAllStringSubmatch(string(raw), -1)
		if len(found) == 0 {
			t.Errorf("%s names no container", file)
		}
		for _, m := range found {
			if !OwnContainer(m[1]) {
				t.Errorf("%s: %s is not reserved", file, m[1])
			}
		}
	}
}

func TestReservedNames(t *testing.T) {
	const id = "0190a1b2c3d47e8f90a1b2c3d4e5f607"
	for name, want := range map[string]bool{
		"servera-server": true, "servera-agent": true, "servera-former-door": true, "localhost": true,
		"srv-web-" + id + "-1": true, "srv-addr-web-" + id: true, "srv-proxy-web-" + id: true,
		"servera": false, "servera-docs": false, "server": false, "srv-api": false, "srv-tcp-echo-9000": false, "web-" + id: false,
	} {
		if ReservedName(name) != want {
			t.Errorf("ReservedName(%q) = %v", name, !want)
		}
		if got := Slugify(name); ReservedName(got) || !strings.HasPrefix(got, name) || (got == name) == want {
			t.Errorf("Slugify(%q) = %q", name, got)
		}
		// With the number of the second of its name too.
		if got := Slugify(name) + "-2"; ReservedName(got) {
			t.Errorf("%s is reserved", got)
		}
	}
	if got := Slugify("Servera Server"); got != "servera-server-app" {
		t.Errorf("got %q", got)
	}
}

// A name of Servera's own is refused when it is new, and kept when it was there: the rest of the
// settings of such a service can still be changed.
func TestGivesReservedName(t *testing.T) {
	with := func(names ...string) (c ServiceConfig) {
		c.Networking.Aliases = names
		return c
	}
	if with("web").GivesReservedName(with("web", "servera-server")) == nil {
		t.Error("a service was given the control plane's name")
	}
	for _, c := range [][2]ServiceConfig{{with(), with("web", "servera-docs")}, {with("servera-server"), with("servera-server", "web")}, {with("servera-server"), with()}} {
		if err := c[0].GivesReservedName(c[1]); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
}
