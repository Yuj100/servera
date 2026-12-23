package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/servera-build/servera/internal/db"
	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/secretbox"
	"github.com/servera-build/servera/internal/server"
)

// TestMain lets the tests run this program itself, as the container does.
func TestMain(m *testing.M) {
	if os.Getenv("SERVERA_TEST_AS_COMMAND") == "1" {
		storageWaitBefore, storageWaitAfter = 100*time.Millisecond, 100*time.Millisecond
		main()
		return
	}
	os.Exit(m.Run())
}

func TestReadSecrets(t *testing.T) {
	got, err := readSecrets(strings.NewReader("A=x=y=\nnoise\nB=\n"), "A")
	if err != nil || got["A"] != "x=y=" {
		t.Errorf("%v, %v", got, err)
	}
	if _, err := readSecrets(strings.NewReader("A=x\nB=\n"), "A", "B"); err == nil || !strings.Contains(err.Error(), "B is missing") {
		t.Errorf("an empty secret was taken: %v", err)
	}
}

// fakeCommand stands in for docker, curl and the commands that change files. docker's part of
// rotate-secrets.sh is played on the test's database, by this test's own program. Every call is
// written down with its arguments, and the script can be killed after any of them.
const fakeCommand = `#!/usr/bin/env bash
exec 9>&- # the script's lock ends with the script
name=$(basename "$0")
printf '%s %s\n' "$name" "$*" >>"$FAKE/calls"
n=$(($(cat "$FAKE/n") + 1)); echo "$n" >"$FAKE/n"
[ "$n" != "${KILL_AFTER:-}" ] || trap 'kill -9 "$(cat "$FAKE/pid")"' EXIT
value() { sed -n "s/^$1=//p" "$2"; }
servera() { SERVERA_TEST_AS_COMMAND=1 SERVERA_DATA_DIR="$FAKE/data" "$SERVERA" "$@"; }
if [ "$name" = curl ]; then exit "${UNHEALTHY:-0}"; fi
if [ "$name" != docker ]; then PATH=$REAL_PATH "$name" "$@"; exit; fi
case "$*" in
  "inspect -f {{.Image}} servera-server") echo sha256:image ;;
  "inspect -f {{range"*) echo data ;;
  "inspect -f {{.State.Running}} "*) [ "${BUSY:-}" = "${*: -1}" ] && echo true || exit 1 ;;
  "run "*"--entrypoint grep"*) exit "${OLD_VERSION:-0}" ;;
  "run "*) SERVERA_DATABASE_URL=$FAKE_URL servera rotate-secrets "${@: -1}" ;;
  "rm -f servera-rotate-secrets") ;;
  "exec servera-db pg_dump"*) echo "${DUMP-a dump}" ;;
  "exec -i servera-db pg_restore --list") grep -q dump ;;
  "compose "*" config --services") printf '%s\n' servera-db servera-server servera-agent servera-storage ;;
  "compose "*" stop servera-server") rm -f "$FAKE/up" ;;
  "compose "*" up -d"*)
    while [ "$1" != --env-file ]; do shift; done
    [ "${*: -1}" = servera-db ] || cp "$2" "$FAKE/up" ;;
  "logs servera-agent") [ ! -f "$FAKE/up" ] || [ -n "${AGENT_AWAY:-}" ] || echo '{"msg":"connected to control plane"}' ;;
  "exec servera-server servera-server rotate-secrets verify")
    SERVERA_DATABASE_URL=${FAKE_URL/@/:$(value SERVERA_DB_PASSWORD "$FAKE/up")@} SERVERA_SECRET_KEY=$(value SERVERA_SECRET_KEY "$FAKE/up") \
      SERVERA_STORAGE_ADMIN_TOKEN=$(value SERVERA_STORAGE_ADMIN_TOKEN "$FAKE/up") SERVERA_FREE_NAME=$(value SERVERA_FREE_NAME "$FAKE/up") \
      SERVERA_FREE_NAME_KEY=$(value SERVERA_FREE_NAME_KEY "$FAKE/up") servera rotate-secrets verify ;;
  *) echo "the test does not know: docker $*" >&2; exit 1 ;;
esac
`

type installation struct {
	t         *testing.T
	pool      *pgxpool.Pool
	url       string // without a password
	fake, dir string
	secrets   map[string]bool // every one there ever was
	env       []string
}

