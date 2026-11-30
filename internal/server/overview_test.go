package server

import (
	"encoding/json"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/longkeyy/go-datax/internal/store"
)

func createOverviewJob(t *testing.T, dataStore *store.Store, name string) store.SyncJob {
	t.Helper()

	job := store.SyncJob{
		Name:          name,
		AuthoringMode: "raw",
		Definition:    `{"job":{"content":[{"reader":{"name":"streamreader","parameter":{}},"writer":{"name":"streamwriter","parameter":{}}}]}}`,
	}
	if err := dataStore.CreateSyncJob(&job); err != nil {
		t.Fatalf("CreateSyncJob() failed: %v", err)
	}
	return job
}

func seedOverviewRun(t *testing.T, dataStore *store.Store, job store.SyncJob, status string, started time.Time, progress *store.RunProgress) store.JobRun {
	t.Helper()

	jobID := job.ID
	finished := started.Add(time.Minute)
	run := store.JobRun{
		SyncJobID:   &jobID,
		SyncJobName: job.Name,
		Status:      status,
		Trigger:     store.RunTriggerManual,
		StartedAt:   started,
		FinishedAt:  &finished,
	}
	if progress != nil {
		data, err := json.Marshal(progress)
		if err != nil {
			t.Fatalf("marshal progress: %v", err)
		}
		run.Progress = string(data)
	}
	if err := dataStore.CreateJobRun(&run); err != nil {
		t.Fatalf("CreateJobRun() failed: %v", err)
	}
	return run
}

