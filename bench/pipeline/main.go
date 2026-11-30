// Command bench runs the reproducible pipeline benchmark for the ETL platform.
//
// Run from the repository root:
//
//	go run ./bench/pipeline -scenarios a,c
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type options struct {
	scenarios        string
	dataDir          string
	out              string
	warmup           int
	runs             int
	workerBin        string
	recovery         bool
	regenerate       bool
	generateOnly     bool
	mysqlJDBC        string
	mysqlUser        string
	mysqlPassword    string
	postgresJDBC     string
	postgresUser     string
	postgresPassword string
}

func parseOptions() options {
	var opts options
	flag.StringVar(&opts.scenarios, "scenarios", "a,b,c", "comma-separated targets: a, b, c (a expands to a10k+a100k; c includes the no-transform c0 reference)")
	flag.StringVar(&opts.dataDir, "data-dir", "bench/pipeline/data", "dataset and SQLite scenario directory")
	flag.StringVar(&opts.out, "out", "", "JSON result path (default bench/pipeline/results/raw/pipeline-<timestamp>.json)")
	flag.IntVar(&opts.warmup, "warmup", 1, "warm-up runs per scenario, excluded from statistics")
	flag.IntVar(&opts.runs, "runs", 3, "measured runs per scenario")
	flag.StringVar(&opts.workerBin, "worker-bin", "", "prebuilt etl-worker binary (default: build cmd/etl-worker)")
	flag.BoolVar(&opts.recovery, "recovery", true, "measure failure-to-success recovery per measured target")
	flag.BoolVar(&opts.regenerate, "regenerate", false, "regenerate deterministic datasets even if they already exist")
	flag.BoolVar(&opts.generateOnly, "generate-only", false, "generate datasets and exit")
	flag.StringVar(&opts.mysqlJDBC, "mysql-jdbc", os.Getenv("BENCH_MYSQL_JDBC"), "MySQL JDBC URL for target B (empty skips B)")
	flag.StringVar(&opts.mysqlUser, "mysql-user", envOr("BENCH_MYSQL_USER", "root"), "MySQL username")
	flag.StringVar(&opts.mysqlPassword, "mysql-password", os.Getenv("BENCH_MYSQL_PASSWORD"), "MySQL password")
	flag.StringVar(&opts.postgresJDBC, "postgres-jdbc", os.Getenv("BENCH_POSTGRES_JDBC"), "PostgreSQL JDBC URL for target B (empty skips B)")
	flag.StringVar(&opts.postgresUser, "postgres-user", envOr("BENCH_POSTGRES_USER", "postgres"), "PostgreSQL username")
	flag.StringVar(&opts.postgresPassword, "postgres-password", os.Getenv("BENCH_POSTGRES_PASSWORD"), "PostgreSQL password")
	flag.Parse()
	return opts
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	if err := run(parseOptions()); err != nil {
		fmt.Fprintf(os.Stderr, "bench: %v\n", err)
		os.Exit(1)
	}
}

