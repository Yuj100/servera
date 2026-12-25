package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

// A builder that Docker left stopped when the server came up is started for the next build (issue 255).
func TestAStoppedBuilderIsStarted(t *testing.T) {
	was, wasWait := buildkitPause, buildkitWait
	t.Cleanup(func() { buildkitPause, buildkitWait = was, wasWait })
	buildkitPause, buildkitWait = time.Millisecond, 100*time.Millisecond
	for name, tc := range map[string]struct {
		state  string // of the container, empty without one
		fails  int    // how often it does not start
		quiet  int    // how often it does not answer then
		starts int
		want   string // the error
	}{
		"it runs":                   {`{"Status":"running","Running":true}`, 0, 0, 0, ""},
		"there is none":             {"", 0, 0, 0, ""},
		"it stopped":                {`{"Status":"exited","ExitCode":128}`, 0, 0, 1, ""},
		"it was never started":      {`{"Status":"created"}`, 0, 0, 1, ""},
		"it starts at the third":    {`{"Status":"exited","ExitCode":128}`, 2, 0, 3, ""},
		"it takes a while":          {`{"Status":"exited"}`, 0, 5, 1, ""},
		"it does not start":         {`{"Status":"exited"}`, 1000, 0, buildkitTries, "does not start on this server: Error response from daemon: device or resource busy"},
		"it starts and says nought": {`{"Status":"exited"}`, 0, 1 << 30, 1, "was started and does not answer: no answer"},
	} {
		t.Run(name, func(t *testing.T) {
			starts := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/containers/servera-buildkit/json") && tc.state != "":
					_, _ = io.WriteString(w, `{"Id":"x","State":`+tc.state+`}`)
				case strings.HasSuffix(r.URL.Path, "/containers/servera-buildkit/start"):
					if starts++; starts <= tc.fails {
						w.WriteHeader(http.StatusInternalServerError)
						_, _ = io.WriteString(w, `{"message":"device or resource busy"}`)
						return
					}
					w.WriteHeader(http.StatusNoContent)
				default:
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, `{"message":"no such container"}`)
				}
			}))
			defer srv.Close()
			docker, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithAPIVersion("1.44"))
			if err != nil {
				t.Fatal(err)
			}
			said, asked := "", 0
			err = (&Builder{Docker: docker}).wakeBuildKit(t.Context(), func(context.Context) error {
				if asked++; asked <= tc.quiet {
					return errors.New("no answer")
				}
				return nil
			}, func(_, line string) { said += line })
			if starts != tc.starts || (said != "") != (tc.starts > 0) || (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("started %d times, said %q: %v", starts, said, err)
			}
		})
	}
}
