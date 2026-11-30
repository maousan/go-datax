package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/longkeyy/go-datax/internal/connector"
	"github.com/longkeyy/go-datax/internal/server"
	"github.com/longkeyy/go-datax/internal/store"
	"github.com/longkeyy/go-datax/internal/transform"
	"github.com/longkeyy/go-datax/internal/worker"
)

const (
	benchUsername = "admin"
	benchPassword = "etl-benchmark"
	benchJWT      = "go-datax-etl-benchmark-jwt-secret-0123456789"
)

type harness struct {
	api        *apiClient
	srv        *server.Server
	httpServer *httptest.Server
	store      *store.Store
	worker     *workerProcess
	adminDir   string
}

type workerProcess struct {
	cmd     *exec.Cmd
	url     string
	token   string
	pid     int
	startup time.Duration
	stderr  lockedBuffer
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func startHarness(workerBin string) (_ *harness, err error) {
	result := &harness{}
	complete := false
	defer func() {
		if !complete {
			result.cleanup()
		}
	}()

	result.worker, err = startWorker(workerBin)
	if err != nil {
		return nil, err
	}
	result.adminDir, err = os.MkdirTemp("", "go-datax-etl-bench-admin-")
	if err != nil {
		return nil, err
	}
	result.store, err = store.Open(filepath.Join(result.adminDir, "admin.db"))
	if err != nil {
		return nil, err
	}
	cfg := server.DefaultConfig(result.adminDir)
	cfg.Auth = server.AuthConfig{
		Username:  benchUsername,
		Password:  benchPassword,
		TokenTTL:  "1h",
		JWTSecret: benchJWT,
	}
	cfg.Worker = server.WorkerConfig{URL: result.worker.url, Token: result.worker.token}
	result.srv, err = server.New(cfg, "bench", fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>etl benchmark</html>")},
	}, result.store)
	if err != nil {
		return nil, err
	}
	if err := result.srv.StartWorker(); err != nil {
		return nil, err
	}
	result.httpServer = httptest.NewServer(result.srv.Handler())
	result.api = &apiClient{
		base: result.httpServer.URL,
		http: &http.Client{Timeout: 30 * time.Second},
	}
	if err := result.api.login(benchUsername, benchPassword); err != nil {
		return nil, err
	}

	complete = true
	return result, nil
}

func (h *harness) close() {
	h.cleanup()
}

func (h *harness) cleanup() {
	if h.httpServer != nil {
		h.httpServer.Close()
	}
	if h.srv != nil {
		h.srv.StopWorker()
		h.srv.StopMonitor()
	}
	if h.store != nil {
		_ = h.store.Close()
	}
	if h.worker != nil {
		h.worker.terminate()
	}
	if h.adminDir != "" {
		_ = os.RemoveAll(h.adminDir)
	}
}

func startWorker(bin string) (*workerProcess, error) {
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, "--listen", "127.0.0.1:0")
	cmd.Env = append(os.Environ(), "ETL_WORKER_TOKEN="+token)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	process := &workerProcess{cmd: cmd, token: token}
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	process.pid = cmd.Process.Pid

	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		sent := false
		for scanner.Scan() {
			line := scanner.Text()
			if !sent && strings.HasPrefix(line, worker.ListenAddressPrefix) {
				ready <- strings.TrimSpace(strings.TrimPrefix(line, worker.ListenAddressPrefix))
				sent = true
			}
		}
		close(ready)
	}()
	go func() {
		_, _ = io.Copy(&process.stderr, stderr)
	}()

	select {
	case line, ok := <-ready:
		if !ok {
			process.terminate()
			return nil, fmt.Errorf("etl-worker exited before listening: %s", strings.TrimSpace(process.stderr.String()))
		}
		process.url = line
		process.startup = time.Since(started)
		return process, nil
	case <-time.After(30 * time.Second):
		process.terminate()
		return nil, fmt.Errorf("etl-worker did not become ready within 30s: %s", strings.TrimSpace(process.stderr.String()))
	}
}

func (p *workerProcess) terminate() {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}

func randomToken() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer), nil
}

func buildWorkerBinary(root string) (string, error) {
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	path := filepath.Join(os.TempDir(), fmt.Sprintf("go-datax-etl-worker-%d%s", time.Now().UnixNano(), extension))
	cmd := exec.Command("go", "build", "-o", path, "./cmd/etl-worker")
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("build etl-worker: %w\n%s", err, output)
	}
	return path, nil
}

func findModuleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

type apiClient struct {
	base  string
	token string
	http  *http.Client
}

type apiError struct {
	Status  int
	Code    string
	Message string
	Body    string
}

func (e *apiError) Error() string {
	message := strings.TrimSpace(e.Message)
	if message == "" {
		message = strings.TrimSpace(e.Body)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, message)
}

type loginResponse struct {
	Token string `json:"token"`
}

type dataSourceResponse struct {
	ID int64 `json:"id"`
}

type endpointCreate struct {
	Name         string            `json:"name"`
	Connector    string            `json:"connector"`
	DataSourceID int64             `json:"dataSourceId"`
	Table        string            `json:"table,omitempty"`
	Query        string            `json:"query,omitempty"`
	Path         string            `json:"path,omitempty"`
	Schema       connector.Schema  `json:"schema"`
	Options      map[string]string `json:"options,omitempty"`
}

