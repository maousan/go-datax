package main

// processStats is the per-sample view of an OS process.
type processStats struct {
	RSSBytes     uint64
	CPUSeconds   float64
	CPUAvailable bool
}