func newInstallation(t *testing.T) *installation {
	t.Helper()
	base := os.Getenv("SERVERA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set SERVERA_TEST_DATABASE_URL or run scripts/test-db.sh")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, base)
	must(err)
	// A role of its own: its password changes, and the tests' role is everybody's.
	name := "rotate_" + strings.ReplaceAll(ids.New().String(), "-", "")
	_, err = admin.Exec(ctx, `CREATE ROLE `+name+` SUPERUSER LOGIN PASSWORD 'first-password'`)
	must(err)
	_, err = admin.Exec(ctx, `CREATE DATABASE `+name)
	must(err)
	c := admin.Config()
	u := url.URL{Scheme: "postgres", User: url.User(name), Host: fmt.Sprintf("%s:%d", c.Host, c.Port), Path: "/" + name, RawQuery: "sslmode=disable"}
	cfg, err := pgxpool.ParseConfig(base)
	must(err)
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	t.Cleanup(func() {
		pool.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, sql := range []string{`DROP DATABASE ` + name + ` WITH (FORCE)`, `DROP ROLE ` + name} {
			if _, err := admin.Exec(ctx, sql); err != nil {
				t.Error(err)
			}
		}
		admin.Close(ctx)
	})
	must(db.Migrate(ctx, pool))

	i := &installation{t: t, pool: pool, url: u.String(), fake: t.TempDir(), dir: t.TempDir(), secrets: map[string]bool{}}
	key := secretbox.GenerateKey()
	box, err := secretbox.FromBase64(key)
	must(err)
	st := server.NewStore(pool, box)
	_, ws, err := st.CreateOwner(ctx, "owner@example.com", "Owner", "unused")
	must(err)
	p, e, err := st.CreateProject(ctx, ws.ID, "Shop", "")
	must(err)
	must(st.UpsertVariables(ctx, p.ID, e.ID, nil, map[string]string{"A": "one", "B": "two"}, nil))

	self, err := os.Executable()
	must(err)
	script, err := filepath.Abs("../../scripts/rotate-secrets.sh")
	must(err)
	must(os.Mkdir(filepath.Join(i.fake, "bin"), 0o755))
	must(os.Mkdir(filepath.Join(i.fake, "data"), 0o755))
	for _, c := range []string{"docker", "curl", "openssl", "mv", "rm", "awk", "sync", "mkdir", "chown"} {
		must(os.WriteFile(filepath.Join(i.fake, "bin", c), []byte(fakeCommand), 0o755))
	}
	must(os.WriteFile(filepath.Join(i.dir, "compose.yaml"), nil, 0o644))
	must(os.WriteFile(i.path(".env"), []byte("# Settings\nSERVERA_DB_PASSWORD='first-password'\nSERVERA_SECRET_KEY="+key+"\nSERVERA_NODE_TOKEN=first-node-token\n"+
		"SERVERA_SETUP_TOKEN=first-setup-token\nSERVERA_STORAGE_RPC_SECRET=first-rpc-secret\nSERVERA_STORAGE_ADMIN_TOKEN=\nSERVERA_PANEL_DOMAIN=app.example.com\nOTHER=a=b\"c\\d"), 0o600))
	i.env = append(os.Environ(), "PATH="+filepath.Join(i.fake, "bin")+":"+os.Getenv("PATH"), "REAL_PATH="+os.Getenv("PATH"), "FAKE="+i.fake, "FAKE_URL="+i.url,
		"SERVERA="+self, "SERVERA_UPGRADE_STATE_DIR="+i.fake, "SCRIPT="+script, "BASH_BIN="+bash,
		"SERVERA_SECRET_KEY=of-the-caller") // compose would take it before the one in .env
	return i
}

func (i *installation) path(name string) string { return filepath.Join(i.dir, name) }

// envFile reads .env, and remembers its secrets.
func (i *installation) envFile() map[string]string {
	i.t.Helper()
	b, err := os.ReadFile(i.path(".env"))
	if err != nil {
		i.t.Fatal(err)
	}
	out := map[string]string{}
	for l := range strings.Lines(string(b)) {
		k, v, _ := strings.Cut(strings.TrimSuffix(l, "\n"), "=")
		out[k] = strings.Trim(v, "'")
		if strings.HasPrefix(k, "SERVERA_") && k != "SERVERA_PANEL_DOMAIN" && k != "SERVERA_FREE_NAME" && out[k] != "" {
			i.secrets[out[k]] = true
		}
	}
	return out
}

