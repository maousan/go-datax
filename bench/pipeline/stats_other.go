//go:build !windows && !linux

package main

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// readProcessStats falls back to ps on platforms without a native probe.
// CPU time is unavailable, so callers report a gap for CPU-derived targets.
func readProcessStats(pid int) (processStats, error) {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return processStats{}, fmt.Errorf("ps pid %d: %w", pid, err)
	}
	kb, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return processStats{}, fmt.Errorf("parse ps rss: %w", err)
	}
	return processStats{RSSBytes: kb * 1024}, nil
}
