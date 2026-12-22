package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestWALWanted(t *testing.T) {
	seg := func(tl, n string) string { return "0000000" + tl + "0000000000000" + n }
	files := []string{
		"./.shipped/" + seg("1", "01E") + ".gz", "./.shipped/" + seg("1", "01F") + ".gz", "./.shipped/" + seg("1", "01F") + ".00000028.backup",
		"./.shipped/" + seg("1", "020") + ".gz", "./.shipped/00000002.history", "./" + seg("2", "020"), "./" + seg("2", "021"), "./" + seg("2", "022") + ".partial", "./.shipped/.to",
	}
	pick := func(start, last string, missing ...string) []string {
		out := []string{}
		for _, f := range walWanted(files, start, last, missing) {
			out = append(out, filepath.Base(f))
		}
		return out
	}
	for name, c := range map[string]struct{ got, want []string }{
		"from the base backup on":          {pick(seg("1", "01F"), ""), []string{seg("1", "01F") + ".gz", seg("1", "020") + ".gz", "00000002.history", seg("2", "020"), seg("2", "021")}},
		"up to the segment closed for it":  {pick(seg("1", "020"), seg("2", "020")), []string{seg("1", "020") + ".gz", "00000002.history", seg("2", "020")}},
		"what is missing, of any timeline": {pick(seg("1", "01E"), "", seg("2", "020")), []string{seg("1", "020") + ".gz", "00000002.history", seg("2", "020")}},
		"all without a start":              {pick("", ""), []string{seg("1", "01E") + ".gz", seg("1", "01F") + ".gz", seg("1", "020") + ".gz", "00000002.history", seg("2", "020"), seg("2", "021")}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: %v, want %v", name, c.got, c.want)
		}
	}
}

