package server

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	// answers says how a request is answered, by its method and path; 0 is as usual.
	answers func(what string) int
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
		if m.answers != nil {
			if code := m.answers(r.Method + " " + r.URL.Path); code != 0 {
				http.Error(w, "answered", code)
				return
			}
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
	script := "set -u -o pipefail\nurl='" + url + "'\npiece=1\ntmp=$(mktemp" + functions + "\nsleep() { :; }\ndd() { [ -e \"$tmp/read\" ] && : >\"$tmp/piece\" || cat >\"$tmp/piece\"; : >\"$tmp/read\"; }\n"
	script += "setsid() { \"$@\"; }\n"                // it runs the docker of a test, which is a function
	if _, err := exec.LookPath("flock"); err != nil { // macOS
		script += `flock() { perl -e 'open(my $f, ">&=", $ARGV[1]) or exit 1; flock($f, 6) or exit 1' -- "$@"; }` + "\n"
	}
	script += strings.ReplaceAll(lines, "switching svm_s\n", "switching svm_s "+file+".lock\n")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "bash", file)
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
	const tools = "docker() { case \"$1\" in ps) echo c1 ;; service) return 1 ;; esac; }\n"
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
			if tc.sent {
				m.ends = 5
			}
			out, err := moveBash(t, m.URL, tools+tc.lines).CombinedOutput()
			if (err == nil) != tc.sent {
				t.Errorf("%v %s", err, out)
			}
			all := strings.TrimSpace(m.all())
			last := all[strings.LastIndex(all, "\n")+1:]
			if want := strings.TrimSpace("/switch Bearer svm_s " + tc.told); last != want {
				t.Errorf("it ended with %q", last)
			}
		})
	}
}

// startsTools stand in for a server with an application and an app of a stack in two containers, one of which
// takes a while to stop. What is started or stopped is written to $TMPDIR.log.
const startsTools = `docker() {
  case "$1 $2" in
    "service inspect") echo 3 ;;
    "ps -aq") echo c1 ;;
    "ps -q") echo c1; echo c2 ;;
    "stop "*) echo "stopping $2" >>"$TMPDIR.log"; command sleep 1 ;;
    "exec "*) command sleep 30 ;;
    "service scale" | "start "*) echo "$*" >>"$TMPDIR.log" ;;
  esac
}
app web shop-web ''
app worker shop-stack worker
switching svm_s
`

const allStarted = "service scale -d shop-web=3\nservice scale -d shop-stack_worker=3\nstart c1\nstart c2\n"

// startsBash runs lines after startsTools; started reads what was started and stopped.
func startsBash(t *testing.T, url, lines string) (cmd *exec.Cmd, started func() string) {
	t.Helper()
	cmd = moveBash(t, url, startsTools+lines)
	dir := t.TempDir() + "/tmp"
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(cmd.Env, "TMPDIR="+dir)
	return cmd, func() string {
		log, _ := os.ReadFile(dir + ".log")
		return string(log)
	}
}

