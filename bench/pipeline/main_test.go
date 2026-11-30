package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGenerateDatasetIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.txt")
	second := filepath.Join(dir, "second.txt")
	if err := generateDataset(first, 10); err != nil {
		t.Fatal(err)
	}
	if err := generateDataset(second, 10); err != nil {
		t.Fatal(err)
	}
	firstBytes, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	secondBytes, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Fatal("generated datasets differ")
	}
	lines := strings.Split(strings.TrimSuffix(string(firstBytes), "\n"), "\n")
	if len(lines) != 10 {
		t.Fatalf("lines = %d, want 10", len(lines))
	}
	if !strings.HasPrefix(lines[0], "1,user_00000001,user00000001@example.com,19,0.01,inactive,Shanghai,") {
		t.Fatalf("first row = %q", lines[0])
	}
	if !strings.HasSuffix(lines[6], `,\N`) {
		t.Fatalf("row 7 note = %q, want \\N", lines[6])
	}
	if count, err := countFileRows(first); err != nil || count != 10 {
		t.Fatalf("countFileRows = %d, %v", count, err)
	}
}

func TestParseScenarios(t *testing.T) {
	selected, err := parseScenarios("a, b ,c")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a", "b", "c"} {
		if !selected[key] {
			t.Fatalf("scenario %q not selected: %+v", key, selected)
		}
	}
	if _, err := parseScenarios("a,x"); err == nil {
		t.Fatal("unknown scenario accepted")
	}
	if _, err := parseScenarios(" , "); err == nil {
		t.Fatal("empty scenario list accepted")
	}
}

func TestMedian(t *testing.T) {
	if got := median(nil); got != 0 {
		t.Fatalf("median(nil) = %v", got)
	}
	if got := median([]float64{3, 1, 2}); got != 2 {
		t.Fatalf("median odd = %v", got)
	}
	if got := median([]float64{4, 1, 3, 2}); got != 2.5 {
		t.Fatalf("median even = %v", got)
	}
}

func TestSummarize(t *testing.T) {
	runs := []runMeasurement{
		{WallSeconds: 2, RowsPerSecond: 10, RunSeconds: 1.5, WorkerCPUSeconds: 1, PeakWorkerRSSBytes: 100, PeakServerRSSBytes: 20},
		{WallSeconds: 4, RowsPerSecond: 30, RunSeconds: 3.5, WorkerCPUSeconds: 2, PeakWorkerRSSBytes: 200, PeakServerRSSBytes: 30},
		{WallSeconds: 3, RowsPerSecond: 20, RunSeconds: 2.5, WorkerCPUSeconds: 3, PeakWorkerRSSBytes: 150, PeakServerRSSBytes: 25},
	}
	summary := summarize(runs)
	if summary.MedianWallSeconds != 3 || summary.MedianRowsPerSecond != 20 || summary.MedianRunSeconds != 2.5 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.PeakWorkerRSSBytes != 200 || summary.PeakServerRSSBytes != 30 || summary.PeakCombinedRSSBytes != 230 {
		t.Fatalf("peak summary = %+v", summary)
	}
	if summary.MedianWorkerCPUSeconds != 2 {
		t.Fatalf("cpu summary = %+v", summary)
	}
}

func TestEvaluateScenario(t *testing.T) {
	passing := &scenarioResult{
		ID: "a100k", Status: "measured",
		Target:   targetSpec{MaxWallSeconds: 2, MinRowsPerSecond: 50_000, MaxRSSMiB: 128, MaxRecoverySeconds: 15},
		Summary:  scenarioSummary{MedianWallSeconds: 1, MedianRowsPerSecond: 100_000, PeakWorkerRSSBytes: 64 << 20},
		Recovery: &recoveryResult{Status: "measured", RecoverySeconds: 1},
	}
	evaluateScenario(passing, nil, 100*time.Millisecond)
	for _, check := range passing.Checks {
		if check.Status != "pass" {
			t.Fatalf("unexpected check %+v", check)
		}
	}
	if len(passing.Checks) != 4 {
		t.Fatalf("checks = %+v", passing.Checks)
	}

	failing := &scenarioResult{
		ID: "c", Status: "measured",
		Target:  targetSpec{MinRowsPerSecond: 25_000},
		Summary: scenarioSummary{MedianRowsPerSecond: 10_000},
	}
	evaluateScenario(failing, nil, 0)
	if len(failing.Checks) != 3 {
		t.Fatalf("checks = %+v", failing.Checks)
	}
	for _, check := range failing.Checks {
		if check.Status != "gap" && check.Status != "fail" {
			t.Fatalf("unexpected check %+v", check)
		}
	}
}
