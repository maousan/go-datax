//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	psapi                 = syscall.NewLazyDLL("psapi.dll")
	procOpenProcess       = kernel32.NewProc("OpenProcess")
	procCloseHandle       = kernel32.NewProc("CloseHandle")
	procGetProcessTimes   = kernel32.NewProc("GetProcessTimes")
	procGetProcessMemory  = psapi.NewProc("GetProcessMemoryInfo")
	processQueryLimited   = uintptr(0x1000)
	processMemoryCounters = uint32(unsafe.Sizeof(rawProcessMemoryCounters{}))
)

type rawProcessMemoryCounters struct {
	Cb                      uint32
	PageFaultCount          uint32
	PeakWorkingSetSize      uintptr
	WorkingSetSize          uintptr
	QuotaPeakPagedPoolUsage uintptr
	QuotaPagedPoolUsage     uintptr
	QuotaPeakNonPagedPool   uintptr
	QuotaNonPagedPoolUsage  uintptr
	PagefileUsage           uintptr
	PeakPagefileUsage       uintptr
}

type rawFileTime struct {
	LowDateTime  uint32
	HighDateTime uint32
}

// readProcessStats returns the current working set and cumulative CPU time.
func readProcessStats(pid int) (processStats, error) {
	handle, _, callErr := procOpenProcess.Call(processQueryLimited, 0, uintptr(pid))
	if handle == 0 {
		return processStats{}, fmt.Errorf("OpenProcess(%d): %v", pid, callErr)
	}
	defer procCloseHandle.Call(handle)

	var counters rawProcessMemoryCounters
	counters.Cb = processMemoryCounters
	ok, _, callErr := procGetProcessMemory.Call(
		handle,
		uintptr(unsafe.Pointer(&counters)),
		uintptr(counters.Cb),
	)
	if ok == 0 {
		return processStats{}, fmt.Errorf("GetProcessMemoryInfo(%d): %v", pid, callErr)
	}

	var creation, exit, kernel, user rawFileTime
	ok, _, callErr = procGetProcessTimes.Call(
		handle,
		uintptr(unsafe.Pointer(&creation)),
		uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if ok == 0 {
		return processStats{}, fmt.Errorf("GetProcessTimes(%d): %v", pid, callErr)
	}

	return processStats{
		RSSBytes:     uint64(counters.WorkingSetSize),
		CPUSeconds:   fileTimeSeconds(kernel) + fileTimeSeconds(user),
		CPUAvailable: true,
	}, nil
}

func fileTimeSeconds(value rawFileTime) float64 {
	ticks := uint64(value.HighDateTime)<<32 | uint64(value.LowDateTime)
	return float64(ticks) / 1e7
}
