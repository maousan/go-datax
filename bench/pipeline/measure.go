package main

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"time"

	"github.com/longkeyy/go-datax/internal/store"
)

const benchRunTimeout = 15 * time.Minute

func rssSampleInterval() time.Duration {
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		return 10 * time.Millisecond
	}
	// The ps fallback forks a process per sample; keep the overhead bounded.
	return 100 * time.Millisecond
}

type runMeasurement struct {
	RunID              int64   `json:"runId"`
	Status             string  `json:"status"`
	WallSeconds        float64 `json:"wallSeconds"`
	RunSeconds         float64 `json:"runSeconds"`
	ReadRecords        int64   `json:"readRecords"`
	WriteRecords       int64   `json:"writeRecords"`
	ReadBytes          int64   `json:"readBytes"`
	RowsPerSecond      float64 `json:"rowsPerSecond"`
	WorkerCPUSeconds   float64 `json:"workerCpuSeconds"`
	ServerCPUSeconds   float64 `json:"serverCpuSeconds"`
	PeakWorkerRSSBytes uint64  `json:"peakWorkerRssBytes"`
	PeakServerRSSBytes uint64  `json:"peakServerRssBytes"`
	CPUAvailable       bool    `json:"cpuAvailable"`
	Error              string  `json:"error,omitempty"`
}

type recoveryResult struct {
	Status            string  `json:"status"`
	FailureStatus     string  `json:"failureStatus,omitempty"`
	FailureRunSeconds float64 `json:"failureRunSeconds,omitempty"`
	SuccessRunSeconds float64 `json:"successRunSeconds,omitempty"`
	RecoverySeconds   float64 `json:"recoverySeconds,omitempty"`
	RecoveryOverhead  float64 `json:"recoveryOverheadSeconds,omitempty"`
	FailureError      string  `json:"failureError,omitempty"`
	GapReason         string  `json:"gapReason,omitempty"`
}

type scenarioSummary struct {
	MedianWallSeconds      float64 `json:"medianWallSeconds"`
	MedianRowsPerSecond    float64 `json:"medianRowsPerSecond"`
	MedianRunSeconds       float64 `json:"medianRunSeconds"`
	PeakWorkerRSSBytes     uint64  `json:"peakWorkerRssBytes"`
	PeakServerRSSBytes     uint64  `json:"peakServerRssBytes"`
	PeakCombinedRSSBytes   uint64  `json:"peakCombinedRssBytes"`
	MedianWorkerCPUSeconds float64 `json:"medianWorkerCpuSeconds"`
	MedianWorkerCPUPercent float64 `json:"medianWorkerCpuPercent"`
	CPUAvailable           bool    `json:"cpuAvailable"`
}

type targetCheck struct {
	Name   string `json:"name"`
	Target string `json:"target"`
	Actual string `json:"actual"`
	Status string `json:"status"`
}

type scenarioResult struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Status        string           `json:"status"`
	SkipReason    string           `json:"skipReason,omitempty"`
	FailureReason string           `json:"failureReason,omitempty"`
	Rows          int64            `json:"rows"`
	Transforms    int              `json:"transforms"`
	Target        targetSpec       `json:"target"`
	ReferenceID   string           `json:"referenceId,omitempty"`
	Warmup        []runMeasurement `json:"warmup,omitempty"`
	Runs          []runMeasurement `json:"runs,omitempty"`
	Summary       scenarioSummary  `json:"summary"`
	Recovery      *recoveryResult  `json:"recovery,omitempty"`
	Checks        []targetCheck    `json:"checks,omitempty"`
}

