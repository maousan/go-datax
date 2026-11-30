package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type environment struct {
	CollectedAt       string  `json:"collectedAt"`
	OS                string  `json:"os"`
	Arch              string  `json:"arch"`
	CPUModel          string  `json:"cpuModel"`
	CPUCores          int     `json:"cpuCores"`
	RAMBytes          uint64  `json:"ramBytes"`
	GoVersion         string  `json:"goVersion"`
	GitCommit         string  `json:"gitCommit"`
	DockerVersion     string  `json:"dockerVersion,omitempty"`
	WorkerBinary      string  `json:"workerBinary"`
	WorkerStartupMS   float64 `json:"workerStartupMs"`
	RSSSampleInterval string  `json:"rssSampleInterval"`
}

type report struct {
	GeneratedAt string           `json:"generatedAt"`
	Environment environment      `json:"environment"`
	Config      reportConfig     `json:"config"`
	Scenarios   []scenarioResult `json:"scenarios"`
	Comparisons []targetCheck    `json:"comparisons,omitempty"`
	Notes       []string         `json:"notes"`
}

type reportConfig struct {
	WarmupRuns      int    `json:"warmupRuns"`
	MeasuredRuns    int    `json:"measuredRuns"`
	RecoveryEnabled bool   `json:"recoveryEnabled"`
	DataDir         string `json:"dataDir"`
	MySQLJDBC       string `json:"mysqlJdbc,omitempty"`
	PostgresJDBC    string `json:"postgresJdbc,omitempty"`
}

func collectEnvironment(root, workerBin string, startup time.Duration, checkDocker bool) environment {
	osName, cpuModel, ramBytes := hostDetails()
	docker := ""
	if checkDocker {
		docker = dockerVersion()
	}
	return environment{
		CollectedAt:       time.Now().UTC().Format(time.RFC3339),
		OS:                osName,
		Arch:              runtime.GOARCH,
		CPUModel:          cpuModel,
		CPUCores:          runtime.NumCPU(),
		RAMBytes:          ramBytes,
		GoVersion:         runtime.Version(),
		GitCommit:         gitValue(root, "rev-parse", "HEAD"),
		DockerVersion:     docker,
		WorkerBinary:      workerBin,
		WorkerStartupMS:   float64(startup.Microseconds()) / 1000,
		RSSSampleInterval: rssSampleInterval().String(),
	}
}

func hostDetails() (string, string, uint64) {
	if runtime.GOOS == "windows" {
		out, err := exec.Command("powershell", "-NoProfile", "-Command",
			`[Console]::OutputEncoding=[System.Text.Encoding]::UTF8; `+
				`Write-Output (Get-CimInstance Win32_OperatingSystem).Caption; `+
				`Write-Output (Get-CimInstance Win32_Processor | Select-Object -First 1).Name; `+
				`Write-Output (Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory`).Output()
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(lines) >= 3 {
				ram, _ := strconv.ParseUint(strings.TrimSpace(lines[2]), 10, 64)
				return strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1]), ram
			}
		}
		return "", "", 0
	}
	if raw, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		cpu := ""
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "model name") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					cpu = strings.TrimSpace(parts[1])
					break
				}
			}
		}
		osName := ""
		if pretty, err := os.ReadFile("/etc/os-release"); err == nil {
			for _, line := range strings.Split(string(pretty), "\n") {
				if strings.HasPrefix(line, "PRETTY_NAME=") {
					osName = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
					break
				}
			}
		}
		var ram uint64
		if meminfo, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(meminfo), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						kb, _ := strconv.ParseUint(fields[1], 10, 64)
						ram = kb * 1024
					}
					break
				}
			}
		}
		return osName, cpu, ram
	}
	return runtime.GOOS, "", 0
}

func gitValue(root string, args ...string) string {
	command := exec.Command("git", args...)
	command.Dir = root
	out, err := command.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func dockerVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "version", "--format", "{{.Server.Version}}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func writeReport(path string, value report) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(encoded, '\n'), 0o644)
}