// Where Servera cannot start the apps, or does not know the switch any more, as after a crash, the script starts
// them as they were. It does not where Servera does so itself, or may have all of the data and go on.
func TestMoveScriptStartsAgain(t *testing.T) {
	t.Parallel()
	const two = "begin svm_a small\nprintf x | send\nend $?\nrm -f \"$tmp/read\"\nlast=1\nbegin svm_b big\nprintf y | send\nend $?\nfinish\n"
	always := func(what string, code int) func(string) int {
		return func(asked string) int {
			if asked == what {
				return code
			}
			return 0
		}
	}
	// from answers 410 from a request on, as a Servera that restarted.
	from := func(what string) func(string) int {
		gone := false
		return func(asked string) int {
			if gone = gone || asked == what; gone {
				return http.StatusGone
			}
			return 0
		}
	}
	waits := 0
	for name, tc := range map[string]struct {
		answers        func(string) int
		lines, started string
	}{
		"Servera has done it":        {nil, "exit 1\n", ""},
		"Servera does not know it":   {always("DELETE /switch", http.StatusGone), "exit 1\n", allStarted},
		"Servera could not":          {always("DELETE /switch", http.StatusConflict), "exit 1\n", allStarted},
		"Servera takes too long":     {always("DELETE /switch", http.StatusAccepted), "exit 1\n", allStarted},
		"it was never let in":        {always("GET /switch", http.StatusGone), "", ""},
		"it may have been all":       {from("POST /done"), "last=1\nbegin svm_a db\nprintf x | send\nend 0\nfinish\n", ""},
		"it is broken off for good":  {always("DELETE /switch", http.StatusGone), "last=1\nbegin svm_a db\nend 1\nfinish\n", allStarted},
		"a restart at the first one": {from("POST /done"), two, allStarted},
		"a restart at its data":      {from("PUT /data/0"), two, allStarted},
		"Servera is done after a while": {func(asked string) int {
			if asked == "DELETE /switch" && waits < 5 {
				waits++
				return http.StatusAccepted
			}
			return 0
		}, "exit 1\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			m.answers = tc.answers
			cmd, started := startsBash(t, m.URL, tc.lines)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Errorf("it went through: %s", out)
			}
			if got := started(); got != tc.started {
				t.Errorf("started %q, want %q\n%s", got, tc.started, out)
			}
		})
	}
}

// Once all was sent the script stays until the switch is over: its data may still not go in, or a certificate
// not come. Whoever stops it then does not stop the switch.
func TestMoveScriptStaysForTheApps(t *testing.T) {
	t.Parallel()
	const all = "last=1\nbegin svm_a db\nprintf x | send\nend $?\nfinish\n"
	for name, tc := range map[string]struct {
		became  int
		stop    bool
		started string
	}{
		"it switched":                      {http.StatusNoContent, false, ""},
		"it failed, and Servera could not": {http.StatusConflict, false, allStarted},
		"Servera restarted":                {http.StatusGone, false, ""},
		"Ctrl-C":                           {0, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			var over atomic.Bool
			m.answers = func(asked string) int {
				switch {
				case asked == "GET /switch" && over.Load():
					return http.StatusGone
				case asked == "DELETE /switch":
					if !over.Load() {
						t.Error("it ended the switch")
					}
					return tc.became
				}
				return 0
			}
			cmd, started := startsBash(t, m.URL, all)
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			said := bufio.NewScanner(out)
			for said.Scan() && !strings.Contains(said.Text(), "ends with the switch") {
			}
			time.Sleep(time.Second)
			if got := started(); got != "" {
				t.Errorf("started while the switch goes on: %q", got)
			}
			if tc.stop {
				_ = cmd.Process.Signal(syscall.SIGTERM) // of the process that this test started
			} else {
				over.Store(true)
			}
			for said.Scan() {
			}
			if err := cmd.Wait(); err != nil || started() != tc.started {
				t.Errorf("%v, started %q", err, started())
			}
		})
	}
}

// Servera's answer to what the script says in the background ends it in the middle of a dump, which can take
// long to say anything.
func TestMoveScriptEndsWithItsSwitch(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	m.ends = 3
	m.answers = func(asked string) int {
		if asked == "DELETE /switch" {
			return http.StatusGone
		}
		return 0
	}
	cmd, started := startsBash(t, m.URL, "shell_postgres=sh\ndump_postgres=x\ndatabase svm_a db shop-db '' postgres\nfinish\n")
	begun := time.Now()
	out, err := cmd.CombinedOutput()
	if took := time.Since(begun); err == nil || took > 10*time.Second || started() != allStarted {
		t.Errorf("%v after %s, started %q\n%s", err, took, started(), out)
	}
	if !strings.Contains(string(out), "Nothing more is done here: it was cancelled") {
		t.Errorf("it does not say why: %s", out)
	}
}

