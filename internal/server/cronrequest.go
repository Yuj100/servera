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

	"github.com/servera-build/servera/internal/model"
)

// requestImage sends the request of a cron job that is one (ADR 0116).
const requestImage = "curlimages/curl:8.24.0"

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
		args = append(args, "--retry", strconv.Itoa(r.Retries), "--retry-all-errors")
	}
	if wrong != nil {
		return "", wrong
	}
	if err := model.CheckRequestURL(address); err != nil {
		return "", err
	}
	for i, a := range args {
		args[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return "exec curl " + strings.Join(args, " "), nil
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
