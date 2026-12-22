package agent

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// The file with a day's requests per service and minute. It holds counts, no request: no address, no
// path and nobody's IP.

// keptCounts are one service's.
type keptCounts struct {
	Service     string                      `json:"service"`
	Environment string                      `json:"environment"`
	Last        int64                       `json:"last,omitempty"` // Unix seconds
	Minutes     []protocol.HTTPMetricBucket `json:"minutes,omitempty"`
}

// lastKept is how long it is remembered when a service nobody opens any more was last asked for.
const lastKept = 30 * 24 * time.Hour

// keepCounts reads what an earlier run of the agent counted, and names the file saveCounts writes.
func (a *AccessLog) keepCounts(file string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.file = file
	kept, err := readCounts(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		a.log.Warn("the requests counted before could not be read", "err", err)
	}
	a.last = map[accessTarget]int64{}
	oldest := time.Now().Add(-accessMetricsWindow)
	for _, k := range kept {
		t := accessTarget{k.Service, k.Environment}
		if k.Last > time.Now().Add(-lastKept).Unix() {
			a.last[t] = k.Last
		}
		for _, b := range k.Minutes {
			if b.Minute.Before(oldest) || len(b.Histogram) != len(protocol.HTTPLatencyBoundsMS)+1 {
				continue
			}
			if a.buckets[t] == nil {
				a.buckets[t] = map[int64]*protocol.HTTPMetricBucket{}
			}
			a.buckets[t][b.Minute.Unix()] = &b
		}
	}
}

func readCounts(file string) ([]keptCounts, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	var kept []keptCounts
	if err := json.NewDecoder(z).Decode(&kept); err != nil {
		return nil, err
	}
	return kept, nil
}

// saveCounts writes the counts to the file.
func (a *AccessLog) saveCounts() {
	a.save.Lock()
	defer a.save.Unlock()
	a.mu.Lock()
	file := a.file
	kept := make([]keptCounts, 0, len(a.last))
	for t, last := range a.last {
		k := keptCounts{Service: t.service, Environment: t.env, Last: last}
		for _, b := range a.buckets[t] {
			c := *b
			c.Histogram = append([]int(nil), b.Histogram...)
			k.Minutes = append(k.Minutes, c)
		}
		kept = append(kept, k)
	}
	a.mu.Unlock()
	if file == "" {
		return
	}
	if err := writeCounts(file, kept); err != nil {
		a.log.Warn("the counted requests could not be written", "err", err)
	}
}

func writeCounts(file string, kept []keptCounts) error {
	tmp := file + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(f)
	if err := errors.Join(json.NewEncoder(z).Encode(kept), z.Close(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