func (i *installation) run(env []string, args ...string) (string, error) {
	i.t.Helper()
	i.envFile()
	if err := os.WriteFile(filepath.Join(i.fake, "n"), []byte("0"), 0o644); err != nil {
		i.t.Fatal(err)
	}
	cmd := exec.CommandContext(i.t.Context(), "bash", append([]string{"-c", `echo $$ >"$FAKE/pid"; exec "$BASH_BIN" "$SCRIPT" "$@"`, "rotate",
		"--dir", i.dir, "--state-dir", i.path("state"), "--timeout", "10"}, args...)...)
	cmd.Env = append(append([]string{}, i.env...), env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	i.envFile()
	calls, _ := os.ReadFile(filepath.Join(i.fake, "calls"))
	for s := range i.secrets {
		if strings.Contains(out.String(), s) || bytes.Contains(calls, []byte(s)) {
			i.t.Fatalf("a secret was shown:\n%s", out.String())
		}
	}
	return out.String(), err
}

// goesTogether makes sure that a control plane started now, with .env as it is, finds everything open
// or is not let into the database. It says which.
func (i *installation) goesTogether() bool {
	i.t.Helper()
	env := i.envFile()
	ctx, cancel := context.WithTimeout(i.t.Context(), 5*time.Second)
	defer cancel()
	conn, err := server.ConnectForRotation(ctx, i.url, env["SERVERA_DB_PASSWORD"])
	if err != nil {
		return false
	}
	defer conn.Close(context.Background())
	box, err := secretbox.FromBase64(env["SERVERA_SECRET_KEY"])
	if err != nil {
		i.t.Fatal(err)
	}
	if n, err := server.VerifySecrets(ctx, conn, box); err != nil || n != 2 {
		i.t.Fatalf("%d values, %v", n, err)
	}
	return true
}

// mayUpgrade asks the part of upgrade.sh that waits for this.
func (i *installation) mayUpgrade() bool {
	i.t.Helper()
	b, err := os.ReadFile("../../scripts/upgrade.sh")
	if err != nil {
		i.t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), "# Between the old secrets and the new ones")
	rule, _, end := strings.Cut(rest, "\n\n")
	_, rule, line := strings.Cut(rule, "\n")
	if !ok || !end || !line || !strings.Contains(rule, "/var/lib/servera/rotate-secrets/") {
		i.t.Fatal("upgrade.sh does not look for an unfinished run any more")
	}
	rule = strings.ReplaceAll(rule, "/var/lib/servera/rotate-secrets", i.path("state"))
	out, err := exec.CommandContext(i.t.Context(), "bash", "-euc", "AGENT_ONLY=0 DIR=/x\ndie() { echo refused; exit 1; }\n"+rule+"\necho goes on").CombinedOutput()
	if s := strings.TrimSpace(string(out)); (err == nil) != (s == "goes on") || err != nil && s != "refused" {
		i.t.Fatalf("%v: %s", err, out)
	}
	return err == nil
}

func (i *installation) replaced(before map[string]string, out string) {
	i.t.Helper()
	after := i.envFile()
	if !i.goesTogether() {
		i.t.Fatalf("the new .env does not open the database:\n%s", out)
	}
	for k, v := range before {
		secret := strings.HasPrefix(k, "SERVERA_") && k != "SERVERA_PANEL_DOMAIN" && v != ""
		if secret == (after[k] == v) {
			i.t.Errorf("%s: replaced is %v", k, !secret)
		}
	}
	if fi, err := os.Stat(i.path(".env")); err != nil || fi.Mode().Perm() != 0o600 {
		i.t.Errorf(".env: %v, %v", fi.Mode(), err)
	}
	if _, err := os.Stat(i.path("state/unfinished")); !errors.Is(err, fs.ErrNotExist) {
		i.t.Error("it is not finished")
	}
	kept, _ := filepath.Glob(i.path("state/*/old.env"))
	if len(kept) == 0 {
		i.t.Fatal("the old .env was not kept")
	}
	if fi, _ := os.Stat(kept[len(kept)-1]); fi.Mode().Perm() != 0o600 {
		i.t.Errorf("the old .env has mode %v", fi.Mode())
	}
	if left, _ := filepath.Glob(i.path("state/*/new.env")); len(left) != 0 {
		i.t.Error("a file with the new secrets was left beside the old")
	}
	up, _ := os.ReadFile(filepath.Join(i.fake, "up"))
	now, _ := os.ReadFile(i.path(".env"))
	if !bytes.Equal(up, now) {
		i.t.Error("the containers do not run with the new .env")
	}
}

