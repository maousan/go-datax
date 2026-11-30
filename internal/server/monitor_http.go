package server

import (
	"net/http"

	"github.com/longkeyy/go-datax/internal/monitor"
)

type monitorResponse struct {
	monitor.Snapshot
	Worker WorkerMetricsSnapshot `json:"worker"`
}

// handleMonitor 返回 etl-server 与 etl-worker 的进程指标快照。
func (s *Server) handleMonitor(w http.ResponseWriter, r *http.Request) {
	response := monitorResponse{Snapshot: s.monitor.Snapshot()}
	if s.workerMetrics != nil {
		response.Worker = s.workerMetrics.Snapshot()
	}
	writeJSON(w, http.StatusOK, response)
}