func TestOverviewAggregation(t *testing.T) {
	dataStore := openTestStore(t)
	_, handler := newTestServerWithStore(t, map[string]string{
		"index.html": "<html><body>app-shell</body></html>",
	}, testAuthConfig(t), dataStore)
	token := loginToken(t, handler, "admin", "secret")

	job1 := createOverviewJob(t, dataStore, "job-one")
	job2 := createOverviewJob(t, dataStore, "job-two")

	// Keep the fixture away from the local midnight boundary so the 24-hour
	// window and daily buckets stay stable even when the test crosses midnight.
	now := time.Now().Add(-2 * time.Hour)
	seedOverviewRun(t, dataStore, job1, store.RunStatusSucceeded, now, &store.RunProgress{ReadRecords: 100, ReadBytes: 1000})
	seedOverviewRun(t, dataStore, job1, store.RunStatusFailed, now.Add(-time.Minute), &store.RunProgress{ReadRecords: 30, ReadBytes: 300})
	seedOverviewRun(t, dataStore, job2, store.RunStatusFailed, now.Add(-2*time.Minute), nil)
	seedOverviewRun(t, dataStore, job2, store.RunStatusSucceeded, now.AddDate(0, 0, -1), &store.RunProgress{ReadRecords: 50, ReadBytes: 500})
	seedOverviewRun(t, dataStore, job1, store.RunStatusFailed, now.AddDate(0, 0, -20), nil)

	rec := authedJSONRequest(t, handler, http.MethodGet, "/api/v1/overview?hours=24", token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var overview struct {
		DataSourceCount int64            `json:"dataSourceCount"`
		SyncJobCount    int64            `json:"syncJobCount"`
		TotalRuns       int64            `json:"totalRuns"`
		SuccessRate     float64          `json:"successRate"`
		StatusCounts    map[string]int64 `json:"statusCounts"`
		RunningRuns     int64            `json:"runningRuns"`
		FailedRuns      int64            `json:"failedRuns"`
		ReadRecords     int64            `json:"readRecords"`
		ReadBytes       int64            `json:"readBytes"`
		DailyStats      []struct {
			Date        string `json:"date"`
			Total       int64  `json:"total"`
			Succeeded   int64  `json:"succeeded"`
			Failed      int64  `json:"failed"`
			Canceled    int64  `json:"canceled"`
			ReadRecords int64  `json:"readRecords"`
		} `json:"dailyStats"`
		FailedJobs []struct {
			JobID    int64  `json:"jobId"`
			JobName  string `json:"jobName"`
			Failures int64  `json:"failures"`
		} `json:"failedJobs"`
		RecentRuns []runResponse `json:"recentRuns"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatalf("overview is not JSON: %v", err)
	}

	if overview.DataSourceCount != 0 || overview.SyncJobCount != 2 {
		t.Errorf("counts = %+v", overview)
	}
	if overview.TotalRuns != 3 {
		t.Errorf("totalRuns = %d, want 3 (24h window)", overview.TotalRuns)
	}
	if overview.StatusCounts[store.RunStatusSucceeded] != 1 ||
		overview.StatusCounts[store.RunStatusFailed] != 2 ||
		overview.StatusCounts[store.RunStatusCanceled] != 0 ||
		overview.StatusCounts[store.RunStatusRunning] != 0 {
		t.Errorf("statusCounts = %+v", overview.StatusCounts)
	}
	if overview.RunningRuns != 0 || overview.FailedRuns != 2 {
		t.Errorf("running/failed = %d/%d, want 0/2", overview.RunningRuns, overview.FailedRuns)
	}
	if diff := overview.SuccessRate - 1.0/3.0; diff > 0.001 || diff < -0.001 {
		t.Errorf("successRate = %v, want 1/3", overview.SuccessRate)
	}
	if overview.ReadRecords != 130 || overview.ReadBytes != 1300 {
		t.Errorf("window volume = %d records / %d bytes, want 130/1300", overview.ReadRecords, overview.ReadBytes)
	}

	if len(overview.DailyStats) != 14 {
		t.Fatalf("dailyStats length = %d, want 14", len(overview.DailyStats))
	}
	today := now.Local().Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Local().Format("2006-01-02")
	var todayStats, yesterdayStats *struct {
		Date        string `json:"date"`
		Total       int64  `json:"total"`
		Succeeded   int64  `json:"succeeded"`
		Failed      int64  `json:"failed"`
		Canceled    int64  `json:"canceled"`
		ReadRecords int64  `json:"readRecords"`
	}
	for i := range overview.DailyStats {
		switch overview.DailyStats[i].Date {
		case today:
			todayStats = &overview.DailyStats[i]
		case yesterday:
			yesterdayStats = &overview.DailyStats[i]
		}
	}
	if todayStats == nil || todayStats.Total != 3 || todayStats.Succeeded != 1 || todayStats.Failed != 2 || todayStats.ReadRecords != 130 {
		t.Errorf("today stats = %+v", todayStats)
	}
	if yesterdayStats == nil || yesterdayStats.Total != 1 || yesterdayStats.Succeeded != 1 || yesterdayStats.ReadRecords != 50 {
		t.Errorf("yesterday stats = %+v", yesterdayStats)
	}

	if len(overview.FailedJobs) != 2 {
		t.Fatalf("failedJobs = %+v, want 2 jobs", overview.FailedJobs)
	}
	failures := map[string]int64{}
	for _, job := range overview.FailedJobs {
		failures[job.JobName] = job.Failures
	}
	if failures["job-one"] != 1 || failures["job-two"] != 1 {
		t.Errorf("failedJobs = %+v, want one failure each", overview.FailedJobs)
	}
	if len(overview.RecentRuns) != 5 {
		t.Errorf("recentRuns = %d, want 5", len(overview.RecentRuns))
	}

	// 数据量与成功率应使用同一个时间窗口。
	if math.Abs(float64(overview.ReadRecords)-130) > 0.001 {
		t.Errorf("readRecords = %d", overview.ReadRecords)
	}
}

func TestOverviewMergesDataXAndPipelineScopes(t *testing.T) {
	dataStore := openTestStore(t)
	_, handler := newTestServerWithStore(t, map[string]string{
		"index.html": "<html><body>app-shell</body></html>",
	}, testAuthConfig(t), dataStore)
	token := loginToken(t, handler, "admin", "secret")

	job := createOverviewJob(t, dataStore, "datax-merged")
	now := time.Now().Add(-2 * time.Hour)
	seedOverviewRun(t, dataStore, job, store.RunStatusSucceeded, now, &store.RunProgress{ReadRecords: 100, ReadBytes: 1000})
	seedOverviewRun(t, dataStore, job, store.RunStatusFailed, now.Add(-time.Minute), nil)

	pipeline := &store.Pipeline{Name: "etl-merged", SourceID: 1, SinkID: 2}
	if err := dataStore.CreatePipeline(pipeline); err != nil {
		t.Fatal(err)
	}
	pipelineID := pipeline.ID
	finished := now.Add(time.Minute)
	pipelineRuns := []store.PipelineRun{
		{
			PipelineID: &pipelineID, PipelineName: pipeline.Name, VersionNumber: 1,
			Status: store.PipelineRunStatusSucceeded, Trigger: store.PipelineRunTriggerManual,
			StartedAt: now, FinishedAt: &finished, ReadRecords: 40, WriteRecords: 40, ReadBytes: 400,
		},
		{
			PipelineID: &pipelineID, PipelineName: pipeline.Name, VersionNumber: 2,
			Status: store.PipelineRunStatusFailed, Trigger: store.PipelineRunTriggerSchedule,
			StartedAt: now.Add(2 * time.Minute), FinishedAt: &finished, ReadRecords: 10, WriteRecords: 0, ReadBytes: 100,
		},
	}
	for i := range pipelineRuns {
		if err := dataStore.CreatePipelineRun(&pipelineRuns[i]); err != nil {
			t.Fatal(err)
		}
	}

	load := func(scope string) overviewResponse {
		rec := authedJSONRequest(t, handler, http.MethodGet, "/api/v1/overview?scope="+scope, token, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("overview %s status = %d, body = %s", scope, rec.Code, rec.Body.String())
		}
		var response overviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}

	all := load("all")
	if all.Scope != "all" || all.SyncJobCount != 1 || all.PipelineCount != 1 || all.TotalRuns != 4 {
		t.Fatalf("all overview = %+v", all)
	}
	if all.StatusCounts[store.RunStatusSucceeded] != 2 || all.StatusCounts[store.RunStatusFailed] != 2 ||
		all.ReadRecords != 150 || all.ReadBytes != 1500 {
		t.Fatalf("all merged stats = %+v", all)
	}
	if len(all.RecentActivities) != 4 || len(all.FailedTargets) != 2 {
		t.Fatalf("all activities/targets = %+v / %+v", all.RecentActivities, all.FailedTargets)
	}
	sources := map[string]bool{}
	for _, activity := range all.RecentActivities {
		sources[activity.SourceKind] = true
	}
	if !sources[store.AlertSourceDataX] || !sources[store.AlertSourcePipeline] {
		t.Fatalf("activity sources = %+v", sources)
	}
	for _, activity := range all.RecentActivities {
		if activity.SourceKind == store.AlertSourcePipeline && activity.VersionNumber == 0 {
			t.Fatalf("pipeline activity missing version: %+v", activity)
		}
	}
	if all.RecentRuns[0].SyncJobName != job.Name {
		t.Fatalf("legacy recent runs = %+v", all.RecentRuns)
	}

	datax := load("datax")
	if datax.TotalRuns != 2 || len(datax.RecentActivities) != 2 ||
		datax.RecentActivities[0].SourceKind != store.AlertSourceDataX ||
		len(datax.FailedTargets) != 1 || datax.FailedTargets[0].SourceKind != store.AlertSourceDataX ||
		datax.PipelineCount != 1 {
		t.Fatalf("datax overview = %+v", datax)
	}

	etl := load("etl")
	if etl.TotalRuns != 2 || len(etl.RecentActivities) != 2 ||
		etl.RecentActivities[0].SourceKind != store.AlertSourcePipeline ||
		len(etl.FailedTargets) != 1 || etl.FailedTargets[0].SourceKind != store.AlertSourcePipeline {
		t.Fatalf("etl overview = %+v", etl)
	}
}

func TestOverviewRunningRunsOutsideWindow(t *testing.T) {
	dataStore := openTestStore(t)
	_, handler := newTestServerWithStore(t, map[string]string{
		"index.html": "<html><body>app-shell</body></html>",
	}, testAuthConfig(t), dataStore)
	token := loginToken(t, handler, "admin", "secret")

	job := createOverviewJob(t, dataStore, "long-running-datax")
	jobID := job.ID
	started := time.Now().Add(-48 * time.Hour)
	if err := dataStore.CreateJobRun(&store.JobRun{
		SyncJobID: &jobID, SyncJobName: job.Name, Status: store.RunStatusRunning,
		Trigger: store.RunTriggerManual, StartedAt: started,
	}); err != nil {
		t.Fatal(err)
	}
	pipeline := &store.Pipeline{Name: "long-running-etl", SourceID: 1, SinkID: 2}
	if err := dataStore.CreatePipeline(pipeline); err != nil {
		t.Fatal(err)
	}
	pipelineID := pipeline.ID
	if err := dataStore.CreatePipelineRun(&store.PipelineRun{
		PipelineID: &pipelineID, PipelineName: pipeline.Name, VersionNumber: 1,
		Status: store.PipelineRunStatusRunning, Trigger: store.PipelineRunTriggerManual, StartedAt: started,
	}); err != nil {
		t.Fatal(err)
	}

	load := func(scope string) overviewResponse {
		rec := authedJSONRequest(t, handler, http.MethodGet, "/api/v1/overview?scope="+scope, token, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("overview %s status = %d, body = %s", scope, rec.Code, rec.Body.String())
		}
		var response overviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}

	all := load("all")
	if all.TotalRuns != 0 || all.RunningRuns != 2 {
		t.Fatalf("all running = %d, total = %d, want 2/0", all.RunningRuns, all.TotalRuns)
	}
	if datax := load("datax"); datax.RunningRuns != 1 {
		t.Fatalf("datax running = %d, want 1", datax.RunningRuns)
	}
	if etl := load("etl"); etl.RunningRuns != 1 {
		t.Fatalf("etl running = %d, want 1", etl.RunningRuns)
	}
}
