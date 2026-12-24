package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

func TestPruneCPUSamples(t *testing.T) {
	cpuMu.Lock()
	orig := cpuSamples
	cpuSamples = map[string]cpuSample{
		"alive-1": {total: 100, system: 1000},
		"dead-1":  {total: 200, system: 2000},
		"dead-2":  {total: 300, system: 3000},
	}
	cpuMu.Unlock()
	t.Cleanup(func() {
		cpuMu.Lock()
		cpuSamples = orig
		cpuMu.Unlock()
	})

	pruneCPUSamples(map[string]bool{"alive-1": true})

	cpuMu.Lock()
	defer cpuMu.Unlock()
	if len(cpuSamples) != 1 {
		t.Fatalf("expected 1 sample after prune, got %d: %+v", len(cpuSamples), cpuSamples)
	}
	if _, ok := cpuSamples["alive-1"]; !ok {
		t.Fatalf("alive-1 was pruned")
	}
}

func TestRuntimeStatusParallelAndOneShot(t *testing.T) {
	const numContainers = 32
	const perCallDelay = 10 * time.Millisecond

	var oneShotSeen atomic.Int32
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			items := make([]map[string]any, numContainers)
			for i := 0; i < numContainers; i++ {
				items[i] = map[string]any{
					"Id":    fmt.Sprintf("cid-%02d", i),
					"Names": []string{fmt.Sprintf("/srv-app-%02d", i)},
					"State": "running",
					"Labels": map[string]string{
						LabelManaged:    "true",
						LabelKind:       "workload",
						LabelDeployment: "dep-1",
					},
				}
			}
			_ = json.NewEncoder(w).Encode(items)
		case strings.HasSuffix(r.URL.Path, "/stats"):
			if v := r.URL.Query().Get("one-shot"); v == "1" || v == "true" {
				oneShotSeen.Add(1)
			}
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(perCallDelay)
			inFlight.Add(-1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cpu_stats": map[string]any{
					"cpu_usage":        map[string]any{"total_usage": 1000},
					"system_cpu_usage": 10000,
					"online_cpus":      2,
				},
				"memory_stats": map[string]any{
					"usage": 64 << 20,
					"stats": map[string]any{"inactive_file": 4 << 20},
				},
				"networks": map[string]any{
					"eth0": map[string]any{"rx_bytes": 1234, "tx_bytes": 5678},
				},
			})
		case strings.HasSuffix(r.URL.Path, "/json"):
			time.Sleep(perCallDelay)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":           "cid",
				"RestartCount": 0,
				"State":        map[string]any{"Running": true, "StartedAt": time.Now().UTC().Format(time.RFC3339Nano)},
				"NetworkSettings": map[string]any{
					"Networks": map[string]any{
						"servera-env-test": map[string]any{"IPAddress": "10.200.0.5"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli, err := client.New(client.WithHost(srv.URL), client.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatalf("docker client: %v", err)
	}
	defer cli.Close()

	rt := NewRuntime(cli, nil, nil)
	start := time.Now()
	ws, err := rt.Status(context.Background())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(ws) != numContainers {
		t.Fatalf("got %d workloads, want %d", len(ws), numContainers)
	}
	if got := oneShotSeen.Load(); got != numContainers {
		t.Fatalf("expected one-shot=1 on all %d stats calls, got %d", numContainers, got)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected parallel stats collection, max in-flight was %d", maxInFlight.Load())
	}
	for _, w := range ws {
		if w.IP != "10.200.0.5" || w.MemoryBytes != 60<<20 || w.NetRxBytes != 1234 || w.NetTxBytes != 5678 {
			t.Fatalf("unexpected workload status: %+v", w)
		}
	}
	t.Logf("Status(%d containers, %v/call) completed in %v (max concurrent stats=%d; sequential baseline >= %v)",
		numContainers, perCallDelay, elapsed, maxInFlight.Load(), time.Duration(numContainers)*2*perCallDelay)
}

func TestSortDiskUse(t *testing.T) {
	vol := func(name string, size int64, labels map[string]string) volume.Volume {
		return volume.Volume{Name: name, Labels: labels, UsageData: &volume.UsageData{Size: size}}
	}
	own := func(name string) map[string]string {
		return map[string]string{"com.docker.compose.project": "servera", "com.docker.compose.volume": name}
	}
	var du client.DiskUsageResult
	du.Images.TotalSize = 100
	du.BuildCache.Items = []build.CacheRecord{{Size: 1}, {Size: 60, Shared: true}}
	du.Volumes.Items = []volume.Volume{
		vol("servera-vol-x", 1000, nil), // a service's: reported with its own size
		vol("servera_servera-buildkit", 40, own("servera-buildkit")),
		vol("servera_servera-db", 7, own("servera-db")),
		vol("somebody-else", 3, nil),
		vol("unknown", -1, nil), // Docker could not measure it
	}
	du.Containers.Items = []container.Summary{{Names: []string{"/srv-web"}, SizeRw: 9}, {Names: []string{"/srv-idle"}}}
	got := sortDiskUse(du)
	want := &protocol.DiskUse{Images: 100, BuildCache: 41, System: 7, OtherVolumes: 3, Containers: map[string]int64{"srv-web": 9}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// What is no workload is told on its own: a workload is in the other list.
func TestOtherContainers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/stats") {
			_, _ = w.Write([]byte(`{"memory_stats":{"usage":500}}`))
			return
		}
		_, _ = fmt.Fprintf(w, `[{"Id":"a","Names":["/servera-edge"],"State":"running"},{"Id":"b","Names":["/srv-web"],"State":"running","Labels":{%q:"workload"}}]`, LabelKind)
	}))
	defer srv.Close()
	cli, err := client.New(client.WithHost(srv.URL), client.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	got := NewRuntime(cli, nil, nil).OtherContainers(t.Context())
	if len(got) != 1 || got[0].Name != "servera-edge" || got[0].State != "running" || got[0].MemoryBytes != 500 {
		t.Errorf("got %+v, want only servera-edge", got)
	}
}
