package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/servera-build/servera/internal/model"
)

// requestImage sends the request of a cron job that is one (ADR 0118).
const requestImage = "curlimages/curl:8.24.0"

const (
	// requestRetryMax is how many seconds after the first try another may still be planned. The server that
	// is called says in Retry-After how long to wait, and every run that comes due meanwhile is skipped.
	// curl does not wait for a time beyond it, and it never cuts a try that is under way: that is --max-time.
	requestRetryMax = 600
	// requestCommandMax is how long the command may be: it is one argument of a shell, which Linux limits
	// to 128 KiB with the byte that ends it. The variables and the quoting can make it longer than what
	// the settings allow.
	requestCommandMax = 127 << 10
)

// brokenRefRe is a ${{ that no variable's name follows, as in ${{API-KEY}}: refRe leaves it as it is written.
var brokenRefRe = regexp.MustCompile(`\$\{\{[^{}\r\n]{0,40}\}{0,2}`)

// sendsRequest says whether a deployment's runs send its request: a directory deployed over it runs instead.
func (d Deployment) sendsRequest() bool {
	return d.Config.Source.Type == model.SourceHTTP && d.Source.Upload == ""
}

// requestCommand is the shell command that sends a cron job's request, with the service's variables in
// place of ${{KEY}}. It fails, and with it the run, on an answer of 400 or more.
func requestCommand(r *model.RequestConfig, env map[string]string) (string, error) {
	if r == nil {
		return "", errors.New("the cron job has no request")
	}
	var wrong error
	refuse := func(format string, a ...any) {
		if wrong == nil {
			wrong = fmt.Errorf(format, a...)
		}
	}
	fill := func(s string) string {
		if ref := brokenRefRe.FindString(refRe.ReplaceAllString(s, " ")); ref != "" {
			refuse("the request uses %s, which is not the name of a variable: write ${{NAME}}, with letters, digits and _", ref)
		}
		return refRe.ReplaceAllStringFunc(s, func(ref string) string {
			m := refRe.FindStringSubmatch(ref)
			v, ok := env[m[2]]
			if m[1] != "" || !ok {
				refuse("the request uses %s, which is not a variable of this service: add one under Variables and write ${{NAME}}", ref)
			}
			return v
		})
	}
	timeout := r.TimeoutSeconds
	if timeout == 0 {
		timeout = 30
	}
	method, address, body := firstNonEmpty(r.Method, "GET"), fill(r.URL), fill(r.Body)
	args := []string{"--request", method, "--url", address,
		"--globoff", "--no-progress-meter", "--fail-with-body", "--user-agent", "Servera",
		// A redirect fails the run. Followed, it could take the headers to another host; ignored, a job
		// that does nothing would pass for one that works.
		"--location", "--max-redirs", "0",
		"--max-time", strconv.Itoa(timeout),
		"--write-out", `\nHTTP %{http_code} in %{time_total} s\n`}
	typed := false
	for _, h := range r.Headers {
		name, _, _ := strings.Cut(h, ":")
		// What is said here names the header and the variable, never what the variable holds.
		for _, ref := range refRe.FindAllStringSubmatch(h, -1) {
			if ref[1] == "" && strings.ContainsAny(env[ref[2]], "\r\n\x00") {
				refuse("the header %s uses %s, which has a line break in it: a header is one line", name, ref[0])
			}
		}
		h = fill(h)
		sent, value, _ := strings.Cut(h, ":")
		switch {
		case model.IsRequestHeader(h):
		case strings.TrimSpace(value) == "":
			refuse("the header %s is empty once its variables are filled in", name)
		default:
			refuse("the header %s has no valid name once its variables are filled in", name)
		}
		typed = typed || strings.EqualFold(sent, "Content-Type")
		args = append(args, "--header", h)
	}
	switch {
	case body != "":
		if !typed {
			kind := "text/plain; charset=utf-8"
			if json.Valid([]byte(body)) {
				kind = "application/json"
			}
			args = append(args, "--header", "Content-Type: "+kind)
		}
		args = append(args, "--data-raw", body)
	case slices.Contains([]string{"POST", "PUT", "PATCH"}, method):
		// An empty body, so that it says Content-Length: 0: some servers answer 411 without. curl calls
		// that a form, unless told to send no Content-Type.
		if !typed {
			args = append(args, "--header", "Content-Type:")
		}
		args = append(args, "--data-raw", "")
	}
	if r.Retries > 0 {
		args = append(args, "--retry", strconv.Itoa(r.Retries), "--retry-all-errors", "--retry-max-time", strconv.Itoa(requestRetryMax))
	}
	if wrong != nil {
		return "", wrong
	}
	if err := model.CheckRequestURL(address); err != nil {
		return "", wrongURL(r.URL, env, err)
	}
	for i, a := range args {
		args[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	command := "exec curl " + strings.Join(args, " ")
	if len(command) > requestCommandMax {
		return "", fmt.Errorf("the request is too long once its variables are filled in: %d KiB, and at most %d KiB can be sent (each ' in it counts as four characters)",
			(len(command)+1023)>>10, requestCommandMax>>10)
	}
	return command, nil
}

// wrongURL says what is wrong with a URL once its variables are filled in: which of them it uses, never
// what they hold.
func wrongURL(raw string, env map[string]string, err error) error {
	var used, spaced []string
	for _, ref := range refRe.FindAllStringSubmatch(raw, -1) {
		if !slices.Contains(used, ref[0]) {
			used = append(used, ref[0])
			if strings.ContainsFunc(env[ref[2]], unicode.IsSpace) {
				spaced = append(spaced, ref[0])
			}
		}
	}
	switch {
	case len(spaced) > 0:
		return fmt.Errorf("the request uses %s in its URL, with a space or a line break in the value: a URL has none", strings.Join(spaced, " and "))
	case len(used) > 0:
		return fmt.Errorf("the request uses %s in its URL, which is no http:// or https:// address once filled in", strings.Join(used, " and "))
	}
	return err
}

// requestEndRe are the lines curl ends with: the status that --write-out has it say, or why it failed.
var requestEndRe = regexp.MustCompile(`^(?:(HTTP \d{3} in [\d.]+ s)|curl: \(\d+\) .*)$`)

// answerLog is what a deployment's log keeps of one run of a request: as much as the run's own record,
// and how it ended. An answer can be of any size, and the log would have it again with every run.
type answerLog struct {
	mu          sync.Mutex
	left        int  // bytes it still takes; 0 once something was left out
	told        bool // that it left something out
	why, status []LogLine
}

// keep is what of these lines goes to the log.
func (a *answerLog) keep(lines []LogLine) []LogLine {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []LogLine
	for _, l := range lines {
		if len(l.Line) < a.left {
			a.left -= len(l.Line) + 1
			out = append(out, l)
			continue
		}
		if m := requestEndRe.FindStringSubmatch(l.Line); m != nil { // the last of each is the run's end
			if m[1] != "" {
				a.status = []LogLine{l}
			} else {
				a.why = []LogLine{l}
			}
			a.left = 0
			continue
		}
		if a.left > 0 { // an answer is often one long line
			first := l
			first.Line = strings.ToValidUTF8(l.Line[:a.left], "")
			out = append(out, first)
			a.left = 0
		}
		if !a.told {
			a.told = true
			l.Line = fmt.Sprintf("The rest of the answer is left out: the log keeps %d KiB of each run", cronOutputMax>>10)
			out = append(out, l)
		}
	}
	return out
}

// end is how the run ended, when that came after what is kept.
func (a *answerLog) end() []LogLine {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Concat(a.why, a.status)
}
