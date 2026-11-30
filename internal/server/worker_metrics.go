package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/longkeyy/go-datax/internal/monitor"
	"github.com/longkeyy/go-datax/internal/worker"
)

var errWorkerMetricsUnavailable = errors.New("etl-worker 不可用")

// WorkerMetricsSnapshot is the aggregated worker process view returned by the
// monitor API.
type WorkerMetricsSnapshot struct {
	Available        bool             `json:"available"`
	Error            string           `json:"error,omitempty"`
	IntervalSeconds  int              `json:"intervalSeconds"`
	RetentionSeconds int              `json:"retentionSeconds"`
	StartedAt        time.Time        `json:"startedAt"`
	UptimeSeconds    int64            `json:"uptimeSeconds"`
	GoVersion        string           `json:"goVersion"`
	Current          *monitor.Sample  `json:"current,omitempty"`
	Samples          []monitor.Sample `json:"samples"`
}

// workerMetricsMonitor samples etl-worker on the same cadence as the local
// process monitor and keeps the same bounded retention window.
type workerMetricsMonitor struct {
	server    *Server
	interval  time.Duration
	retention time.Duration
	maxItems  int
	startedAt time.Time

	mu        sync.Mutex
	collectMu sync.Mutex
	samples   []monitor.Sample
	current   *monitor.Sample
	available bool
	lastError string
	goVersion string
	uptime    int64

	stopCh chan struct{}
}

func newWorkerMetricsMonitor(server *Server) *workerMetricsMonitor {
	interval := monitor.DefaultInterval
	retention := monitor.DefaultRetention
	if server.monitor != nil {
		interval, retention = server.monitor.Settings()
	}
	maxItems := int(retention / interval)
	if maxItems < 2 {
		maxItems = 2
	}
	return &workerMetricsMonitor{
		server:    server,
		interval:  interval,
		retention: retention,
		maxItems:  maxItems,
		startedAt: time.Now(),
		stopCh:    make(chan struct{}),
	}
}

func (m *workerMetricsMonitor) Start() {
	m.CollectNow()
	go func() {
		ticker := time.NewTicker(m.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				m.CollectNow()
			case <-m.stopCh:
				return
			}
		}
	}()
}

func (m *workerMetricsMonitor) Stop() {
	select {
	case <-m.stopCh:
		return
	default:
		close(m.stopCh)
	}
}

// CollectNow fetches one worker sample; failures leave the last history intact
// but mark the worker unavailable.
func (m *workerMetricsMonitor) CollectNow() {
	m.collectMu.Lock()
	defer m.collectMu.Unlock()

	var metricsErr error
	var metrics worker.Metrics
	if m.server.worker == nil {
		metricsErr = errWorkerMetricsUnavailable
	} else {
		timeout := m.interval
		if timeout > 5*time.Second {
			timeout = 5 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		metrics, metricsErr = m.server.worker.Metrics(ctx)
		cancel()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if metricsErr != nil {
		m.available = false
		m.lastError = metricsErr.Error()
		m.current = nil
		return
	}
	sample := metrics.Sample
	if sample.Time.IsZero() {
		sample.Time = time.Now()
	}
	if sample.Cores == 0 {
		sample.Cores = 1
	}
	m.samples = append(m.samples, sample)
	if len(m.samples) > m.maxItems {
		trimmed := make([]monitor.Sample, m.maxItems)
		copy(trimmed, m.samples[len(m.samples)-m.maxItems:])
		m.samples = trimmed
	}
	m.current = &sample
	m.available = true
	m.lastError = ""
	m.goVersion = metrics.GoVersion
	m.uptime = metrics.UptimeSeconds
}

func (m *workerMetricsMonitor) Snapshot() WorkerMetricsSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	samples := make([]monitor.Sample, len(m.samples))
	copy(samples, m.samples)
	var current *monitor.Sample
	if m.current != nil {
		value := *m.current
		current = &value
	}
	return WorkerMetricsSnapshot{
		Available:        m.available,
		Error:            m.lastError,
		IntervalSeconds:  int(m.interval / time.Second),
		RetentionSeconds: int(m.retention / time.Second),
		StartedAt:        m.startedAt,
		UptimeSeconds:    m.uptime,
		GoVersion:        m.goVersion,
		Current:          current,
		Samples:          samples,
	}
}