func run(opts options) error {
	root, err := findModuleRoot()
	if err != nil {
		return err
	}
	dataDir := opts.dataDir
	if !filepath.IsAbs(dataDir) {
		dataDir = filepath.Join(root, dataDir)
	}
	selected, err := parseScenarios(opts.scenarios)
	if err != nil {
		return err
	}
	if opts.warmup < 0 || opts.runs <= 0 {
		return fmt.Errorf("-warmup must be >= 0 and -runs must be > 0")
	}

	if opts.generateOnly {
		if err := generateSelectedDatasets(dataDir, selected, opts.regenerate); err != nil {
			return fmt.Errorf("generate datasets: %w", err)
		}
		fmt.Printf("datasets ready in %s\n", dataDir)
		return nil
	}

	workerBin := opts.workerBin
	removeWorker := false
	if workerBin == "" {
		workerBin, err = buildWorkerBinary(root)
		if err != nil {
			return err
		}
		removeWorker = true
	}
	if removeWorker {
		defer os.Remove(workerBin)
		// The first execution of a freshly built binary includes Windows image
		// scanning. Warm the file cache once so startup measures the runtime,
		// not the antivirus first-scan.
		if warm, err := startWorker(workerBin); err != nil {
			fmt.Fprintf(os.Stderr, "bench: warm worker launch failed: %v\n", err)
		} else {
			warm.terminate()
		}
	}

	h, err := startHarness(workerBin)
	if err != nil {
		return fmt.Errorf("start harness: %w", err)
	}
	defer h.close()

	if err := generateSelectedDatasets(dataDir, selected, opts.regenerate); err != nil {
		return fmt.Errorf("generate datasets: %w", err)
	}

	scenarios := make([]*scenario, 0, 5)
	if selected["a"] {
		filesDataSourceID, err := h.api.createFileDataSource("bench-files", dataDir)
		if err != nil {
			return fmt.Errorf("create filesystem data source: %w", err)
		}
		a10k, err := h.prepareFileScenario(fileScenarioSpec{
			ID: "a10k", Name: "A CSV -> CSV 10k rows", Rows: 10_000,
			DataDir: dataDir, FilesDataSourceID: filesDataSourceID, SinkConnector: "csv",
			Target: targetSpec{MaxWallSeconds: 0.5, MaxRSSMiB: 128},
		})
		if err != nil {
			return fmt.Errorf("prepare a10k: %w", err)
		}
		a100k, err := h.prepareFileScenario(fileScenarioSpec{
			ID: "a100k", Name: "A CSV -> CSV 100k rows", Rows: 100_000,
			DataDir: dataDir, FilesDataSourceID: filesDataSourceID, SinkConnector: "csv",
			Target:   targetSpec{MaxWallSeconds: 2.0, MinRowsPerSecond: 50_000, MaxRSSMiB: 128, MaxRecoverySeconds: 15},
			Recovery: true,
		})
		if err != nil {
			return fmt.Errorf("prepare a100k: %w", err)
		}
		scenarios = append(scenarios, a10k, a100k)
	}

	if selected["c"] {
		filesDataSourceID, err := h.api.createFileDataSource("bench-files-c", dataDir)
		if err != nil {
			return fmt.Errorf("create filesystem data source: %w", err)
		}
		c0, err := h.prepareFileScenario(fileScenarioSpec{
			ID: "c0", Name: "C reference file -> SQLite 1M rows, no transforms", Rows: 1_000_000,
			DataDir: dataDir, FilesDataSourceID: filesDataSourceID, SinkConnector: "sqlite",
		})
		if err != nil {
			return fmt.Errorf("prepare c0: %w", err)
		}
		transforms := fiveTransformSteps()
		c, err := h.prepareFileScenario(fileScenarioSpec{
			ID: "c", Name: "C file -> SQLite 1M rows, 5 transforms", Rows: 1_000_000,
			Transforms: transforms, DataDir: dataDir, FilesDataSourceID: filesDataSourceID,
			SinkConnector: "sqlite",
			Target:        targetSpec{MinRowsPerSecond: 25_000, MaxRSSMiB: 320, MaxRecoverySeconds: 90},
			Recovery:      true, ReferenceID: "c0",
		})
		if err != nil {
			return fmt.Errorf("prepare c: %w", err)
		}
		scenarios = append(scenarios, c0, c)
	}

	if selected["b"] {
		b, err := h.prepareDBScenario(opts)
		if err != nil {
			return fmt.Errorf("prepare b: %w", err)
		}
		scenarios = append(scenarios, b)
	}

	results := make([]scenarioResult, 0, len(scenarios))
	for _, item := range scenarios {
		result := h.measureScenario(item, opts.warmup, opts.runs, opts.recovery)
		results = append(results, *result)
		if item.Cleanup != nil {
			item.Cleanup()
		}
	}
	resultByID := make(map[string]*scenarioResult, len(results))
	for index := range results {
		resultByID[results[index].ID] = &results[index]
	}
	for index := range results {
		var reference *scenarioResult
		if results[index].ReferenceID != "" {
			reference = resultByID[results[index].ReferenceID]
		}
		evaluateScenario(&results[index], reference, h.worker.startup)
	}

	outputPath := opts.out
	if outputPath == "" {
		outputPath = filepath.Join(root, "bench/pipeline/results/raw",
			"pipeline-"+time.Now().UTC().Format("20060102T150405Z")+".json")
	} else if !filepath.IsAbs(outputPath) {
		outputPath = filepath.Join(root, outputPath)
	}
	reportValue := report{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Environment: collectEnvironment(root, workerBin, h.worker.startup,
			opts.mysqlJDBC != "" || opts.postgresJDBC != ""),
		Config: reportConfig{
			WarmupRuns:      opts.warmup,
			MeasuredRuns:    opts.runs,
			RecoveryEnabled: opts.recovery,
			DataDir:         dataDir,
			MySQLJDBC:       opts.mysqlJDBC,
			PostgresJDBC:    opts.postgresJDBC,
		},
		Scenarios: results,
		Notes: []string{
			"Targets are design goals from issue #12, not external commitments.",
			"rows/s uses PipelineRun writeRecords divided by the HTTP-to-terminal wall clock.",
			"worker RSS is sampled every " + rssSampleInterval().String() + " during a run; etl-server RSS includes the benchmark process.",
			"Recovery disables the source (file rename or bench_source rename), waits for a failed run, restores it, and measures until the rerun succeeds.",
		},
	}
	if err := writeReport(outputPath, reportValue); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	csvPath := strings.TrimSuffix(outputPath, filepath.Ext(outputPath)) + ".csv"
	if err := writeCSV(csvPath, results); err != nil {
		return fmt.Errorf("write csv: %w", err)
	}

	printReport(reportValue)
	fmt.Printf("json: %s\n", outputPath)
	fmt.Printf("csv:  %s\n", csvPath)
	return nil
}

func parseScenarios(value string) (map[string]bool, error) {
	selected := map[string]bool{}
	for _, part := range strings.Split(value, ",") {
		key := strings.ToLower(strings.TrimSpace(part))
		switch key {
		case "":
			continue
		case "a", "b", "c":
			selected[key] = true
		default:
			return nil, fmt.Errorf("unknown scenario %q (want a, b or c)", key)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("no scenarios selected")
	}
	return selected, nil
}

func generateSelectedDatasets(dataDir string, selected map[string]bool, regenerate bool) error {
	if selected["a"] {
		for _, rows := range []int{10_000, 100_000} {
			path, size, err := ensureDataset(dataDir, rows, regenerate)
			if err != nil {
				return err
			}
			fmt.Printf("dataset: %s (%d bytes)\n", path, size)
		}
	}
	if selected["c"] || selected["b"] {
		path, size, err := ensureDataset(dataDir, 1_000_000, regenerate)
		if err != nil {
			return err
		}
		fmt.Printf("dataset: %s (%d bytes)\n", path, size)
	}
	return nil
}
