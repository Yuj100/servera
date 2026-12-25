package cli

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"

	"github.com/servera-build/servera/internal/cli/tui"
)

// Keeping the CLI (and the MCP server, which is the same program) in step with the installation
// (ADR 0091): `servera version` says whether it is, `servera upgrade` makes it so, and other
// commands say so in a line, once a day, when it is not.

const releasesRepo = "servera-build/servera"

// releaseVersion reports whether v names a release (v0.1.0, v0.1.0-rc.34), not a build from a
// commit ("main-cc91231", "dev").
func releaseVersion(v string) bool {
	return strings.HasPrefix(v, "v") && semver.IsValid(v)
}

// olderThan reports whether the CLI's version is older than want; never for builds from a commit.
func olderThan(have, want string) bool {
	return releaseVersion(have) && releaseVersion(want) && semver.Compare(have, want) < 0
}

// upgradesTo reports whether `servera upgrade` installs want over have on its own: only a newer one.
// Going down is asked for by name (--version): an older CLI may lack the upgrade command itself.
func upgradesTo(have, want string) bool {
	return releaseVersion(want) && have != want && !olderThan(want, have)
}

// installationVersion asks the signed-in installation which version it runs: the CLI that matches
// it. "" when the CLI is not signed in or the installation does not say.
func installationVersion(ctx context.Context) (version, url string) {
	cfg, err := LoadConfig()
	if err != nil {
		return "", ""
	}
	cl, err := NewClient(cfg)
	if err != nil {
		return "", ""
	}
	var v struct {
		Current string `json:"current"`
	}
	if err := cl.Do(ctx, http.MethodGet, "/system/version", nil, &v); err != nil {
		return "", cl.URL
	}
	if v.Current != "" && v.Current[0] >= '0' && v.Current[0] <= '9' {
		v.Current = "v" + v.Current // a release named without its v
	}
	return v.Current, cl.URL
}

// releasesURL lists the newest releases, newest first. A test points it elsewhere.
var releasesURL = "https://api.github.com/repos/" + releasesRepo + "/releases?per_page=30"

type githubRelease struct {
	Tag        string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
}

// newestRelease is the release on GitHub for a CLI that is not signed in to an installation.
func newestRelease(ctx context.Context) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub answered %s", res.Status)
	}
	var rels []githubRelease
	if err := json.NewDecoder(res.Body).Decode(&rels); err != nil {
		return "", errors.New("no release found")
	}
	if v := newestFor(Version, rels); v != "" {
		return v, nil
	}
	return "", errors.New("no release found")
}

// newestFor is the highest version among rels that a CLI of version have moves to, by the server's rule
// (fetchChannel): final releases, and pre-releases too when it is one. Without a final release in the
// list, a CLI built from a commit takes the newest pre-release, and a final one stays what it is.
func newestFor(have string, rels []githubRelease) string {
	pre := releaseVersion(have) && semver.Prerelease(have) != ""
	final, highest := "", ""
	for _, r := range rels {
		if !releaseVersion(r.Tag) {
			continue
		}
		if highest == "" || olderThan(highest, r.Tag) {
			highest = r.Tag
		}
		if !r.Prerelease && (final == "" || olderThan(final, r.Tag)) {
			final = r.Tag
		}
	}
	switch {
	case pre:
		return highest
	case final == "" && releaseVersion(have) && highest != "":
		return have
	}
	return firstNonEmpty(final, highest)
}

// wantedVersion is the CLI version to run: the installation's, else the newest release for this CLI.
func wantedVersion(ctx context.Context) (version, from string, err error) {
	if v, url := installationVersion(ctx); releaseVersion(v) {
		return v, url, nil
	}
	v, err := newestRelease(ctx)
	return v, "GitHub", err
}

func versionCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{Use: "version", Short: "Print the CLI version, and whether it matches the installation", RunE: func(cmd *cobra.Command, _ []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Second)
		defer cancel()
		inst, url := installationVersion(ctx)
		if asJSON {
			return json.NewEncoder(os.Stdout).Encode(map[string]any{
				"cli": Version, "installation": inst, "url": url, "outdated": olderThan(Version, inst)})
		}
		if forPeople() {
			ui()
			out := tui.Text.Render("servera ") + tui.Title.Render(Version)
			if inst != "" {
				out += "\n" + tui.Muted.Render(hostOf(url)+" runs ") + tui.Text.Render(inst)
			}
			switch {
			case olderThan(Version, inst):
				out += "\n\n" + tui.Note("This CLI is older than your installation:", "servera upgrade")
			case olderThan(inst, Version):
				out += "\n\n" + tui.Note("This CLI is newer than your installation; tools it lacks answer with an error until it is upgraded.", "")
			case inst == "" && releaseVersion(Version):
				if v, err := newestRelease(ctx); err == nil && olderThan(Version, v) {
					out += "\n\n" + tui.Note(v+" is out:", "servera upgrade")
				}
			}
			show(out)
			return nil
		}
		fmt.Println("servera", Version)
		if inst != "" {
			fmt.Printf("installation %s: %s\n", url, inst)
		}
		switch {
		case olderThan(Version, inst):
			fmt.Printf("This CLI is older than the installation: run `servera upgrade` for %s.\n", inst)
		case olderThan(inst, Version):
			fmt.Println("This CLI is newer than the installation: tools the installation does not have yet answer with an error until it is upgraded.")
		case inst == "" && releaseVersion(Version):
			if v, err := newestRelease(ctx); err == nil && olderThan(Version, v) {
				fmt.Printf("%s is out: run `servera upgrade`.\n", v)
			}
		}
		return nil
	}}
	c.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	return c
}

func upgradeCmd() *cobra.Command {
	var to string
	c := &cobra.Command{
		Use:   "upgrade",
		Short: "Replace this CLI (and its MCP server) with the version your installation runs",
		Long: "Downloads the servera CLI of the version the signed-in installation runs (or --version, or the newest\n" +
			"final release when not signed in) from GitHub, checks it against the release's SHA-256 sums, and\n" +
			"replaces this program with it. A CLI that is itself a pre-release takes newer pre-releases too.\n" +
			"Restart MCP clients (Claude, Cursor…) afterwards to load the new tools.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			from := "--version"
			if to == "" {
				var err error
				if to, from, err = wantedVersion(ctx); err != nil {
					return fmt.Errorf("which version to install: %w", err)
				}
				// Never down on its own: an older CLI may lack this very command. A CLI newer than the
				// installation waits for the installation to catch up.
				if !upgradesTo(Version, to) && to != Version {
					fmt.Printf("servera %s is newer than %s (%s): nothing to do. Upgrade the installation, or pass --version to go back.\n", Version, from, to)
					return nil
				}
			}
			if !releaseVersion(to) {
				return fmt.Errorf("%q is not a release version (v0.1.0-rc.34)", to)
			}
			if to == Version {
				fmt.Printf("servera %s is the version %s runs already.\n", Version, from)
				return nil
			}
			self, err := os.Executable()
			if err != nil {
				return err
			}
			if self, err = filepath.EvalSymlinks(self); err != nil {
				return err
			}
			var p *process
			if moving() {
				p = newProcess("Upgrading servera", []string{Version + " → " + to, runtime.GOOS + "/" + runtime.GOARCH}, "Downloading", "Checking its checksum", "Replacing "+self)
				defer p.stop()
				p.at(0, "from GitHub")
			} else {
				fmt.Printf("Downloading servera %s for %s/%s\n", to, runtime.GOOS, runtime.GOARCH)
			}
			bin, err := downloadCLI(ctx, to)
			if err != nil {
				if p != nil {
					p.fail()
				}
				return err
			}
			if p != nil {
				p.label(0, "Downloaded")
				p.label(1, "Checked its checksum")
				p.at(2, "")
			}
			if err := replaceSelf(self, bin); err != nil {
				if p != nil {
					p.fail()
				}
				return fmt.Errorf("replace %s: %w (install it by hand: curl -fsSL <your installation>/cli/install.sh | sh)", self, err)
			}
			if p != nil {
				p.label(2, "Replaced "+self)
				p.done("  "+tui.Done("servera "+to, ""), "  "+tui.Note("Restart MCP clients (Claude, Cursor…) to load its tools.", ""), "")
			} else {
				fmt.Printf("servera %s → %s (%s). Restart MCP clients to load it.\n", Version, to, self)
			}
			clearUpdateNotice()
			return nil
		},
	}
	c.Flags().StringVar(&to, "version", "", "Install this version instead of the installation's (v0.1.0-rc.34)")
	return c
}