func (h *harness) measureScenario(s *scenario, warmups, runs int, withRecovery bool) *scenarioResult {
	result := &scenarioResult{
		ID:          s.ID,
		Name:        s.Name,
		Rows:        s.Rows,
		Transforms:  s.Transforms,
		Target:      s.Target,
		ReferenceID: s.ReferenceID,
		Status:      "measured",
	}
	if s.SkipReason != "" {
		result.Status = "skipped"
		result.SkipReason = s.SkipReason
		return result
	}

	for i := 0; i < warmups; i++ {
		measurement, err := h.measureRun(s)
		if err != nil {
			result.Status = "failed"
			result.FailureReason = fmt.Sprintf("warm-up %d: %v", i+1, err)
			return result
		}
		result.Warmup = append(result.Warmup, measurement)
	}
	for i := 0; i < runs; i++ {
		measurement, err := h.measureRun(s)
		if err != nil {
			result.Status = "failed"
			result.FailureReason = fmt.Sprintf("run %d: %v", i+1, err)
			return result
		}
		result.Runs = append(result.Runs, measurement)
	}
	if len(result.Runs) == 0 {
		result.Status = "failed"
		result.FailureReason = "no measured runs"
		return result
	}
	result.Summary = summarize(result.Runs)
	if withRecovery && s.Recovery {
		result.Recovery = h.measureRecovery(s)
	}
	return result
}

func (h *harness) measureRun(s *scenario) (runMeasurement, error) {
	workerBefore, err := readProcessStats(h.worker.pid)
	if err != nil {
		return runMeasurement{}, fmt.Errorf("read worker stats: %w", err)
	}
	serverBefore, err := readProcessStats(os.Getpid())
	if err != nil {
		return runMeasurement{}, fmt.Errorf("read server stats: %w", err)
	}
	serverPID := os.Getpid()
	interval := rssSampleInterval()
	workerRSS := startRSSSampler(h.worker.pid, interval)
	serverRSS := startRSSSampler(serverPID, interval)

	started := time.Now()
	run, err := h.api.startPipelineWithRetry(s.PipelineID)
	if err != nil {
		workerRSS.stopAndPeak()
		serverRSS.stopAndPeak()
		return runMeasurement{}, err
	}
	run, err = h.api.waitPipelineRun(run.ID, benchRunTimeout)
	wall := time.Since(started)
	peakWorker := workerRSS.stopAndPeak()
	peakServer := serverRSS.stopAndPeak()
	if err != nil {
		return runMeasurement{}, err
	}

	workerAfter, err := readProcessStats(h.worker.pid)
	if err != nil {
		return runMeasurement{}, fmt.Errorf("read worker stats: %w", err)
	}
	serverAfter, err := readProcessStats(serverPID)
	if err != nil {
		return runMeasurement{}, fmt.Errorf("read server stats: %w", err)
	}

	measurement := runMeasurement{
		RunID:              run.ID,
		Status:             run.Status,
		WallSeconds:        wall.Seconds(),
		ReadRecords:        run.ReadRecords,
		WriteRecords:       run.WriteRecords,
		ReadBytes:          run.ReadBytes,
		RowsPerSecond:      float64(run.WriteRecords) / wall.Seconds(),
		WorkerCPUSeconds:   nonNegative(workerAfter.CPUSeconds - workerBefore.CPUSeconds),
		ServerCPUSeconds:   nonNegative(serverAfter.CPUSeconds - serverBefore.CPUSeconds),
		PeakWorkerRSSBytes: peakWorker,
		PeakServerRSSBytes: peakServer,
		CPUAvailable:       workerBefore.CPUAvailable && workerAfter.CPUAvailable,
	}
	if startedAt, startErr := time.Parse(time.RFC3339, run.StartedAt); startErr == nil && run.FinishedAt != nil {
		if finishedAt, finishErr := time.Parse(time.RFC3339, *run.FinishedAt); finishErr == nil {
			measurement.RunSeconds = finishedAt.Sub(startedAt).Seconds()
		}
	}
	if run.Status != store.PipelineRunStatusSucceeded {
		measurement.Error = run.ErrorSummary
		return measurement, fmt.Errorf("run %d finished with status %s: %s", run.ID, run.Status, run.ErrorSummary)
	}
	if s.Verify != nil {
		if count, verifyErr := s.Verify(); verifyErr != nil {
			measurement.Error = verifyErr.Error()
			return measurement, fmt.Errorf("verify target: %w", verifyErr)
		} else if count != s.Rows {
			measurement.Error = fmt.Sprintf("target row count = %d, want %d", count, s.Rows)
			return measurement, fmt.Errorf("%s", measurement.Error)
		}
	}
	return measurement, nil
}

