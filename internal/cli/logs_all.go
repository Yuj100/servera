package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/servera-build/servera/internal/cli/tui"
)

// allServiceLogs prints the logs of every service of the environment together, oldest first,
// each line with its service; streaming, it follows them all until ctx ends.
func allServiceLogs(ctx context.Context, tg *target, svcs []CanvasService, n int, stream, widen bool, match func(LogLine) bool, asJSON bool) error {
	width := 0
	for _, s := range svcs {
		width = max(width, len(s.Service.Name))
	}
	type tagged struct {
		LogLine
		service string
		begun   time.Time // when the message it is part of began
	}
	tail := n
	if widen {
		tail = 5000 // filter a larger window, then cut to n
	}
	var mu sync.Mutex
	var all []tagged
	seen := map[string]time.Time{} // per service, the newest line already fetched
	var wg sync.WaitGroup
	for _, s := range svcs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res struct {
				Lines []LogLine `json:"lines"`
			}
			if tg.client.Do(ctx, http.MethodGet, "/services/"+s.Service.ID+"/logs"+q("environment", tg.env.ID, "follow", "false", "tail", strconv.Itoa(tail)), nil, &res) != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			var before tagged
			for _, l := range res.Lines {
				t := tagged{l, s.Service.Name, l.TS}
				if tui.Continued(l.Line) && l.TS.Sub(before.TS) < time.Second {
					t.begun = before.begun
				}
				before = t
				if l.TS.After(seen[s.Service.ID]) {
					seen[s.Service.ID] = l.TS
				}
				if match(l) {
					all = append(all, t)
				}
			}
		}()
	}
	wg.Wait()
	// By message, not by line: a stack trace stays whole when another service wrote in between.
	sort.SliceStable(all, func(i, j int) bool { return all[i].begun.Before(all[j].begun) })
	if len(all) > n {
		all = all[len(all)-n:]
	}
	for _, l := range all {
		printServiceLog(l.LogLine, l.service, width, asJSON)
	}
	if !stream {
		return nil
	}
	// From here on, what each service prints as it prints it.
	for _, s := range svcs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = tg.client.Stream(ctx, "/services/"+s.Service.ID+"/logs"+q("environment", tg.env.ID, "tail", "1"), func(ev string, data []byte) bool {
				if ev == "logs" {
					var ls []LogLine
					if json.Unmarshal(data, &ls) == nil {
						mu.Lock()
						for _, l := range ls {
							if !l.TS.After(seen[s.Service.ID]) {
								continue // printed from the history already
							}
							seen[s.Service.ID] = l.TS
							if match(l) {
								printServiceLog(l, s.Service.Name, width, asJSON)
							}
						}
						mu.Unlock()
					}
				}
				return ev != "error"
			})
		}()
	}
	wg.Wait()
	return nil
}