type endpointResponse struct {
	ID int64 `json:"id"`
}

type pipelineCreate struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	SourceID    int64            `json:"sourceId"`
	SinkID      int64            `json:"sinkId"`
	Transforms  []transform.Step `json:"transforms"`
}

type pipelineResponse struct {
	ID int64 `json:"id"`
}

type pipelineRunView struct {
	ID           int64   `json:"id"`
	PipelineID   *int64  `json:"pipelineId"`
	PipelineName string  `json:"pipelineName"`
	Status       string  `json:"status"`
	Trigger      string  `json:"trigger"`
	StartedAt    string  `json:"startedAt"`
	FinishedAt   *string `json:"finishedAt"`
	ReadRecords  int64   `json:"readRecords"`
	WriteRecords int64   `json:"writeRecords"`
	ReadBytes    int64   `json:"readBytes"`
	ErrorSummary string  `json:"errorSummary"`
}

func (c *apiClient) login(username, password string) error {
	var response loginResponse
	if err := c.request(http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": username,
		"password": password,
	}, &response, false); err != nil {
		return err
	}
	c.token = response.Token
	return nil
}

func (c *apiClient) request(method, path string, body, out any, authenticated bool) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if authenticated && c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		apiErr := &apiError{Status: response.StatusCode, Body: strings.TrimSpace(string(raw))}
		var payload struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &payload) == nil {
			apiErr.Code = payload.Error.Code
			apiErr.Message = payload.Error.Message
		}
		return fmt.Errorf("%s %s: %w", method, path, apiErr)
	}
	if out == nil || response.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(response.Body).Decode(out)
}

func (c *apiClient) createFileDataSource(name, basePath string) (int64, error) {
	var response dataSourceResponse
	err := c.request(http.MethodPost, "/api/v1/data-sources", map[string]any{
		"name":       name,
		"type":       "filesystem",
		"properties": map[string]string{"basePath": basePath},
	}, &response, true)
	return response.ID, err
}

func (c *apiClient) createSQLiteDataSource(name, path string) (int64, error) {
	var response dataSourceResponse
	err := c.request(http.MethodPost, "/api/v1/data-sources", map[string]any{
		"name":    name,
		"type":    "sqlite",
		"jdbcUrl": "jdbc:sqlite:" + path,
	}, &response, true)
	return response.ID, err
}

func (c *apiClient) createSQLDataSource(name, dsType, jdbcURL, username, password string) (int64, error) {
	var response dataSourceResponse
	err := c.request(http.MethodPost, "/api/v1/data-sources", map[string]any{
		"name":     name,
		"type":     dsType,
		"jdbcUrl":  jdbcURL,
		"username": username,
		"password": password,
	}, &response, true)
	return response.ID, err
}

func (c *apiClient) createEndpoint(kind string, request endpointCreate) (int64, error) {
	var response endpointResponse
	path := "/api/v1/sources"
	if kind == store.EndpointKindSink {
		path = "/api/v1/sinks"
	}
	err := c.request(http.MethodPost, path, request, &response, true)
	return response.ID, err
}

func (c *apiClient) createPipeline(request pipelineCreate) (int64, error) {
	var response pipelineResponse
	err := c.request(http.MethodPost, "/api/v1/pipelines", request, &response, true)
	return response.ID, err
}

func (c *apiClient) publishPipeline(id int64) error {
	return c.request(http.MethodPost, fmt.Sprintf("/api/v1/pipelines/%d/publish", id), nil, nil, true)
}

func (c *apiClient) startPipeline(id int64) (pipelineRunView, error) {
	var response pipelineRunView
	err := c.request(http.MethodPost, fmt.Sprintf("/api/v1/pipelines/%d/runs", id), nil, &response, true)
	return response, err
}

// startPipelineWithRetry tolerates the short window where a previous run is
// persisted as finished but the admission check still sees it as running.
// Retry time is part of the measured wall clock, matching a real client.
func (c *apiClient) startPipelineWithRetry(id int64) (pipelineRunView, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		run, err := c.startPipeline(id)
		if err == nil {
			return run, nil
		}
		var apiErr *apiError
		if !errors.As(err, &apiErr) || apiErr.Code != "pipeline_running" || time.Now().After(deadline) {
			return run, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (c *apiClient) getPipelineRun(id int64) (pipelineRunView, error) {
	var response pipelineRunView
	err := c.request(http.MethodGet, fmt.Sprintf("/api/v1/pipeline-runs/%d", id), nil, &response, true)
	return response, err
}

func (c *apiClient) waitPipelineRun(id int64, timeout time.Duration) (pipelineRunView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		run, err := c.getPipelineRun(id)
		if err != nil {
			return run, err
		}
		switch run.Status {
		case store.PipelineRunStatusSucceeded, store.PipelineRunStatusFailed, store.PipelineRunStatusCanceled:
			// The live stream can publish "done" before the store update, and the
			// API then reports a terminal status with no FinishedAt. Waiting for
			// the persisted timestamp also avoids a pipeline_running 409 on the
			// next immediate run.
			if run.FinishedAt != nil {
				return run, nil
			}
		}
		select {
		case <-ctx.Done():
			return run, fmt.Errorf("pipeline run %d did not finish within %s (last status %s)", id, timeout, run.Status)
		case <-ticker.C:
		}
	}
}