func (h *harness) measureRecovery(s *scenario) *recoveryResult {
	result := &recoveryResult{Status: "gap"}
	if s.Disable == nil || s.Enable == nil {
		result.GapReason = "scenario has no source-disable hook"
		return result
	}
	restored := false
	defer func() {
		if !restored {
			_ = s.Enable()
		}
	}()

	if err := s.Disable(); err != nil {
		result.GapReason = "disable source: " + err.Error()
		return result
	}
	failure, failureSeconds, err := h.startAndWait(s.PipelineID)
	if err != nil {
		_ = s.Enable()
		restored = true
		result.GapReason = "failed run did not complete: " + err.Error()
		return result
	}
	if failure.Status != store.PipelineRunStatusFailed {
		_ = s.Enable()
		restored = true
		result.FailureStatus = failure.Status
		result.GapReason = "source-disable run did not fail"
		return result
	}

	observed := time.Now()
	if err := s.Enable(); err != nil {
		result.GapReason = "restore source: " + err.Error()
		return result
	}
	restored = true

	success, successSeconds, err := h.startAndWait(s.PipelineID)
	recoverySeconds := time.Since(observed).Seconds()
	if err != nil {
		result.GapReason = "rerun did not complete: " + err.Error()
		return result
	}
	if success.Status != store.PipelineRunStatusSucceeded {
		result.FailureStatus = failure.Status
		result.FailureError = failure.ErrorSummary
		result.GapReason = "rerun status " + success.Status + ": " + success.ErrorSummary
		return result
	}
	if s.Verify != nil {
		if _, err := s.Verify(); err != nil {
			result.GapReason = "rerun verify: " + err.Error()
			return result
		}
	}

	result.Status = "measured"
	result.FailureStatus = failure.Status
	result.FailureRunSeconds = failureSeconds
	result.SuccessRunSeconds = successSeconds
	result.RecoverySeconds = recoverySeconds
	result.RecoveryOverhead = recoverySeconds - successSeconds
	if result.RecoveryOverhead < 0 {
		result.RecoveryOverhead = 0
	}
	result.FailureError = failure.ErrorSummary
	return result
}

func (h *harness) startAndWait(pipelineID int64) (pipelineRunView, float64, error) {
	started := time.Now()
	run, err := h.api.startPipelineWithRetry(pipelineID)
	if err != nil {
		return run, 0, err
	}
	run, err = h.api.waitPipelineRun(run.ID, benchRunTimeout)
	return run, time.Since(started).Seconds(), err
}

