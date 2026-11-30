package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/longkeyy/go-datax/internal/store"
)

const (
	overviewTrendDays   = 14
	overviewFailureDays = 7
)

type overviewDailyStats struct {
	Date        string `json:"date"`
	Total       int64  `json:"total"`
	Succeeded   int64  `json:"succeeded"`
	Failed      int64  `json:"failed"`
	Canceled    int64  `json:"canceled"`
	ReadRecords int64  `json:"readRecords"`
	ReadBytes   int64  `json:"readBytes"`
}

type overviewFailedJob struct {
	JobID    int64  `json:"jobId"`
	JobName  string `json:"jobName"`
	Failures int64  `json:"failures"`
}

type overviewFailedTarget struct {
	SourceKind string `json:"sourceKind"`
	EntityID   int64  `json:"entityId"`
	Name       string `json:"name"`
	Failures   int64  `json:"failures"`
}

type overviewRecentActivity struct {
	SourceKind    string  `json:"sourceKind"`
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	EntityID      *int64  `json:"entityId"`
	Status        string  `json:"status"`
	Trigger       string  `json:"trigger"`
	StartedAt     string  `json:"startedAt"`
	FinishedAt    *string `json:"finishedAt"`
	ReadRecords   int64   `json:"readRecords"`
	WriteRecords  int64   `json:"writeRecords"`
	VersionNumber int     `json:"versionNumber"`
}

