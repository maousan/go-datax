package server

import (
	"bytes"
	"strings"
	"testing"

	"github.com/longkeyy/go-datax/internal/store"
	"github.com/longkeyy/go-datax/internal/worker"
)

func TestPipelineLogWriterTruncates(t *testing.T) {
	var buffer bytes.Buffer
	writer := newPipelineLogWriter(&buffer, 64)
	writer.writeLog("%s", strings.Repeat("a", 200))
	writer.writeLog("ignored after truncation")
	output := buffer.String()
	if len(output) > 64 {
		t.Fatalf("log length = %d, want <= 64", len(output))
	}
	if !strings.Contains(output, "[log truncated]") {
		t.Fatalf("missing truncation marker: %q", output)
	}
	if strings.Contains(output, "ignored") {
		t.Fatalf("wrote after truncation: %q", output)
	}
}

func TestMergePipelineRunLiveKeepsStoreStatus(t *testing.T) {
	s := &Server{pipelineStreams: newPipelineStreamHub()}
	s.pipelineStreams.start(7)
	s.pipelineStreams.publish(7, worker.Event{
		Type:         "done",
		Status:       worker.StatusSucceeded,
		ReadRecords:  10,
		WriteRecords: 10,
	})

	response := pipelineRunResponse{ID: 7, Status: store.PipelineRunStatusRunning}
	s.mergePipelineRunLive(&response)
	if response.Status != store.PipelineRunStatusRunning {
		t.Fatalf("status = %q, want store status running", response.Status)
	}
	if response.ReadRecords != 10 || response.WriteRecords != 10 {
		t.Fatalf("live counters = %+v", response)
	}
	if response.FinishedAt != nil {
		t.Fatalf("finishedAt = %v, want nil", response.FinishedAt)
	}
}
