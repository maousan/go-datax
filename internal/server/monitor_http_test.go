package server

import (
	"encoding/json"
	"net/http"
	"runtime"
	"testing"
)

func TestMonitorEndpoint(t *testing.T) {
	_, handler := newTestServer(t, map[string]string{
		"index.html": "<html><body>app-shell</body></html>",
	}, testAuthConfig(t))
	token := loginToken(t, handler, "admin", "secret")

	rec := authedJSONRequest(t, handler, http.MethodGet, "/api/v1/monitor", token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("monitor status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var snapshot struct {
		IntervalSeconds  int               `json:"intervalSeconds"`
		RetentionSeconds int               `json:"retentionSeconds"`
		GoVersion        string            `json:"goVersion"`
		Current          json.RawMessage   `json:"current"`
		Samples          []json.RawMessage `json:"samples"`
		Worker           struct {
			Available bool              `json:"available"`
			Error     string            `json:"error"`
			Current   json.RawMessage   `json:"current"`
			Samples   []json.RawMessage `json:"samples"`
		} `json:"worker"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("monitor response is not JSON: %v", err)
	}
	if snapshot.IntervalSeconds <= 0 || snapshot.RetentionSeconds < snapshot.IntervalSeconds {
		t.Fatalf("interval/retention = %d/%d", snapshot.IntervalSeconds, snapshot.RetentionSeconds)
	}
	if snapshot.GoVersion == "" {
		t.Fatal("goVersion is empty")
	}
	if len(snapshot.Current) == 0 {
		t.Fatal("current sample is missing")
	}
	if len(snapshot.Samples) == 0 {
		t.Fatal("samples are empty")
	}

	var current struct {
		Cores      int `json:"cores"`
		Goroutines int `json:"goroutines"`
		States     struct {
			Running int `json:"running"`
		} `json:"states"`
	}
	if err := json.Unmarshal(snapshot.Current, &current); err != nil {
		t.Fatalf("decode current sample: %v", err)
	}
	if current.Cores != runtime.NumCPU() {
		t.Fatalf("cores = %d, want %d", current.Cores, runtime.NumCPU())
	}
	if current.Goroutines <= 0 {
		t.Fatalf("goroutines = %d", current.Goroutines)
	}
	if snapshot.Worker.Available || snapshot.Worker.Error == "" || len(snapshot.Worker.Current) != 0 {
		t.Fatalf("worker should be unavailable: %+v", snapshot.Worker)
	}

	unauthorized := authedJSONRequest(t, handler, http.MethodGet, "/api/v1/monitor", "", nil)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated monitor status = %d, want 401", unauthorized.Code)
	}
}

func TestMonitorIncludesWorkerMetrics(t *testing.T) {
	_, handler, _ := newPipelineTestServer(t)
	token := loginToken(t, handler, "admin", "secret")
	rec := authedJSONRequest(t, handler, http.MethodGet, "/api/v1/monitor", token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("monitor status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var snapshot struct {
		Worker struct {
			Available        bool   `json:"available"`
			Error            string `json:"error"`
			IntervalSeconds  int    `json:"intervalSeconds"`
			RetentionSeconds int    `json:"retentionSeconds"`
			GoVersion        string `json:"goVersion"`
			Current          struct {
				Cores      int `json:"cores"`
				Goroutines int `json:"goroutines"`
			} `json:"current"`
			Samples []json.RawMessage `json:"samples"`
		} `json:"worker"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	w := snapshot.Worker
	if !w.Available || w.Error != "" || w.GoVersion == "" || w.IntervalSeconds <= 0 ||
		w.RetentionSeconds < w.IntervalSeconds || w.Current.Cores <= 0 || w.Current.Goroutines <= 0 ||
		len(w.Samples) == 0 {
		t.Fatalf("worker metrics = %+v", w)
	}
}
