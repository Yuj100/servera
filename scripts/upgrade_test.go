package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// standInDocker answers upgrade.sh as Docker would on an installation of the previous release, and
// notes what it changes. The edge has the names of that release until the agent has been replaced and
// it was asked twice more.
const standInDocker = `#!/usr/bin/env bash
note() { echo "$*" >>"$STATE/did"; }
case "$1 $2" in
  "compose --project-directory")
    shift 7
    case $1 in
      config) [ "$2" = --hash ] || printf 'services:\n  servera-db:\n    image: postgres:18\n' ;;
      up) note "$* agent=$(sed -n 's/^SERVERA_AGENT_IMAGE=//p' "$STATE/.env")"
        case $* in *servera-agent*) echo 2 >"$STATE/polls" ;; *servera-db*) ;; *) echo again >>"$STATE/run" ;; esac ;;
      stop) note "$*"; echo stopped >>"$STATE/run" ;;
    esac ;;
  "image inspect")
    case $* in *image.version*) case $* in *:v2) echo v2 ;; *) echo v1 ;; esac ;; *.Id*) echo "id-${!#}" ;; esac ;;
  "inspect -f")
    case $3 in
      *Aliases*) printf '%s\n' "/servera-edge servera-env-1/servera-storage" "/srv-web-1 servera-env-1/web" "$SERVICE" ;;
      *StartedAt*) cat "$STATE/run" 2>/dev/null ;;
      *State.Running*) echo true ;;
      *Destination*) echo servera_servera-db ;;
      *) echo running ;;
    esac ;;
  "ps -aq") echo one two ;;
  "run --rm") case $* in *PG_MAJOR*echo*|*'echo "$PG_MAJOR"'*) echo 18 ;; *) cat >/dev/null </dev/null ;; esac ;;
  "logs --since") echo '"connected to control plane"' ;;
  "exec servera-edge")
    n=$(cat "$STATE/polls" 2>/dev/null || echo 99)
    [ "$n" = 0 ] && { note "edge has its new configuration"; exit 1; }
    [ "$n" = 99 ] || echo $((n - 1)) >"$STATE/polls" ;;
  "exec servera-db")
    case $* in *PG_MAJOR*) echo "$PG" ;; *pg_dump*) echo dump ;; *table_schema*) echo "public.nodes 1" ;; esac ;;
  "exec -i") cat >/dev/null ;;
esac
exit 0
`

// upgrade runs upgrade.sh on a stand-in for an installation of v1 whose database is PostgreSQL pg.
// Servera says it runs healthy. It returns what was changed, in order, what was said, and the .env.
func upgrade(t *testing.T, pg, healthy, service string) (did []string, said, env string, err error) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("docker", standInDocker, 0o755)
	write("curl", "#!/bin/sh\necho '{\"version\":\""+healthy+"\"}'\n", 0o755)
	write("compose.yaml", "", 0o644)
	write(".env", "SERVERA_SERVER_IMAGE=x-server:v1\nSERVERA_AGENT_IMAGE=x-agent:v1\n", 0o600)
	cmd := exec.Command("bash", "upgrade.sh", "--dir", dir, "--backup-dir", filepath.Join(dir, "backups"), "--no-pull", "--keep-stack",
		"--timeout", "1", "--server-image", "x-server:v2", "--agent-image", "x-agent:v2")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "STATE="+dir, "PG="+pg, "SERVICE="+service, "SERVERA_UPGRADE_LOCKED=1")
	out, err := cmd.CombinedOutput()
	b, _ := os.ReadFile(filepath.Join(dir, "did"))
	e, _ := os.ReadFile(filepath.Join(dir, ".env"))
	return strings.Split(strings.TrimSpace(string(b)), "\n"), string(out), string(e), err
}

// The agent and the edge of this server go over to the new version before the control plane stops: the
// previous release's took any container of its name for it (ADR 0117).
func TestUpgradeReplacesTheAgentFirst(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	agentFirst := []string{"up -d --no-deps servera-agent agent=x-agent:v2", "edge has its new configuration"}

	did, said, env, err := upgrade(t, "18", "v2", "/srv-app-1 servera-env-1/app")
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if want := append(slices.Clone(agentFirst), "up -d --remove-orphans agent=x-agent:v2"); !slices.Equal(did, want) {
		t.Errorf("did %q, want %q\n%s", did, want, said)
	}
	if !strings.Contains(env, "x-server:v2") || strings.Contains(said, "has a name of Servera's own") {
		t.Errorf("%s\n%s", env, said)
	}

	did, said, _, err = upgrade(t, "17", "v2", "")
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if want := append(slices.Clone(agentFirst), "stop servera-server"); len(did) < 3 || !slices.Equal(did[:3], want) {
		t.Errorf("with a newer database: did %q, want %q first", did, want)
	}

	did, said, env, err = upgrade(t, "18", "v1", "")
	if err == nil || !strings.Contains(said, "rolled back to x-server:v1") {
		t.Errorf("a version that does not become healthy: %v\n%s", err, said)
	}
	if did[len(did)-1] != "up -d --remove-orphans agent=x-agent:v1" || !strings.Contains(env, "SERVERA_AGENT_IMAGE=x-agent:v1") {
		t.Errorf("went back with %q\n%s", did, env)
	}
}

func TestUpgradeNamesAServiceCalledLikeServera(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	_, said, _, err := upgrade(t, "18", "v2", "/srv-servera-server-1 servera-env-1/x servera-env-1/servera-server")
	if err != nil || !strings.Contains(said, "own containers (srv-servera-server-1)") {
		t.Errorf("%v\n%s", err, said)
	}
	guide, err := os.ReadFile("../docs/guides/upgrading.md")
	if err != nil || !strings.Contains(string(guide), "# A service with one of Servera's names") {
		t.Errorf("the guide has no such part: %v", err)
	}
}
