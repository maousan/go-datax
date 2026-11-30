package main

import (
	"sync"
	"sync/atomic"
	"time"
)

// rssSampler polls a process working set while a run is in flight and keeps the
// highest observed value. Long-lived worker processes make the OS high-water
// mark useless for per-run numbers, so this samples instead.
type rssSampler struct {
	pid    int
	peak   atomic.Uint64
	stop   chan struct{}
	done   chan struct{}
	closed sync.Once
}

func startRSSSampler(pid int, interval time.Duration) *rssSampler {
	sampler := &rssSampler{
		pid:  pid,
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	sampler.sample()
	go func() {
		defer close(sampler.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				sampler.sample()
			case <-sampler.stop:
				return
			}
		}
	}()
	return sampler
}

func (s *rssSampler) sample() {
	stats, err := readProcessStats(s.pid)
	if err != nil {
		return
	}
	for {
		current := s.peak.Load()
		if stats.RSSBytes <= current {
			return
		}
		if s.peak.CompareAndSwap(current, stats.RSSBytes) {
			return
		}
	}
}

// stopAndPeak stops sampling and returns the peak RSS in bytes.
func (s *rssSampler) stopAndPeak() uint64 {
	s.closed.Do(func() { close(s.stop) })
	<-s.done
	return s.peak.Load()
}
