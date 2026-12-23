package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/servera-build/servera/internal/model"
)

// requestImage sends the request of a cron job that is one (ADR 0115).
const requestImage = "curlimages/curl:8.24.0"

// requestCommand is the shell command that sends a cron job's request, with the service's variables in
// place of ${{KEY}}. It fails, and with it the run, on an answer of 400 or more.
func requestCommand(r *model.RequestConfig, env map[string]string) (string, error) {
	if r == nil {
		return "", errors.New("the cron job has no request")
	}
	var missing error
	fill := func(s string) string {
		return refRe.ReplaceAllStringFunc(s, func(ref string) string {
			m := refRe.FindStringSubmatch(ref)
			v, ok := env[m[2]]
			if m[1] != "" || !ok {
				missing = fmt.Errorf("the request uses %s, which is not a variable of this service: add one under Variables and write ${{NAME}}", ref)
			}
			return v
		})
	}
	timeout := r.TimeoutSeconds
	if timeout == 0 {
		timeout = 30
	}
	address, body := fill(r.URL), fill(r.Body)
	args := []string{"--request", firstNonEmpty(r.Method, "GET"), "--url", address,
		"--globoff", "--no-progress-meter", "--fail-with-body", "--user-agent", "Servera",
		// A redirect fails the run. Followed, it could take the headers to another host; ignored, a job
		// that does nothing would pass for one that works.
		"--location", "--max-redirs", "0",
		"--max-time", strconv.Itoa(timeout),
		"--write-out", `\nHTTP %{http_code} in %{time_total} s\n`}
	typed := false
	for _, h := range r.Headers {
		name, _, _ := strings.Cut(h, ":")
		typed = typed || strings.EqualFold(name, "Content-Type")
		args = append(args, "--header", fill(h))
	}
	if body != "" {
		if !typed {
			kind := "text/plain; charset=utf-8"
			if json.Valid([]byte(body)) {
				kind = "application/json"
			}
			args = append(args, "--header", "Content-Type: "+kind)
		}
		args = append(args, "--data-raw", body)
	}
	if r.Retries > 0 {
		args = append(args, "--retry", strconv.Itoa(r.Retries), "--retry-all-errors")
	}
	if missing != nil {
		return "", missing
	}
	if err := model.CheckRequestURL(address); err != nil {
		return "", err
	}
	for i, a := range args {
		args[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return "exec curl " + strings.Join(args, " "), nil
}
