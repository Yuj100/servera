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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/catalog"
	"github.com/servera-build/servera/internal/compose"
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
	queries func(what, query string) // sees each request first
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
		if m.queries != nil {
			m.queries(r.Method+" "+r.URL.Path, r.URL.RawQuery)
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
	functions = strings.Replace(functions, "command sleep 5", "command sleep 0.2", 1)
	functions = strings.Replace(functions, "\naway=180\n", "\naway=${AWAY:-180}\n", 1)
	if !strings.Contains(functions, "command sleep 0.2") || !strings.Contains(functions, "AWAY") {
		t.Fatal("the script waits otherwise")
	}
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
	// Tests that a script started with & ignore SIGINT, those under nohup SIGHUP, and bash cannot trap what
	// it was started without.
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGINT, syscall.SIGHUP)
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
		"not all of it":        {"switching svm_s\nbegin svm_a db\nend 1\nbegin svm_b files\nprintf more | send\nend $?\nfinish\n", "Not all of the data was sent", false},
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
			if strings.Contains(all, "svm_b") {
				t.Errorf("it goes on after one that failed: %s", all)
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
    "stop "*) shift; echo "stopping $*" >>"$TMPDIR.log"; command sleep 1 ;;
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
		"the rest is left to it":     {always("DELETE /switch", http.StatusOK), "exit 1\n", strings.SplitAfter(allStarted, "worker=3\n")[0]},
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

// An app that is on another server of Dokploy's has nothing here to start again. The script says so to Servera
// before anything stops, and does not say that all of them run.
func TestMoveScriptSaysWhatItCannotStart(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		apps, started string
		told          bool // that the others run
	}{
		"one of three runs here": {"app web shop-web ''\n", "service scale -d shop-web=3\n", true},
		"none does":              {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			var asked []string
			m.answers = func(what string) int {
				if what == "DELETE /switch" {
					return http.StatusConflict
				}
				return 0
			}
			m.queries = func(what, query string) { asked = append(asked, what+"?"+query) }
			tools := "docker() {\n  case \"$*\" in\n    \"service inspect\"*shop-web) echo 3 ;;\n    \"service inspect\"*shop-off) echo 0 ;;\n    \"ps -aq\"*shop-stack*) echo c1 ;;\n    \"service inspect\"*) return 1 ;;\n    \"service scale\"*) echo \"$*\" >>\"$TMPDIR.log\" ;;\n  esac\n}\n"
			cmd := moveBash(t, m.URL, tools+tc.apps+"app off shop-off ''\napp job shop-stack job\napp api shop-api ''\napp cron shop-cron ''\nswitching svm_s "+t.TempDir()+"/lock svm_back\nexit 1\n")
			dir := t.TempDir() + "/tmp"
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			cmd.Env = append(cmd.Env, "TMPDIR="+dir)
			out, _ := cmd.CombinedOutput()
			log, _ := os.ReadFile(dir + ".log")
			if string(log) != tc.started || !strings.Contains(string(out), "api, cron did not run on this server and may still be stopped: press Move Back") || strings.Contains(string(out), "The apps run again") {
				t.Errorf("started %q\n%s", log, out)
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			if !slices.Contains(asked, "GET /switch?not=shop-api,shop-cron") || slices.Contains(asked, "POST /switch?not=shop-api,shop-cron") != tc.told {
				t.Errorf("Servera was asked %v", asked)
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
	if err := cmd.Wait(); err == nil || started() != "stopping c1 c2\nstart c1\nstart c2\n" {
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

// Once all was sent, the switch may have gone on in a Servera that restarted: it says so by its record, to the
// token that outlives it.
func TestMoveScriptAsksOneThatRestarted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		became        int
		started, says string
	}{
		"it had not":     {http.StatusConflict, allStarted, "The apps run again. Press Move Back in Servera"},
		"it is starting": {http.StatusAccepted, allStarted, "Servera is still starting the apps. They are started here meanwhile.\nThe apps run again. Press Move Back in Servera if it offers that"},
		"it had":         {http.StatusNoContent, "", ""},
		"nobody knows":   {http.StatusGone, "", "nothing is started here. If the site is down, press Move Back in Servera."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			first := ""
			m.Config.Handler = func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodDelete {
						next.ServeHTTP(w, r)
						return
					}
					m.mu.Lock()
					defer m.mu.Unlock()
					if first == "" {
						first = r.Header.Get("Authorization")
					}
					if r.Header.Get("Authorization") != "Bearer svm_back" {
						w.WriteHeader(http.StatusGone)
						return
					}
					w.WriteHeader(tc.became)
				})
			}(m.Config.Handler)
			lines := strings.Replace(startsTools, "switching svm_s\n", "switching svm_s "+t.TempDir()+"/lock svm_back\n", 1)
			m.ends = 5
			cmd := moveBash(t, m.URL, lines+"last=1\nbegin svm_a db\nprintf x | send\nend $?\nfinish\n")
			dir := t.TempDir() + "/tmp"
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			cmd.Env = append(cmd.Env, "TMPDIR="+dir)
			out, err := cmd.CombinedOutput()
			log, _ := os.ReadFile(dir + ".log")
			if err != nil || first != "Bearer svm_s" || string(log) != tc.started || !strings.Contains(string(out), tc.says) {
				t.Errorf("%v, started %q\n%s", err, log, out)
			}
		})
	}
}

