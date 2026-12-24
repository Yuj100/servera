package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// moveTaker stands in for Servera: it breaks off as many requests as it is told to, and keeps the rest.
type moveTaker struct {
	*httptest.Server
	mu     sync.Mutex
	breaks int    // connections closed without a word
	busy   int    // answers of a proxy without its server
	refuse string // a request that is refused for good: its method and path
	got    []string
	asked  int // how often the script of a switch asked
	ends   int // after how many of those the switch is over; 0 is never
}

func newMoveTaker(t *testing.T) *moveTaker {
	m := &moveTaker{}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.breaks > 0 {
			m.breaks--
			panic(http.ErrAbortHandler)
		}
		if m.busy > 0 {
			m.busy--
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if m.refuse == r.Method+" "+r.URL.Path {
			http.Error(w, "not known here", http.StatusGone)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/switch" {
			if m.asked++; m.ends > 0 && m.asked > m.ends {
				http.Error(w, "it was cancelled", http.StatusGone)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		m.got = append(m.got, r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		if strings.Contains(string(body), "full disk") {
			http.Error(w, "the disk is full", http.StatusInsufficientStorage)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(m.Close)
	return m
}

func (m *moveTaker) all() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.got, "\n")
}

// moveBash runs lines after the functions of the real script, on this computer: as no root, without the
// tools of a server, and without its pauses.
func moveBash(t *testing.T, url, lines string) *exec.Cmd {
	t.Helper()
	for _, tool := range []string{"bash", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	_, functions, ok := strings.Cut(moveScript(url, "Shop / production", false), "\ntmp=$(mktemp")
	if !ok {
		t.Fatal("the script begins otherwise")
	}
	functions = strings.Replace(functions, "command sleep 20", "command sleep 0.2", 1)
	file := filepath.Join(t.TempDir(), "move.sh")
	script := "set -u -o pipefail\nurl='" + url + "'\npiece=1\ntmp=$(mktemp" + functions + "\nsleep() { :; }\ndd() { [ -e \"$tmp/read\" ] && : >\"$tmp/piece\" || cat >\"$tmp/piece\"; : >\"$tmp/read\"; }\n" + lines
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", file)
	cmd.Env = append(os.Environ(), "TMPDIR="+t.TempDir(), "no_proxy=127.0.0.1")
	return cmd
}

// A connection that breaks costs a request and not the copy: curl itself does not try those again.
func TestMoveScriptTriesAgain(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		breaks, busy int
		data         string
		sent         bool
		says         string
	}{
		"whole":                {0, 0, "a dump", true, "sent"},
		"it breaks":            {3, 0, "a dump", true, "sent"},
		"a proxy alone":        {0, 3, "a dump", true, "sent"},
		"it never comes back":  {1000, 0, "a dump", false, "failed: curl:"},
		"refused for a reason": {0, 0, "full disk", false, "failed: the disk is full"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			m.breaks, m.busy = tc.breaks, tc.busy
			out, err := moveBash(t, m.URL, "begin svm_x db\nprintf '"+tc.data+"' | send\nend $?\nfinish\n").CombinedOutput()
			if (err == nil) != tc.sent || !strings.Contains(string(out), tc.says) {
				t.Errorf("%v %s", err, out)
			}
			pieces := strings.Count(m.all(), "/data/0 Bearer svm_x "+tc.data)
			if tc.breaks < 1000 && pieces != 1 {
				t.Errorf("%d times a piece: %s", pieces, m.all())
			}
			if tc.sent != strings.Contains(m.all(), "/done Bearer svm_x pieces\t") {
				t.Errorf("the report: %s", m.all())
			}
		})
	}
	// Also the report alone, without which nothing would be put in place.
	m := newMoveTaker(t)
	out, err := moveBash(t, m.URL, "begin svm_x db\nprintf 'warn\\tone stays\\n' >\"$tmp/report\"\nend 0\nfinish\n").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "  one stays") || !strings.HasPrefix(m.all(), "/done") {
		t.Errorf("%v %s: %s", err, out, m.all())
	}
}

// A command that is broken off says so, for the item under way only, and leaves nothing behind.
func TestMoveScriptBrokenOff(t *testing.T) {
	t.Parallel()
	// Tests that a script started with & ignore SIGINT, and bash cannot trap what it was started without.
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGINT)
	t.Cleanup(func() { signal.Stop(c) })
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			cmd := moveBash(t, m.URL, "begin svm_a one\nend 0\nbegin svm_b two\ncall 1 \"$url/ready\"\ncommand sleep 30 | cat\nend 0\nfinish\n")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			for i := 0; !strings.Contains(m.all(), "/ready"); i++ {
				if i > 200 {
					t.Fatal("the second one did not begin")
				}
				time.Sleep(50 * time.Millisecond)
			}
			// The group that this test has just made, as a terminal does.
			if err := syscall.Kill(-cmd.Process.Pid, sig); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil || cmd.ProcessState.ExitCode() != 128+int(sig) {
				t.Errorf("it ended with %v", err)
			}
			if all := m.all(); !strings.HasSuffix(all, "/done Bearer svm_b failed\tThe command was stopped\n") || strings.Count(all, "/done") != 2 {
				t.Errorf("told: %s", all)
			}
			for _, env := range cmd.Env {
				if dir, ok := strings.CutPrefix(env, "TMPDIR="); ok && dir != os.Getenv("TMPDIR") {
					if left, _ := os.ReadDir(dir); len(left) > 0 {
						t.Errorf("it leaves %v", left)
					}
				}
			}
		})
	}
}