func writeCSV(path string, scenarios []scenarioResult) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	if err := writer.Write([]string{
		"scenario", "status", "rows", "transforms", "median_wall_seconds",
		"median_rows_per_second", "peak_worker_rss_mib", "peak_server_rss_mib",
		"median_worker_cpu_percent", "recovery_seconds", "skip_reason", "failure_reason",
	}); err != nil {
		return err
	}
	for _, scenario := range scenarios {
		recovery := ""
		if scenario.Recovery != nil && scenario.Recovery.Status == "measured" {
			recovery = fmt.Sprintf("%.3f", scenario.Recovery.RecoverySeconds)
		}
		if err := writer.Write([]string{
			scenario.ID,
			scenario.Status,
			strconv.FormatInt(scenario.Rows, 10),
			strconv.Itoa(scenario.Transforms),
			fmt.Sprintf("%.3f", scenario.Summary.MedianWallSeconds),
			fmt.Sprintf("%.0f", scenario.Summary.MedianRowsPerSecond),
			fmt.Sprintf("%.1f", float64(scenario.Summary.PeakWorkerRSSBytes)/(1<<20)),
			fmt.Sprintf("%.1f", float64(scenario.Summary.PeakServerRSSBytes)/(1<<20)),
			fmt.Sprintf("%.1f", scenario.Summary.MedianWorkerCPUPercent),
			recovery,
			scenario.SkipReason,
			scenario.FailureReason,
		}); err != nil {
			return err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return err
	}
	return file.Close()
}

func printReport(value report) {
	fmt.Printf("go-datax ETL benchmark  %s\n", value.GeneratedAt)
	fmt.Printf("host: %s / %s / %d cores / %s RAM\n",
		value.Environment.OS,
		value.Environment.CPUModel,
		value.Environment.CPUCores,
		formatGiB(value.Environment.RAMBytes),
	)
	fmt.Printf("go: %s  commit: %s  worker startup: %.0fms\n",
		value.Environment.GoVersion,
		shortCommit(value.Environment.GitCommit),
		value.Environment.WorkerStartupMS,
	)
	fmt.Println()
	fmt.Printf("%-6s %-9s %10s %12s %12s %12s %10s %10s\n",
		"id", "status", "wall(s)", "rows/s", "worker(RSS)", "server(RSS)", "recovery", "checks")
	for _, scenario := range value.Scenarios {
		recovery := "-"
		if scenario.Recovery != nil && scenario.Recovery.Status == "measured" {
			recovery = fmt.Sprintf("%.2fs", scenario.Recovery.RecoverySeconds)
		}
		checks := summarizeChecks(scenario.Checks)
		fmt.Printf("%-6s %-9s %10.3f %12.0f %12s %12s %10s %10s\n",
			scenario.ID,
			scenario.Status,
			scenario.Summary.MedianWallSeconds,
			scenario.Summary.MedianRowsPerSecond,
			formatMiB(scenario.Summary.PeakWorkerRSSBytes),
			formatMiB(scenario.Summary.PeakServerRSSBytes),
			recovery,
			checks,
		)
		if scenario.SkipReason != "" {
			fmt.Printf("       %s\n", scenario.SkipReason)
		}
		for _, check := range scenario.Checks {
			fmt.Printf("       [%s] %s: %s (target %s, actual %s)\n",
				check.Status, check.Name, check.Status, check.Target, check.Actual)
		}
	}
	if len(value.Comparisons) > 0 {
		fmt.Println()
		fmt.Println("comparisons:")
		for _, check := range value.Comparisons {
			fmt.Printf("       [%s] %s: target %s, actual %s\n",
				check.Status, check.Name, check.Target, check.Actual)
		}
	}
	fmt.Println()
	fmt.Println("note: targets are design goals, not external commitments.")
}

func summarizeChecks(checks []targetCheck) string {
	if len(checks) == 0 {
		return "-"
	}
	pass, fail, gap := 0, 0, 0
	for _, check := range checks {
		switch check.Status {
		case "pass":
			pass++
		case "fail":
			fail++
		default:
			gap++
		}
	}
	if fail > 0 {
		return fmt.Sprintf("%d pass/%d fail", pass, fail)
	}
	if gap > 0 {
		return fmt.Sprintf("%d pass/%d gap", pass, gap)
	}
	return fmt.Sprintf("%d pass", pass)
}

func formatMiB(bytes uint64) string {
	return fmt.Sprintf("%.1fMiB", float64(bytes)/(1<<20))
}

func formatGiB(bytes uint64) string {
	return fmt.Sprintf("%.1fGiB", float64(bytes)/(1<<30))
}

func shortCommit(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}