// A piece that Servera refuses because the switch is over says so, and on a line of its own.
func TestMoveScriptSaysThatTheSwitchEnded(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	pieces := 0
	m.answers = func(asked string) int {
		if strings.HasPrefix(asked, "PUT /data/") {
			if pieces++; pieces == 3 {
				return http.StatusGone
			}
		}
		return 0
	}
	cmd, _ := startsBash(t, m.URL, "dd() { echo x >\"$tmp/piece\"; }\nbegin svm_a db\nsend\nend $?\nfinish\n")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "..  failed: The switch ended in Servera\n") {
		t.Errorf("%v: %s", err, out)
	}
	m = newMoveTaker(t)
	m.ends = 3
	cmd, _ = startsBash(t, m.URL, "begin svm_a db\necho x >\"$tmp/pieces\"; printf .\ncommand sleep 3\n")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "\n.\nNothing more is done here: it was cancelled\n") {
		t.Errorf("%v: %s", err, out)
	}
}

// What would go on writing where nobody stops it keeps the command from beginning, and so does what is to be
// copied and is not there.
func TestMoveScriptLooksFirst(t *testing.T) {
	t.Parallel()
	const tools = "docker() { [ \"$1\" = ps ] && [ \"$2\" = \"$SHOWS\" ] && echo c1; [ \"$1 $2 $SHOWS\" != 'service inspect global' ] || echo global; [ \"$1\" != inspect ] || printf '/data\\t/\\n/lost\\t/no/such\\n'; return 0; }\n"
	for name, tc := range map[string]struct{ shows, line, says string }{
		"a stack elsewhere":     {"", "app worker shop-stack worker", "worker is on another server"},
		"a stack here":          {"-aq", "app worker shop-stack worker", ""},
		"an application":        {"", "app web shop-web ''", ""},
		"a stopped one runs":    {"-q", "idle old shop-old ''", "old runs, though"},
		"a stopped one is down": {"-aq", "idle old shop-old ''", ""},
		"on every server":       {"global", "app web shop-web ''", "run “docker service rm shop-web” here, deploy web there again"},
		"a database":            {"-q", "there db shop-db '' ''", ""},
		"one that is down":      {"-aq", "there db shop-db '' ''", "db does not run on this server. Cancel the switch in Servera, start db on Dokploy"},
		"a volume":              {"-q", "there web shop-web '' /data", ""},
		"one without a folder":  {"-q", "there web shop-web '' /lost", "web has no folder at /lost on this server"},
		"one that is not there": {"-q", "there web shop-web '' /other", "web has no folder at /other on this server"},
		"the same, as stopped":  {"global", "idle old shop-old ''", "old runs in the Swarm mode Global"},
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

// A database that is newer than the one in Servera is found before a switch stops anything, and costs a plain copy
// no more than itself. The versions are as the images print them.
func TestMoveScriptKnowsTheVersions(t *testing.T) {
	t.Parallel()
	const tools = `docker() {
  case "$1 $*" in
    "ps "*) echo c1 ;;
    "exec "*"$PROGRAM"*) echo "$PRINTS" ;;
    *) return 1 ;;
  esac
}
`
	for name, tc := range map[string]struct {
		program, prints string
		until           loadsUntil
		is              string // what is too new, or empty where the data goes in
	}{
		"redis":            {"redis-server", "Redis server v=8.12.2 sha=00000000:0 malloc=jemalloc-5.3.0 bits=64 build=1", loadsUntilOf("redis", "redis:8.2-alpine"), "Redis 8.12.2"},
		"the same redis":   {"redis-server", "Redis server v=8.2.7 sha=00000000:0 malloc=jemalloc-5.3.0 bits=64 build=1", loadsUntilOf("redis", "redis:8.2-alpine"), ""},
		"an older redis":   {"redis-server", "Redis server v=7.4.2 sha=00000000:0 malloc=jemalloc-5.3.0 bits=64 build=1", loadsUntilOf("redis", "redis:8.2-alpine"), ""},
		"valkey":           {"redis-server", "Valkey server v=9.0.1 sha=00000000:0 malloc=jemalloc-5.3.0 bits=64 build=1", loadsUntilOf("redis", "redis:8.2-alpine"), ""},
		"postgres":         {"postgres", "postgres (PostgreSQL) 17.5 (Debian 17.5-1.pgdg120+1)", loadsUntilOf("postgres", "servera-postgres:16-1.2.0"), "PostgreSQL 17.5"},
		"a beta":           {"postgres", "postgres (PostgreSQL) 19beta1", loadsUntilOf("postgres", "postgres:16"), "PostgreSQL 19"},
		"the same one":     {"postgres", "postgres (PostgreSQL) 16.11", loadsUntilOf("postgres", "postgres:16"), ""},
		"mysql":            {"mysqld", "/usr/sbin/mysqld  Ver 8.4.3 for Linux on x86_64 (MySQL Community Server - GPL)", loadsUntilOf("mysql", "mysql:5.7"), "MySQL 8.4.3"},
		"mariadb":          {"mariadbd", "mariadbd  Ver 11.8.3-MariaDB-ubu2404 for debian-linux-gnu on x86_64 (mariadb.org binary distribution)", loadsUntilOf("mariadb", "mariadb:10.6"), "MariaDB 11.8.3"},
		"mariadb as mysql": {"mysqld", "mysqld  Ver 10.11.6-MariaDB for debian-linux-gnu", loadsUntilOf("mysql", "mysql:5.7"), ""},
		"it does not say":  {"redis-server", "sh: redis-server: not found", loadsUntilOf("redis", "redis:8.2"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tc.until.from == "" {
				t.Fatal("any version will do")
			}
			has := compose.ShellJoin(tc.until.words("cache"))
			m := newMoveTaker(t)
			m.ends = 1
			run := func(lines string) (string, error) {
				cmd := moveBash(t, m.URL, tools+lines)
				cmd.Env = append(cmd.Env, "PROGRAM="+tc.program, "PRINTS="+tc.prints)
				out, err := cmd.CombinedOutput()
				return string(out), err
			}
			out, err := run("fits cache shop-cache '' " + has + "\nswitching svm_s\nfinish\n")
			if (err == nil) != (tc.is == "") || (m.asked > 0) != (tc.is == "") || tc.is != "" && !strings.Contains(out, "cache is "+tc.is+" here and "+tc.until.here+" in Servera") {
				t.Errorf("a switch: %v, asked %d times: %s", err, m.asked, out)
			}
			out, _ = run("dump() { printf 'a dump' | send; }\nshell_x=sh\ndump_x=x\ndatabase svm_a cache shop-cache '' x " + has + "\nbegin svm_b files\nprintf more | send\nend $?\n")
			all := m.all()
			if strings.Contains(all, "/data/0 Bearer svm_a") != (tc.is == "") || tc.is != "" && !strings.Contains(all, "/done Bearer svm_a failed\tIt is "+tc.is+" on Dokploy and "+tc.until.here+" in Servera") || !strings.Contains(all, "/done Bearer svm_b") {
				t.Errorf("a copy: %s\n%s", all, out)
			}
		})
	}
}

// What no version of a source gets past is no reason to refuse.
func TestLoadsUntil(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ template, image, from string }{
		{"redis", "redis:8.2-alpine", "8.3"}, {"redis", "redis:8.12-alpine@sha256:abc", "8.13"}, {"redis", "redis:8", "9"}, {"redis", "redis", ""}, {"redis", "valkey/valkey-bundle:9-alpine", ""},
		{"valkey", "valkey/valkey-bundle:8-alpine", ""}, {"postgres", "ghcr.io/servera-build/servera-postgres:16-1.2.0", "17"}, {"postgres", "postgres:17", ""},
		{"postgres", "acme/postgres:9f3c2a1", ""}, {"mysql", "mysql:8.4", ""}, {"mysql", "mysql:5.7", "8"}, {"mariadb", "mariadb:10.11", ""}, {"mariadb", "mariadb:10.6", "11.6"},
		{"mariadb", "mariadb:10", ""}, {"mongo", "mongo:7.0", ""},
	} {
		if got := loadsUntilOf(tc.template, tc.image).from; got != tc.from {
			t.Errorf("%s: %q, want %q", tc.image, got, tc.from)
		}
	}
	// Nobody is sent to look for a version that is not there.
	for image, want := range map[string]string{"redis:8.2-alpine": "give cache a newer version in Servera", "redis:8.12-alpine": "update Servera, which has no newer Redis yet"} {
		if got := loadsUntilOf("redis", image).words("cache"); got[len(got)-1] != want {
			t.Errorf("%s: %q, want %q", image, got, want)
		}
	}
	for _, v := range catalog.Offered("redis") {
		if redisFormats[v] == "" {
			t.Errorf("the format of the files of Redis %s is not written down", v)
		}
	}
}

// A Redis of a newer series whose files have the format that the one here reads goes in.
func TestMoveScriptKnowsTheFormat(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		writes, here string
		goes         bool
	}{
		"the same format":  {"0017", "redis:8.12-alpine", true},
		"an older one":     {"0012", "redis:8.12-alpine", true},
		"a newer one":      {"0018", "redis:8.12-alpine", false},
		"it does not say":  {"", "redis:8.12-alpine", false},
		"nor does Servera": {"0012", "redis:8.0-alpine", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			m.ends = 1
			lines := "docker() { case \"$1 $*\" in \"ps \"*) echo c1 ;; *redis-server*) echo 'Redis server v=8.99.1' ;; *) echo '" + tc.writes + "' ;; esac; }\nformat_redis=x\n"
			lines += "fits cache shop-cache '' " + compose.ShellJoin(loadsUntilOf("redis", tc.here).words("cache")) + "\nswitching svm_s\nfinish\n"
			if out, err := moveBash(t, m.URL, lines).CombinedOutput(); (err == nil) != tc.goes || (m.asked > 0) != tc.goes {
				t.Errorf("%v: %s", err, out)
			}
		})
	}
}