// downloadCLI fetches a release's archive for this system, checks it against the release's
// checksums and returns the servera program inside.
func downloadCLI(ctx context.Context, version string) ([]byte, error) {
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	name := fmt.Sprintf("servera_%s_%s_%s", version, runtime.GOOS, runtime.GOARCH)
	base := "https://github.com/" + releasesRepo + "/releases/download/" + version + "/"
	archive, err := fetch(ctx, base+name+ext)
	if err != nil {
		return nil, fmt.Errorf("no build of %s for %s/%s: %w", version, runtime.GOOS, runtime.GOARCH, err)
	}
	sums, err := fetch(ctx, base+"checksums.txt")
	if err != nil {
		return nil, fmt.Errorf("the release's checksums: %w", err)
	}
	want := ""
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && f[1] == name+ext {
			want = f[0]
		}
	}
	got := sha256.Sum256(archive)
	if want == "" || hex.EncodeToString(got[:]) != want {
		return nil, fmt.Errorf("%s does not match the release's checksum: not installing it", name+ext)
	}
	exe := "servera"
	if runtime.GOOS == "windows" {
		exe = "servera.exe"
	}
	if ext == ".zip" {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if filepath.Base(f.Name) == exe {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, fmt.Errorf("%s has no %s", name+ext, exe)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			return nil, fmt.Errorf("%s has no %s", name+ext, exe)
		}
		if filepath.Base(h.Name) == exe && h.Typeflag == tar.TypeReg {
			return io.ReadAll(tr)
		}
	}
}

func fetch(ctx context.Context, url string) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	return io.ReadAll(res.Body)
}

// replaceSelf puts bin where the running program is: written beside it, then renamed over it, so
// the program is never half written. Windows keeps a running program's file, so it is moved aside
// first.
func replaceSelf(self string, bin []byte) error {
	info, err := os.Stat(self)
	if err != nil {
		return err
	}
	tmp := self + ".new"
	if err := os.WriteFile(tmp, bin, info.Mode().Perm()|0o100); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		old := self + ".old"
		_ = os.Remove(old)
		if err := os.Rename(self, old); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, self); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ---- the daily notice ---------------------------------------------------------------------------

type updateCheck struct {
	Checked time.Time `json:"checked"`
	Wanted  string    `json:"wanted"`
}

func updateCheckPath() string { return filepath.Join(filepath.Dir(configPath()), "update-check.json") }

func clearUpdateNotice() { _ = os.Remove(updateCheckPath()) }

// updateNotice is the line a command prints when the CLI is older than the installation it talks
// to: the installation is asked at most once a day, and the answer kept until then. "" when the
// CLI is current, was built from a commit, or SERVERA_NO_UPDATE_NOTICE is set.
func updateNotice(ctx context.Context) string {
	if os.Getenv("SERVERA_NO_UPDATE_NOTICE") != "" || !releaseVersion(Version) {
		return ""
	}
	var c updateCheck
	if raw, err := os.ReadFile(updateCheckPath()); err == nil {
		_ = json.Unmarshal(raw, &c)
	}
	if time.Since(c.Checked) > 24*time.Hour {
		qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		v, _ := installationVersion(qctx)
		c = updateCheck{Checked: time.Now(), Wanted: v}
		if raw, err := json.Marshal(c); err == nil {
			_ = os.MkdirAll(filepath.Dir(updateCheckPath()), 0o700)
			_ = os.WriteFile(updateCheckPath(), raw, 0o600)
		}
	}
	if olderThan(Version, c.Wanted) {
		if isTTY(os.Stderr) && os.Getenv("TERM") != "dumb" {
			ui()
			return tui.Note(fmt.Sprintf("servera %s is older than your installation (%s):", Version, c.Wanted), "servera upgrade")
		}
		return fmt.Sprintf("servera %s is older than your installation (%s): run `servera upgrade`", Version, c.Wanted)
	}
	return ""
}