func summarize(runs []runMeasurement) scenarioSummary {
	wall := make([]float64, 0, len(runs))
	rate := make([]float64, 0, len(runs))
	runSeconds := make([]float64, 0, len(runs))
	cpu := make([]float64, 0, len(runs))
	cpuPercent := make([]float64, 0, len(runs))
	var peakWorker, peakServer, peakCombined uint64
	cpuAvailable := true
	for _, run := range runs {
		if !run.CPUAvailable {
			cpuAvailable = false
		}
		wall = append(wall, run.WallSeconds)
		rate = append(rate, run.RowsPerSecond)
		runSeconds = append(runSeconds, run.RunSeconds)
		cpu = append(cpu, run.WorkerCPUSeconds)
		if run.WallSeconds > 0 {
			cpuPercent = append(cpuPercent, run.WorkerCPUSeconds/run.WallSeconds*100)
		}
		if run.PeakWorkerRSSBytes > peakWorker {
			peakWorker = run.PeakWorkerRSSBytes
		}
		if run.PeakServerRSSBytes > peakServer {
			peakServer = run.PeakServerRSSBytes
		}
		if combined := run.PeakWorkerRSSBytes + run.PeakServerRSSBytes; combined > peakCombined {
			peakCombined = combined
		}
	}
	return scenarioSummary{
		MedianWallSeconds:      median(wall),
		MedianRowsPerSecond:    median(rate),
		MedianRunSeconds:       median(runSeconds),
		PeakWorkerRSSBytes:     peakWorker,
		PeakServerRSSBytes:     peakServer,
		PeakCombinedRSSBytes:   peakCombined,
		MedianWorkerCPUSeconds: median(cpu),
		MedianWorkerCPUPercent: median(cpuPercent),
		CPUAvailable:           cpuAvailable,
	}
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

func nonNegative(value float64) float64 {
	if value < 0 {
		return 0
	}
	return value
}

func evaluateScenario(s *scenarioResult, reference *scenarioResult, startup time.Duration) {
	if s.Status != "measured" {
		return
	}
	target := s.Target
	summary := s.Summary
	if target.MaxWallSeconds > 0 {
		addCheck(s, "wall time", fmt.Sprintf("<= %.2fs", target.MaxWallSeconds),
			fmt.Sprintf("%.3fs", summary.MedianWallSeconds), summary.MedianWallSeconds <= target.MaxWallSeconds)
	}
	if target.MinRowsPerSecond > 0 {
		addCheck(s, "throughput", fmt.Sprintf(">= %.0f rows/s", target.MinRowsPerSecond),
			fmt.Sprintf("%.0f rows/s", summary.MedianRowsPerSecond), summary.MedianRowsPerSecond >= target.MinRowsPerSecond)
	}
	if target.MaxRSSMiB > 0 {
		rssMiB := float64(summary.PeakWorkerRSSBytes) / (1 << 20)
		addCheck(s, "worker peak RSS", fmt.Sprintf("<= %.0f MiB", target.MaxRSSMiB),
			fmt.Sprintf("%.1f MiB", rssMiB), rssMiB <= target.MaxRSSMiB)
	}
	if target.MaxRecoverySeconds > 0 {
		if s.Recovery == nil || s.Recovery.Status != "measured" {
			reason := "not measured"
			if s.Recovery != nil && s.Recovery.GapReason != "" {
				reason = s.Recovery.GapReason
			}
			addGapCheck(s, "recovery", fmt.Sprintf("<= %.0fs", target.MaxRecoverySeconds), reason)
		} else {
			addCheck(s, "recovery", fmt.Sprintf("<= %.0fs", target.MaxRecoverySeconds),
				fmt.Sprintf("%.3fs", s.Recovery.RecoverySeconds),
				s.Recovery.RecoverySeconds <= target.MaxRecoverySeconds)
		}
	}
	if s.ID == "a10k" && startup > 0 {
		addCheck(s, "worker cold start", "<= 300ms", fmt.Sprintf("%.0fms", startup.Seconds()*1000),
			startup <= 300*time.Millisecond)
	}
	if s.ID == "c" && (reference == nil || reference.Status != "measured") {
		addGapCheck(s, "transform wall regression", "<= 10%", "c0 reference is unavailable")
		addGapCheck(s, "transform CPU share", "<= 25%", "c0 reference is unavailable")
	}
	if reference != nil && reference.Status == "measured" && s.ID == "c" {
		regression := 0.0
		if reference.Summary.MedianWallSeconds > 0 {
			regression = (summary.MedianWallSeconds - reference.Summary.MedianWallSeconds) /
				reference.Summary.MedianWallSeconds * 100
		}
		addCheck(s, "transform wall regression", "<= 10%", fmt.Sprintf("%.1f%%", regression), regression <= 10)
		if !summary.CPUAvailable || !reference.Summary.CPUAvailable {
			addGapCheck(s, "transform CPU share", "<= 25%", "CPU time is unavailable on this platform")
		} else {
			transformCPU := 0.0
			if summary.MedianWorkerCPUSeconds > 0 {
				transformCPU = (summary.MedianWorkerCPUSeconds - reference.Summary.MedianWorkerCPUSeconds) /
					summary.MedianWorkerCPUSeconds * 100
				if transformCPU < 0 {
					transformCPU = 0
				}
			}
			addCheck(s, "transform CPU share", "<= 25%", fmt.Sprintf("%.1f%%", transformCPU), transformCPU <= 25)
		}
	}
}

func addCheck(s *scenarioResult, name, target, actual string, pass bool) {
	status := "fail"
	if pass {
		status = "pass"
	}
	s.Checks = append(s.Checks, targetCheck{Name: name, Target: target, Actual: actual, Status: status})
}

func addGapCheck(s *scenarioResult, name, target, reason string) {
	s.Checks = append(s.Checks, targetCheck{
		Name:   name,
		Target: target,
		Actual: "gap: " + reason,
		Status: "gap",
	})
}