// Apps that stop together take as long as one of them.
func TestMoveScriptStopsTogether(t *testing.T) {
	t.Parallel()
	m := newMoveTaker(t)
	cmd, started := startsBash(t, m.URL, "container() { :; }\nhalt web shop-web '' worker shop-stack worker\n")
	if out, _ := cmd.CombinedOutput(); !strings.HasPrefix(started(), "service scale -d shop-web=0\nservice scale -d shop-stack_worker=0\nstopping c1 c2\n") {
		t.Errorf("%q\n%s", started(), out)
	}
}

// Once the script started the apps it says so to the person and to Servera, which may still be away.
func TestMoveScriptSaysThatTheyRun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		away  int  // how often Servera does not take it
		stays bool // an app does not start
		says  string
		told  int
	}{
		"at once":              {0, false, "The apps run again. Press Move Back in Servera", 1},
		"after a while":        {3, false, "is told once it does", 1},
		"one does not start":   {0, true, "Not all of them could be started: look at c2 on Dokploy", 0},
		"it knows no such one": {-1, false, "Press Move Back", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			tries := 0
			m.answers = func(asked string) int {
				switch {
				case asked == "DELETE /switch":
					return http.StatusGone
				case asked == "POST /switch" && tc.away < 0:
					tries++
					return http.StatusGone
				case asked == "POST /switch" && tries < tc.away:
					tries++
					return http.StatusBadGateway
				}
				return 0
			}
			lines := strings.Replace(startsTools, "switching svm_s\n", "switching svm_s "+t.TempDir()+"/lock svm_back\n", 1)
			if tc.stays {
				lines = strings.Replace(lines, "    \"service scale\"", "    \"start c2\") return 1 ;;\n    \"service scale\"", 1)
			}
			cmd := moveBash(t, m.URL, lines+"exit 1\n")
			out, _ := cmd.CombinedOutput()
			if told := strings.Count(m.all(), "/switch Bearer svm_back"); told != tc.told || !strings.Contains(string(out), tc.says) || tc.away < 0 && tries != 1 {
				t.Errorf("told %d times, tried %d: %s", told, tries, out)
			}
		})
	}
}