// Cancel in Servera and then Ctrl-C, while an app is stopping: Servera started it before it had stopped, which
// did nothing.
func TestMoveScriptStartsWhatWasStopping(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	cmd, started := startsBash(t, m.URL, "replicas() { echo 0; }\nhalt worker shop-stack worker\nfinish\n")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; started() == ""; i++ {
		if i > 200 {
			t.Fatal("nothing was stopped")
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) // the group that this test has just made
	if err := cmd.Wait(); err == nil || started() != "stopping c1\nstart c1\n" {
		t.Errorf("%v: %q", err, started())
	}
}

// Nobody reads any more what the script says, as after Ctrl-C with a tee behind it. The apps start all the same.
func TestMoveScriptWithoutAReader(t *testing.T) {
	t.Parallel()
	for name, lines := range map[string]string{"at the end": "command sleep 1\nexit 1\n", "in between": "command sleep 1\necho a\necho b\ncommand sleep 30\n"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			m.refuse = "DELETE /switch"
			cmd, started := startsBash(t, m.URL, lines)
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			cmd.Stdout, cmd.Stderr = w, w
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			w.Close()
			_, _ = r.Read(make([]byte, 5))
			r.Close()
			if err := cmd.Wait(); err == nil || !strings.HasSuffix(started(), allStarted) { // an old bash writes there what it could not say
				t.Errorf("%v: started %q", err, started())
			}
		})
	}
}

// A second command of a switch waits for the first to be gone: that may still have to start the apps.
func TestMoveScriptRunsOnce(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	lock := t.TempDir() + "/lock"
	first := moveBash(t, m.URL, "switching svm_s "+lock+"\napart command sleep 30\n")
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	asked := func() int {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.asked
	}
	for i := 0; asked() == 0; i++ {
		if i > 200 {
			t.Fatal("the first did not begin")
		}
		time.Sleep(20 * time.Millisecond)
	}
	second := "switching svm_t " + lock + "\nexit 7\n"
	if out, err := moveBash(t, m.URL, second).CombinedOutput(); err == nil || !strings.Contains(string(out), "has not ended here yet") || m.all() != "" {
		t.Errorf("%v: %s, told %q", err, out, m.all())
	}
	_ = first.Process.Signal(syscall.SIGTERM) // of the process that this test started
	_ = first.Wait()
	// What it left in the background does not hold the file.
	cmd := moveBash(t, m.URL, second)
	if out, _ := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() != 7 {
		t.Errorf("after the first has ended: %s", out)
	}
}

// An application that the script stopped after the switch had ended runs again: Servera started it before that.
func TestMoveScriptUndoesALateStop(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	m.ends = 2 // the switch begins, and the application may be stopped
	cmd, started := startsBash(t, m.URL, "halt web shop-web ''\n")
	out, err := cmd.CombinedOutput()
	if err == nil || started() != "service scale -d shop-web=0\nservice scale -d shop-web=3\n" || !strings.Contains(string(out), "it was cancelled") {
		t.Errorf("%v: %q\n%s", err, started(), out)
	}
}

// What would go on writing where nobody stops it keeps the command from beginning.
func TestMoveScriptLooksFirst(t *testing.T) {
	t.Parallel()
	const tools = "docker() { [ \"$1\" = ps ] && [ \"$2\" = \"$SHOWS\" ] && echo c1; return 0; }\n"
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
			m.ends = 1
			cmd := moveBash(t, m.URL, tools+tc.line+"\nswitching svm_s\nfinish\n")
			cmd.Env = append(cmd.Env, "SHOWS="+tc.shows)
			out, err := cmd.CombinedOutput()
			if (err == nil) != (tc.says == "") || !strings.Contains(string(out), tc.says) || (m.asked > 0) != (tc.says == "") || tc.says != "" && m.all() != "" {
				t.Errorf("%v, asked %d times, told %q: %s", err, m.asked, m.all(), out)
			}
		})
	}
}

// Servera hears from the script of a switch for as long as it lives, and no longer.
func TestMoveScriptIsHeard(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	cmd := moveBash(t, m.URL, "switching svm_s\ncommand sleep 30\n")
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