func TestRotateSecretsScript(t *testing.T) {
	i := newInstallation(t)
	before := i.envFile()
	out, err := i.run(nil, "--check")
	if err != nil || !strings.Contains(out, "all 2 sealed values open") {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(fmt.Sprint(i.envFile()), before["SERVERA_SECRET_KEY"]) {
		t.Fatal("--check changed .env")
	}
	if out, err = i.run(nil); err == nil || !strings.Contains(out, "add --yes") {
		t.Fatalf("nobody was asked: %v\n%s", err, out)
	}
	if out, err = i.run(nil, "--yes"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	i.replaced(before, out)
	for _, want := range []string{"2 values sealed with the new key", "All 2 sealed values open with the new key", "old.env"} {
		if !strings.Contains(out, want) {
			t.Errorf("it does not say %q:\n%s", want, out)
		}
	}
}

func TestRotateSecretsScriptRefuses(t *testing.T) {
	i := newInstallation(t)
	env, err := os.ReadFile(i.path(".env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, says string
		env        []string
		file       string
	}{
		{"an update runs", "an update is running", []string{"BUSY=servera-upgrader"}, ""},
		{"Servera moves", "Servera is moving", []string{"BUSY=servera-mover"}, ""},
		{"an older version", "upgrade first", []string{"OLD_VERSION=1"}, ""},
		{"no dump", "nothing was changed", []string{"DUMP="}, ""},
		{"another key in .env", "2 of 2 sealed values do not open", nil, strings.Replace(string(env), "SERVERA_SECRET_KEY=", "SERVERA_SECRET_KEY="+secretbox.GenerateKey()+"\nX=", 1)},
		{"a server that joined", "Servera itself runs on another server", nil, "SERVERA_SERVER_URL=wss://app.example.com/api/agent/connect\nSERVERA_NODE_TOKEN=x-token\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			now := env
			if c.file != "" {
				now = []byte(c.file)
			}
			if err := os.WriteFile(i.path(".env"), now, 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := i.run(c.env, "--yes")
			if err == nil || !strings.Contains(out, c.says) {
				t.Errorf("%v\n%s", err, out)
			}
			if after, _ := os.ReadFile(i.path(".env")); !bytes.Equal(after, now) {
				t.Error(".env changed")
			}
			if _, err := os.Stat(i.path("state/unfinished")); err == nil {
				t.Error("something was begun")
			}
		})
	}
	if err := os.WriteFile(i.path(".env"), env, 0o600); err != nil {
		t.Fatal(err)
	}
	if !i.goesTogether() {
		t.Error("the database changed")
	}
}

// Killed after any command it runs, it leaves an installation that runs as before or cannot
// reach its database, never one that reads with one key and writes with another. Run again, it ends well.
func TestRotateSecretsScriptCutOffAnywhere(t *testing.T) {
	i := newInstallation(t)
	for n := 1; ; n++ {
		before := i.envFile()
		out, err := i.run([]string{fmt.Sprintf("KILL_AFTER=%d", n)}, "--yes")
		if err == nil {
			i.replaced(before, out)
			if n < 20 {
				t.Errorf("cut off in only %d places", n-1)
			}
			return
		}
		if !i.goesTogether() && i.mayUpgrade() {
			t.Fatalf("cut off after call %d: an update may start, and .env does not open the database", n)
		}
		if out, err = i.run(nil, "--yes"); err != nil {
			t.Fatalf("cut off after call %d, run again: %v\n%s", n, err, out)
		}
		i.replaced(before, out)
		if err := os.RemoveAll(i.path("state")); err != nil {
			t.Fatal(err)
		}
	}
}

// setEnv changes one line of .env, or adds it.
func (i *installation) setEnv(key, value string) {
	i.t.Helper()
	b, err := os.ReadFile(i.path(".env"))
	if err != nil {
		i.t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, key+"=") })
	if at < 0 {
		lines, at = append(lines, ""), len(lines)
	}
	lines[at] = key + "=" + value
	if err := os.WriteFile(i.path(".env"), []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		i.t.Fatal(err)
	}
}

// The storage and the agent have their own troubles: they are named, before and after, and the
// secrets are replaced.
func TestRotateSecretsScriptWithoutStorageOrAgent(t *testing.T) {
	i := newInstallation(t)
	i.setEnv("SERVERA_STORAGE_ADMIN_TOKEN", "first-storage-token")
	down := httptest.NewServer(nil)
	down.Close() // nobody listens there now
	storage := "SERVERA_STORAGE_ADMIN_URL=" + down.URL

	out, err := i.run([]string{storage}, "--check")
	if err != nil || !strings.Contains(out, "the object storage does not work now") || !strings.Contains(out, "can be replaced now") {
		t.Fatalf("%v\n%s", err, out)
	}
	before := i.envFile()
	out, err = i.run([]string{storage, "AGENT_AWAY=1"}, "--yes", "--timeout", "1")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	i.replaced(before, out)
	for _, want := range []string{"the object storage does not work, so buckets are away", "agent did not connect", "This installation has new secrets"} {
		if !strings.Contains(out, want) {
			t.Errorf("it does not say %q:\n%s", want, out)
		}
	}
	if !i.mayUpgrade() {
		t.Error("an update is refused")
	}
}

// A control plane that does not start with the new secrets leaves it unfinished, and an update, which
// may be what repairs it, is possible.
func TestRotateSecretsScriptUnhealthy(t *testing.T) {
	i := newInstallation(t)
	before := i.envFile()
	out, err := i.run([]string{"UNHEALTHY=1"}, "--yes", "--timeout", "1")
	if err == nil || !strings.Contains(out, "did not become healthy") || !strings.Contains(out, " again, and it goes on where it stopped") {
		t.Fatalf("%v\n%s", err, out)
	}
	if !i.goesTogether() || !i.mayUpgrade() {
		t.Error("an update is refused, or .env does not open the database")
	}
	if out, err = i.run(nil, "--yes"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	i.replaced(before, out)
}

// --sign-out counts also when it is given only to the run that goes on, wherever the first was cut off,
// and the end says who was signed out.
func TestRotateSecretsScriptSignOut(t *testing.T) {
	i := newInstallation(t)
	session := func() {
		t.Helper()
		if _, err := i.pool.Exec(t.Context(), `DELETE FROM sessions`); err != nil {
			t.Fatal(err)
		}
		if _, err := i.pool.Exec(t.Context(), `INSERT INTO sessions (id_hash, user_id, expires_at) SELECT 'a session'::bytea, id, now() + interval '1 hour' FROM users`); err != nil {
			t.Fatal(err)
		}
	}
	signedIn := func() bool {
		t.Helper()
		var n int
		if err := i.pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}
	session()
	if out, err := i.run(nil, "--yes"); err != nil || !signedIn() || !strings.Contains(out, "Nobody was signed out") {
		t.Fatalf("without --sign-out: %v\n%s", err, out)
	}
	if out, err := i.run(nil, "--yes", "--sign-out"); err != nil || signedIn() || !strings.Contains(out, "Everyone was signed out") {
		t.Fatalf("with --sign-out: %v\n%s", err, out)
	}
	continued := 0
	for n := 1; ; n += 3 { // every place is in the test above
		session()
		if _, err := i.run([]string{fmt.Sprintf("KILL_AFTER=%d", n)}, "--yes"); err == nil {
			break
		}
		if _, err := os.Stat(i.path("state/unfinished")); err != nil {
			continue // it had not begun, or it had ended
		}
		continued++
		if out, err := i.run(nil, "--yes", "--sign-out"); err != nil || signedIn() || !strings.Contains(out, "Everyone was signed out") {
			t.Fatalf("cut off after call %d, gone on with --sign-out: %v\n%s", n, err, out)
		}
	}
	if continued < 5 {
		t.Errorf("only %d runs went on", continued)
	}
}

func TestRotateSecretsScriptSaysWhatIsLeft(t *testing.T) {
	i := newInstallation(t)
	i.setEnv("SERVERA_FREE_NAME", "k7f3q.servera.run")
	i.setEnv("SERVERA_FREE_NAME_KEY", "free-name-key")
	i.setEnv("SERVERA_CLOUDFLARE_TOKEN", "cloudflare-token")
	out, err := i.run(nil, "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"the key of k7f3q.servera.run", "SERVERA_CLOUDFLARE_TOKEN in "} {
		if !strings.Contains(out, want) {
			t.Errorf("it does not name %q:\n%s", want, out)
		}
	}
}