// The script of a switch says that it ended early, and why; one that sent everything does not.
func TestMoveScriptOfASwitch(t *testing.T) {
	t.Parallel()
	const tools = "setsid() { \"$@\"; }\ndocker() { case \"$1\" in ps) echo c1 ;; service) return 1 ;; esac; }\n"
	const all = "switching svm_s\nbegin svm_a db\nprintf 'a dump' | send\nend $?\n"
	for name, tc := range map[string]struct {
		lines, told string
		sent        bool
	}{
		"whole":                {all + "finish\n", "", true},
		"an app does not stop": {"switching svm_s\nhalt web shop-web ''\n" + all, "web does not stop on Dokploy's server", false},
		"not all of it":        {all + "bad=1\nfinish\n", "Not all of the data was sent", false},
		"it breaks off":        {all + "exit 1\n", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			out, err := moveBash(t, m.URL, tools+tc.lines).CombinedOutput()
			if (err == nil) != tc.sent {
				t.Errorf("%v %s", err, out)
			}
			all := strings.TrimSpace(m.all())
			last := all[strings.LastIndex(all, "\n")+1:]
			if want := strings.TrimSpace("/switch Bearer svm_s " + tc.told); !tc.sent && last != want || tc.sent && !strings.HasPrefix(last, "/done") {
				t.Errorf("it ended with %q", last)
			}
		})
	}
}

// Where Servera does not know a switch any more, as after a crash, its script starts the apps as they were. It
// does not where Servera does so itself, or may have all of the data and go on.
func TestMoveScriptStartsAgain(t *testing.T) {
	t.Parallel()
	const tools = `setsid() { "$@"; }
docker() {
  case "$1 $2" in
    "service inspect") echo 3 ;;
    "ps -aq") echo c1 ;;
    "ps -q") echo c1; echo c2 ;;
    "service scale" | "start "*) echo "$*" >>"$TMPDIR.log" ;;
  esac
}
app web shop-web ''
app worker shop-stack worker
switching svm_s
`
	const all = "service scale -d shop-web=3\nservice scale -d shop-stack_worker=3\nstart c1\nstart c2\n"
	for name, tc := range map[string]struct{ refuse, lines, started string }{
		"Servera does it":           {"", "exit 1\n", ""},
		"Servera does not know it":  {"DELETE /switch", "exit 1\n", all},
		"it was never let in":       {"GET /switch", "", ""},
		"it may have been all":      {"POST /done", "begin svm_a db\nprintf x | send\nend 0\nfinish\n", ""},
		"it is broken off for good": {"DELETE /switch", "begin svm_a db\nend 1\nfinish\n", all},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			m.refuse = tc.refuse
			cmd := moveBash(t, m.URL, tools+tc.lines)
			dir := t.TempDir() + "/tmp"
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			cmd.Env = append(cmd.Env, "TMPDIR="+dir)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Errorf("it went through: %s", out)
			}
			if started, _ := os.ReadFile(dir + ".log"); string(started) != tc.started {
				t.Errorf("started %q, want %q\n%s", started, tc.started, out)
			}
		})
	}
}

// An application that the script stopped after the switch had ended runs again: Servera started it before that.
func TestMoveScriptUndoesALateStop(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	m.ends = 2 // the switch begins, and the application may be stopped
	out, err := moveBash(t, m.URL, `setsid() { "$@"; }
docker() { case "$1 $2" in "service inspect") echo 3 ;; "service scale") echo "did $*" >&2 ;; esac; }
switching svm_s
halt web shop-web ''
`).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "did service scale -d shop-web=3") || !strings.Contains(string(out), "it was cancelled") {
		t.Errorf("%v: %s", err, out)
	}
}

// What would go on writing where nobody stops it keeps the command from beginning.
func TestMoveScriptLooksFirst(t *testing.T) {
	t.Parallel()
	const tools = "setsid() { \"$@\"; }\ndocker() { [ \"$1\" = ps ] && [ \"$2\" = \"$SHOWS\" ] && echo c1; return 0; }\n"
	for name, tc := range map[string]struct{ shows, line, says string }{
		"a stack elsewhere":     {"", "app worker shop-stack worker", "worker is on another server"},
		"a stack here":          {"-aq", "app worker shop-stack worker", ""},
		"an application":        {"", "app web shop-web ''", ""},
		"a stopped one runs":    {"-q", "idle old shop-old ''", "old runs, though"},
		"a stopped one is down": {"-aq", "idle old shop-old ''", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			cmd := moveBash(t, m.URL, tools+tc.line+"\nswitching svm_s\nfinish\n")
			cmd.Env = append(cmd.Env, "SHOWS="+tc.shows)
			out, err := cmd.CombinedOutput()
			if (err == nil) != (tc.says == "") || !strings.Contains(string(out), tc.says) || (m.asked > 0) != (tc.says == "") || m.all() != "" {
				t.Errorf("%v, asked %d times, told %q: %s", err, m.asked, m.all(), out)
			}
		})
	}
}

// Servera hears from the script of a switch for as long as it lives, and no longer.
func TestMoveScriptIsHeard(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	cmd := moveBash(t, m.URL, "setsid() { :; }\nswitching svm_s\ncommand sleep 30\n")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	asked := func() int {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.asked
	}
	for i := 0; asked() < 4; i++ {
		if i > 200 {
			t.Fatalf("it asked %d times", asked())
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Kill() // the process that this test started
	_ = cmd.Wait()
	time.Sleep(time.Second)
	was := asked()
	time.Sleep(time.Second)
	if now := asked(); now != was {
		t.Errorf("it is heard after its end: %d, then %d", was, now)
	}
}