func shell(t *testing.T, stdin []byte, dir, script string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"-c", script, "sh"}, args...)...)
	cmd.Dir, cmd.Stdin = dir, bytes.NewReader(stdin)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func listed(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func gz(t *testing.T, text string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A WAL file arrives whole or not at all, and one that cannot be read counts as missing.
func TestTakeWAL(t *testing.T) {
	const one, two, three = "000000010000000000000001.gz", "000000010000000000000002.gz", "000000010000000000000003"
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range []struct {
		name string
		data []byte
	}{{"./.shipped/" + one, gz(t, "first")}, {"./" + two, gz(t, "second")[:12]}, {"./" + three, []byte("third")}} {
		if err := w.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: int64(len(f.data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "restore wal")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := shell(t, b.Bytes()[:1541], "", takeWALScript, dir); err == nil {
		t.Error("half a file was taken")
	}
	if got := listed(t, dir); len(got) != 0 {
		t.Errorf("half a file left %v", got)
	}
	if _, err := shell(t, b.Bytes(), "", takeWALScript, dir); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, dir); !slices.Equal(got, []string{one, two, three}) {
		t.Errorf("arrived: %v", got)
	}
	if bad, err := shell(t, nil, "", dropDamagedWALScript, dir); err != nil || bad != "./"+two {
		t.Errorf("damaged: %q, %v", bad, err)
	}
	if bad, err := shell(t, nil, "", dropDamagedWALScript, dir); err != nil || bad != "" {
		t.Errorf("damaged again: %q, %v", bad, err)
	}
	if got := listed(t, dir); !slices.Equal(got, []string{one, three}) {
		t.Errorf("kept: %v", got)
	}
}

// What a recovery left beside the archive goes when it is over, not before.
func TestRecoveredWALGoes(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"wal-archive", "restore-wal", "data"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	signal := filepath.Join(dir, "data", "recovery.signal")
	for _, f := range []string{filepath.Join(dir, "data", "PG_VERSION"), signal} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PGDATA", filepath.Join(dir, "data"))
	for _, want := range [][]string{{"data", "restore-wal", "wal-archive"}, {"data", "wal-archive"}} {
		if _, err := shell(t, nil, "", compressWALScript, filepath.Join(dir, "wal-archive"), "10"); err != nil {
			t.Fatal(err)
		}
		if got := listed(t, dir); !slices.Equal(got, want) {
			t.Errorf("there is %v, want %v", got, want)
		}
		_ = os.Remove(signal)
	}
}

// The settings of a recovery as Postgres uses them: each segment is found as it was archived, and in the
// end neither they nor what an earlier recovery left are there.
func TestRecoveryConf(t *testing.T) {
	data, wal := t.TempDir(), filepath.Join(t.TempDir(), "restore-wal")
	conf := filepath.Join(data, "postgresql.auto.conf")
	put := func(name string, text []byte) {
		t.Helper()
		if err := os.WriteFile(name, text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(wal, 0o700); err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(wal, "0000A"), []byte("plain"))
	put(filepath.Join(wal, "0000B.gz"), gz(t, "compressed"))
	const own = "# Do not edit this file manually!\nwork_mem = '8MB'\n"
	put(conf, []byte(own+"\n# Added by Servera for point-in-time recovery\nrestore_command = 'cp /old/%f \"%p\"'\nrecovery_target_time = '2026-01-01 00:00:00+00'\nrecovery_target_action = 'promote'\n"))

	if _, err := shell(t, []byte(recoveryConf(wal, "2026-12-22 07:20:12+00")), "", recoverScript, data); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(data, "recovery.signal")); err != nil {
		t.Error(err)
	}
	text, _ := os.ReadFile(conf)
	setting := func(name string) string {
		m := regexp.MustCompile(`(?m)^`+name+` = '?(.*?)'?$`).FindAllStringSubmatch(string(text), -1)
		if len(m) != 1 {
			t.Fatalf("%s is set %d times:\n%s", name, len(m), text)
		}
		return m[0][1]
	}
	if setting("recovery_target_time") != "2026-12-22 07:20:12+00" || setting("recovery_target_action") != "promote" || setting("hot_standby") != "off" || setting("work_mem") != "8MB" {
		t.Errorf("settings:\n%s", text)
	}
	restore := func(file string) (string, error) {
		cmd := strings.NewReplacer("%f", file, "%p", "RECOVERYXLOG", "%%", "%").Replace(setting("restore_command"))
		_ = os.Remove(filepath.Join(data, "RECOVERYXLOG"))
		_, err := shell(t, nil, data, cmd)
		got, _ := os.ReadFile(filepath.Join(data, "RECOVERYXLOG"))
		return string(got), err
	}
	for file, want := range map[string]string{"0000A": "plain", "0000B": "compressed"} {
		if got, err := restore(file); err != nil || got != want {
			t.Errorf("%s: %q, %v", file, got, err)
		}
	}
	if got, err := restore("0000C"); err == nil || got != "" {
		t.Errorf("a segment that is not there was found: %q", got)
	}
	if _, err := shell(t, nil, data, setting("recovery_end_command")); err != nil {
		t.Fatal(err)
	}
	if text, _ = os.ReadFile(conf); strings.TrimSpace(string(text)) != strings.TrimSpace(own) {
		t.Errorf("left behind:\n%s", text)
	}
	if _, err := os.Stat(wal); !os.IsNotExist(err) {
		t.Errorf("the WAL is still there: %v", err)
	}
	if all := recoveryConf(wal, ""); strings.Contains(all, "recovery_target") {
		t.Errorf("without a time:\n%s", all)
	}
	// Right before a table was dropped (ADR 0107): that record is not replayed.
	before := recoveryConfBefore(wal, "1/2A000028")
	for _, want := range []string{"recovery_target_lsn = '1/2A000028'", "recovery_target_inclusive = off", "recovery_target_action = 'promote'", "hot_standby = off"} {
		if strings.Count(before, "\n"+want+"\n") != 1 {
			t.Errorf("before a record, %s is not set once:\n%s", want, before)
		}
	}
	if strings.Contains(before, "recovery_target_time") {
		t.Errorf("two targets:\n%s", before)
	}
}