type overviewResponse struct {
	DataSourceCount int64                  `json:"dataSourceCount"`
	SyncJobCount    int64                  `json:"syncJobCount"`
	PipelineCount   int64                  `json:"pipelineCount"`
	Scope           string                 `json:"scope"`
	WindowHours     int                    `json:"windowHours"`
	TotalRuns       int64                  `json:"totalRuns"`
	SuccessRate     float64                `json:"successRate"`
	StatusCounts    map[string]int64       `json:"statusCounts"`
	RunningRuns     int64                  `json:"runningRuns"`
	FailedRuns      int64                  `json:"failedRuns"`
	ReadRecords     int64                  `json:"readRecords"`
	ReadBytes       int64                  `json:"readBytes"`
	DailyStats      []overviewDailyStats   `json:"dailyStats"`
	FailedTargets   []overviewFailedTarget `json:"failedTargets"`
	// Deprecated: use FailedTargets. Kept for older admin clients.
	FailedJobs []overviewFailedJob `json:"failedJobs"`
	// Deprecated: use RecentActivities. Kept for older admin clients.
	RecentRuns       []runResponse            `json:"recentRuns"`
	RecentActivities []overviewRecentActivity `json:"recentActivities"`
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	hours := 24
	if value := r.URL.Query().Get("hours"); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 && parsed <= 168 {
			hours = parsed
		}
	}
	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope != "datax" && scope != "etl" {
		scope = "all"
	}
	includeDataX := scope != "etl"
	includePipeline := scope != "datax"
	now := time.Now()
	since := now.Add(-time.Duration(hours) * time.Hour)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	trendStart := today.AddDate(0, 0, -(overviewTrendDays - 1))
	failedSince := today.AddDate(0, 0, -(overviewFailureDays - 1))

	dataSourceCount, err := s.dataStore.CountDataSources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "统计数据源失败")
		return
	}
	syncJobCount, err := s.dataStore.CountSyncJobs()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "统计datax任务失败")
		return
	}
	pipelineCount, err := s.dataStore.CountPipelines()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "统计 Pipeline 失败")
		return
	}

	statusCounts := map[string]int64{
		store.PipelineRunStatusQueued: 0,
		store.RunStatusRunning:        0,
		store.RunStatusSucceeded:      0,
		store.RunStatusFailed:         0,
		store.RunStatusCanceled:       0,
	}
	var readRecords, readBytes, runningRuns int64
	var recentDataX []store.JobRun
	var dailyDataX []store.DailyRunStats
	var failedJobs []store.FailedJobStats
	if includeDataX {
		counts, err := s.dataStore.RunStatusCountsSince(since)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计运行记录失败")
			return
		}
		for status, count := range counts {
			statusCounts[status] += count
		}
		records, bytes, err := s.dataStore.RunProgressTotalsSince(since)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计同步数据量失败")
			return
		}
		readRecords += records
		readBytes += bytes
		runningDataX, err := s.dataStore.CountRunningRuns()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计运行记录失败")
			return
		}
		runningRuns += runningDataX
		recentDataX, err = s.dataStore.ListRecentRuns(10)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "读取最近运行失败")
			return
		}
		dailyDataX, err = s.dataStore.RunDailyStatsSince(trendStart)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计运行趋势失败")
			return
		}
		failedJobs, err = s.dataStore.FailedJobsSince(failedSince, 5)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计失败任务失败")
			return
		}
	}

	var recentPipeline []store.PipelineRun
	var dailyPipeline []store.DailyRunStats
	var failedPipeline []store.FailedPipelineStats
	if includePipeline {
		counts, err := s.dataStore.PipelineRunStatusCountsSince(since)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计 Pipeline 运行失败")
			return
		}
		for status, count := range counts {
			statusCounts[status] += count
		}
		records, bytes, err := s.dataStore.PipelineRunProgressTotalsSince(since)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计 Pipeline 数据量失败")
			return
		}
		readRecords += records
		readBytes += bytes
		runningPipeline, err := s.dataStore.CountRunningPipelineRuns()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计 Pipeline 运行失败")
			return
		}
		runningRuns += runningPipeline
		recentPipeline, err = s.dataStore.ListRecentPipelineRuns(10)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "读取最近 Pipeline 运行失败")
			return
		}
		dailyPipeline, err = s.dataStore.PipelineRunDailyStatsSince(trendStart)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计 Pipeline 趋势失败")
			return
		}
		failedPipeline, err = s.dataStore.FailedPipelinesSince(failedSince, 5)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "统计失败 Pipeline 失败")
			return
		}
	}

	var totalRuns int64
	for _, count := range statusCounts {
		totalRuns += count
	}
	finishedRuns := totalRuns - statusCounts[store.RunStatusRunning] - statusCounts[store.PipelineRunStatusQueued]
	successRate := 0.0
	if finishedRuns > 0 {
		successRate = float64(statusCounts[store.RunStatusSucceeded]) / float64(finishedRuns)
	}

	dailyByDate := map[string]store.DailyRunStats{}
	mergeDaily := func(rows []store.DailyRunStats) {
		for _, row := range rows {
			stats := dailyByDate[row.Date]
			if stats.Date == "" {
				stats.Date = row.Date
			}
			stats.Total += row.Total
			stats.Succeeded += row.Succeeded
			stats.Failed += row.Failed
			stats.Canceled += row.Canceled
			stats.ReadRecords += row.ReadRecords
			stats.ReadBytes += row.ReadBytes
			dailyByDate[row.Date] = stats
		}
	}
	mergeDaily(dailyDataX)
	mergeDaily(dailyPipeline)
	dailyStats := make([]overviewDailyStats, 0, overviewTrendDays)
	for i := 0; i < overviewTrendDays; i++ {
		date := trendStart.AddDate(0, 0, i).Format("2006-01-02")
		row := dailyByDate[date]
		dailyStats = append(dailyStats, overviewDailyStats{
			Date:        date,
			Total:       row.Total,
			Succeeded:   row.Succeeded,
			Failed:      row.Failed,
			Canceled:    row.Canceled,
			ReadRecords: row.ReadRecords,
			ReadBytes:   row.ReadBytes,
		})
	}

	failedJobItems := make([]overviewFailedJob, 0, len(failedJobs))
	failedTargets := make([]overviewFailedTarget, 0, len(failedJobs)+len(failedPipeline))
	for _, job := range failedJobs {
		failedJobItems = append(failedJobItems, overviewFailedJob{
			JobID:    job.JobID,
			JobName:  job.JobName,
			Failures: job.Failures,
		})
		failedTargets = append(failedTargets, overviewFailedTarget{
			SourceKind: store.AlertSourceDataX,
			EntityID:   job.JobID,
			Name:       job.JobName,
			Failures:   job.Failures,
		})
	}
	for _, pipeline := range failedPipeline {
		failedTargets = append(failedTargets, overviewFailedTarget{
			SourceKind: store.AlertSourcePipeline,
			EntityID:   pipeline.PipelineID,
			Name:       pipeline.PipelineName,
			Failures:   pipeline.Failures,
		})
	}
	sort.Slice(failedTargets, func(i, j int) bool {
		if failedTargets[i].Failures == failedTargets[j].Failures {
			return failedTargets[i].Name < failedTargets[j].Name
		}
		return failedTargets[i].Failures > failedTargets[j].Failures
	})
	if len(failedTargets) > 5 {
		failedTargets = failedTargets[:5]
	}

	recentItems := make([]runResponse, 0, len(recentDataX))
	for _, run := range recentDataX {
		recentItems = append(recentItems, toRunResponse(run))
	}
	activities := make([]overviewRecentActivity, 0, len(recentDataX)+len(recentPipeline))
	for _, run := range recentDataX {
		var readRecords, writeRecords int64
		if run.Progress != "" {
			var progress store.RunProgress
			if err := json.Unmarshal([]byte(run.Progress), &progress); err == nil {
				readRecords = progress.ReadRecords
			}
		}
		activities = append(activities, overviewRecentActivity{
			SourceKind:   store.AlertSourceDataX,
			ID:           run.ID,
			Name:         run.SyncJobName,
			EntityID:     run.SyncJobID,
			Status:       run.Status,
			Trigger:      run.Trigger,
			StartedAt:    run.StartedAt.UTC().Format(time.RFC3339),
			FinishedAt:   activityFinishedAt(run.FinishedAt),
			ReadRecords:  readRecords,
			WriteRecords: writeRecords,
		})
	}
	for _, run := range recentPipeline {
		activities = append(activities, overviewRecentActivity{
			SourceKind:    store.AlertSourcePipeline,
			ID:            run.ID,
			Name:          run.PipelineName,
			EntityID:      run.PipelineID,
			Status:        run.Status,
			Trigger:       run.Trigger,
			StartedAt:     run.StartedAt.UTC().Format(time.RFC3339),
			FinishedAt:    activityFinishedAt(run.FinishedAt),
			ReadRecords:   run.ReadRecords,
			WriteRecords:  run.WriteRecords,
			VersionNumber: run.VersionNumber,
		})
	}
	sort.Slice(activities, func(i, j int) bool { return activities[i].StartedAt > activities[j].StartedAt })
	if len(activities) > 10 {
		activities = activities[:10]
	}

	writeJSON(w, http.StatusOK, overviewResponse{
		DataSourceCount:  dataSourceCount,
		SyncJobCount:     syncJobCount,
		PipelineCount:    pipelineCount,
		Scope:            scope,
		WindowHours:      hours,
		TotalRuns:        totalRuns,
		SuccessRate:      successRate,
		StatusCounts:     statusCounts,
		RunningRuns:      runningRuns,
		FailedRuns:       statusCounts[store.RunStatusFailed],
		ReadRecords:      readRecords,
		ReadBytes:        readBytes,
		DailyStats:       dailyStats,
		FailedJobs:       failedJobItems,
		FailedTargets:    failedTargets,
		RecentRuns:       recentItems,
		RecentActivities: activities,
	})
}

func activityFinishedAt(finished *time.Time) *string {
	if finished == nil {
		return nil
	}
	value := finished.UTC().Format(time.RFC3339)
	return &value
}
