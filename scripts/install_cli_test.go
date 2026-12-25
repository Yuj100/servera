package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A server built from a commit has no release of its own to hand out: the script picks one by the rule of
// `servera upgrade` (internal/cli, newestFor).
func TestInstallCLIPicksARelease(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	release := func(tag, pre string) string {
		return `{"tag_name": "` + tag + `", "draft": false, "prerelease": ` + pre + `, "body": "a \"tag_name\": \"v9.0.0\", \"prerelease\": false"}`
	}
	for name, tc := range map[string]struct {
		version, list, want string
	}{
		"a final release before a candidate": {"main-cc91231", release("v1.1.0-rc.1", "true") + "," + release("v1.0.0", "false"), "v1.0.0"},
		"the highest, not the last one out":  {"__SERVERA_VERSION__", release("v1.9.5", "false") + "," + release("v1.10.0", "false") + "," + release("v1.9.4", "false"), "v1.10.0"},
		"while there is no final release":    {"dev", release("v0.1.0-rc.9", "true") + ",\n" + release("v0.1.0-rc.54", "true"), "v0.1.0-rc.54"},
		"the version of the server":          {"v1.1.0-rc.1", "", "v1.1.0-rc.1"},
	} {
		dir := t.TempDir()
		// curl answers the list, and fails at the download: what would be installed has been said by then.
		curl := "#!/bin/sh\ncase \"$*\" in *api.github.com*) cat \"$LIST\" ;; *) exit 22 ;; esac\n"
		if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(curl), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "list"), []byte("["+tc.list+"]"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh")
		cmd.Stdin = strings.NewReader(strings.Replace(string(CLIInstaller), "__SERVERA_VERSION__", tc.version, 1))
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "LIST="+filepath.Join(dir, "list"), "SERVERA_CLI_DIR="+dir)
		out, _ := cmd.CombinedOutput()
		if !strings.Contains(string(out), "Downloading servera "+tc.want+" for ") {
			t.Errorf("%s: want %s\n%s", name, tc.want, out)
		}
	}
}
