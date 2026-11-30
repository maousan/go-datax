package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/longkeyy/go-datax/internal/monitor"
	"github.com/longkeyy/go-datax/internal/worker"
)

func TestWorkerMetricsMonitorRetentionDegradationAndRecovery(t *testing.T) {
	var (
		mu         sync.Mutex
		down       bool
		goroutines int
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if down {
			http.Error(w, "worker down", http.StatusServiceUnavailable)
			return
		}
		goroutines++
		_ = json.NewEncoder(w).Encode(worker.Metrics{
			Sample: monitor.Sample{
				Time:       time.Now(),
				Cores:      4,
				Goroutines: goroutines,
				HeapAlloc:  uint64(goroutines * 1024),
			},
			GoVersion:     "go1.26",
			UptimeSeconds: 120,
		})
	}))
	defer ts.Close()

	supervisor := &workerSupervisor{client: worker.NewClient(ts.URL, "token")}
	server := &Server{worker: supervisor}
	probe := newWorkerMetricsMonitor(server)
	probe.maxItems = 2

	for i := 0; i < 3; i++ {
		probe.CollectNow()
	}
	snapshot := probe.Snapshot()
	if !snapshot.Available || snapshot.Error != "" || len(snapshot.Samples) != 2 {
		t.Fatalf("available snapshot = %+v", snapshot)
	}
	if snapshot.Samples[0].Goroutines != 2 || snapshot.Samples[1].Goroutines != 3 ||
		snapshot.Current == nil || snapshot.Current.Goroutines != 3 {
		t.Fatalf("retained samples = %+v current=%+v", snapshot.Samples, snapshot.Current)
	}
	if snapshot.GoVersion != "go1.26" || snapshot.UptimeSeconds != 120 {
		t.Fatalf("worker identity = %+v", snapshot)
	}

	mu.Lock()
	down = true
	mu.Unlock()
	probe.CollectNow()
	snapshot = probe.Snapshot()
	if snapshot.Available || snapshot.Error == "" || snapshot.Current != nil || len(snapshot.Samples) != 2 {
		t.Fatalf("degraded snapshot = %+v", snapshot)
	}

	mu.Lock()
	down = false
	mu.Unlock()
	probe.CollectNow()
	snapshot = probe.Snapshot()
	if !snapshot.Available || snapshot.Error != "" || snapshot.Current == nil ||
		snapshot.Current.Goroutines != 4 || len(snapshot.Samples) != 2 {
		t.Fatalf("recovered snapshot = %+v", snapshot)
	}
}
