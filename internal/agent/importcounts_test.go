package agent

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/protocol"
)

func TestParseImportCounts(t *testing.T) {
	out := "noise\ncount\tpublic.users\t3\t3\r\ncount\tshop.orders\t250\t-1\ncount\tbad\tx\t2\nkeys: 4\n"
	got := parseImportCounts(out)
	want := []protocol.ImportCount{{Name: "public.users", Source: 3, Target: 3}, {Name: "shop.orders", Source: 250, Target: -1}, {Name: "bad", Source: -1, Target: 2}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestImportError(t *testing.T) {
	got := importError("NOTICE:  drop cascades to 2 other objects\nDETAIL:  drop cascades to table customers\ndrop cascades to table orders\npg_dump: error: connection to server failed: FATAL:  password authentication failed for user \"postgres\"\n")
	want := `pg_dump: error: connection to server failed: FATAL:  password authentication failed for user "postgres"`
	if got != want {
		t.Errorf("got %q", got)
	}
}

// MongoDB's tools log what they do; only the reason is worth keeping.
func TestToolError(t *testing.T) {
	const dump = "2026-12-22T09:30:53.742+0000\twriting `shop.orders` to `archive on stdout`\n2026-12-22T09:30:56.770+0000\tFailed: can't create session: lookup db.test: no such host\n"
	for in, want := range map[string]string{
		dump + "2026-12-22T09:30:56.980+0000\tFailed: stream or file does not appear to be a mongodump archive\n": "can't create session: lookup db.test: no such host",
		"2026-12-22T09:30:57.036+0000\terror connecting to host: auth error\n":                                    "error connecting to host: auth error",
		"pg_dump: error: a\nb\n": "pg_dump: error: a\nb",
	} {
		if got := toolError(in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A dump the disk had no room for must not be taken for a backup.
func TestRedisDump(t *testing.T) {
	bin := t.TempDir()
	cli := "#!/bin/sh\nprintf REDIS >\"$2\"\n[ -z \"$FULL\" ] || { echo syncing; echo 'Error writing data to file: No space left on device'; exit 1; }\n"
	if err := os.WriteFile(filepath.Join(bin, "valkey-cli"), []byte(cli), 0o700); err != nil { //nolint:gosec // it has to be run
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if got, err := shell(t, nil, "", redisDumpScript); err != nil || got != "REDIS" {
		t.Errorf("got %q (%v)", got, err)
	}
	t.Setenv("FULL", "yes")
	got, err := shell(t, nil, "", redisDumpScript)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || got != "" || strings.TrimSpace(string(exit.Stderr)) != "Error writing data to file: No space left on device" {
		t.Errorf("got %q (%v)", got, err)
	}
}

// Restoring an old MySQL backup: without its GTID set, and into the binary log.
func TestMySQLDumpForRestore(t *testing.T) {
	dump := "SET @@SESSION.SQL_LOG_BIN= 0;\nSET @@GLOBAL.GTID_PURGED=/*!80000 '+'*/ 'a:1-3,\nb:1-9';\nINSERT INTO t VALUES ('SET @@SESSION.SQL_LOG_BIN= 0;');\nSET @@SESSION.SQL_LOG_BIN = @MYSQLDUMP_TEMP_LOG_BIN;\n"
	got, err := shell(t, []byte(dump), "", mysqlStripGTID)
	if want := "INSERT INTO t VALUES ('SET @@SESSION.SQL_LOG_BIN= 0;');\nSET @@SESSION.SQL_LOG_BIN = @MYSQLDUMP_TEMP_LOG_BIN;"; err != nil || got != want {
		t.Errorf("got %q (%v)", got, err)
	}
}

func TestParseImportWarnings(t *testing.T) {
	got := parseImportWarnings("count\tapp.t\t1\t1\nwarn\tAccounts other than root are not copied: app@%.\r\nwarn\t\nwarnings\n")
	if len(got) != 1 || got[0] != "Accounts other than root are not copied: app@%." {
		t.Errorf("got %q", got)
	}
}

func TestRepoDigest(t *testing.T) {
	d := "sha256:bed06242130285d540e3ab29a3a4128b72a05aeef0753d89320d5c1bd9a3998f"
	other := "sha256:0000000000000000000000000000000000000000000000000000000000000001"
	for _, c := range []struct {
		ref     string
		digests []string
		want    string
	}{
		{"valkey/valkey:8-alpine", []string{"valkey/valkey@" + d}, d},
		{"mysql:9.7", []string{"mysql@" + d}, d},
		{"mysql:9.7", []string{"docker.io/library/mysql@" + d}, d},
		{"mysql:9.7", []string{"mariadb@" + other, "mysql@" + d}, d},
		{"ghcr.io/acme/api:latest", []string{"ghcr.io/acme/api@" + d}, d},
		{"mysql:9.7@" + d, nil, d},
		{"servera/abc:def", nil, ""},
		{"mysql:9.7", []string{"mariadb@" + d}, ""},
	} {
		if got := repoDigest(c.ref, c.digests); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.ref, c.digests, got, c.want)
		}
	}
}

func TestStripANSI(t *testing.T) {
	if got := stripANSI("\x1b[1;36m==>\x1b[0m Pulling x\n\x1b[1;31merror:\x1b[0m bad"); got != "==> Pulling x\nerror: bad" {
		t.Errorf("got %q", got)
	}
}