// A Servera that stays away is given up after a while, whatever the script does then: the site is down. Not once
// all was sent, as it may have gone on.
func TestMoveScriptGivesUp(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		lines, started string
	}{
		"while it reads": {"apart command sleep 30\n", allStarted},
		"while it sends": {"begin svm_a db\nsleep() { command sleep \"$@\"; }\nprintf x >\"$tmp/x\"\nput() { send <\"$tmp/x\"; }\napart put\nend $?\n", allStarted},
		"all was sent":   {"last=1\nbegin svm_a db\nprintf x | send\nend 0\nfor i in 1 2 3 4; do command sleep 1; done\nexit 1\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMoveTaker(t)
			let := 0
			m.answers = func(asked string) int {
				if let++; tc.started == "" && asked != "GET /switch" && asked != "DELETE /switch" || let == 1 {
					return 0
				}
				return http.StatusBadGateway
			}
			cmd, started := startsBash(t, m.URL, tc.lines)
			cmd.Env = append(cmd.Env, "AWAY=1")
			begun := time.Now()
			out, _ := cmd.CombinedOutput()
			if took := time.Since(begun); took > 15*time.Second || started() != tc.started || strings.Contains(string(out), "Servera did not answer for") != (tc.started != "") {
				t.Errorf("after %s, started %q\n%s", took, started(), out)
			}
		})
	}
}
