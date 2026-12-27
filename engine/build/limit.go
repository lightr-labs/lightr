package build

import (
	"context"
	"strconv"
	"sync"

	"engine/core"
)

// Limits holds global on-server build resource guardrails read from settings.
type Limits struct {
	MaxConcurrent int     `json:"max_concurrent_builds"`
	TimeoutSec    int     `json:"build_timeout_sec"`
	MemoryMB      int     `json:"build_memory_mb"`
	CPUs          float64 `json:"build_cpus"`
}

func DefaultLimits() Limits {
	return Limits{MaxConcurrent: 1, TimeoutSec: 1800}
}

func LoadLimits(ctx context.Context, db *core.DB) Limits {
	l := DefaultLimits()
	if db == nil {
		return l
	}
	getI := func(k string, dst *int) {
		if s, err := db.GetSetting(ctx, k); err == nil {
			if v, err := strconv.Atoi(s.Value); err == nil && v > 0 {
				*dst = v
			}
		}
	}
	getI("max_concurrent_builds", &l.MaxConcurrent)
	getI("build_timeout_sec", &l.TimeoutSec)
	getI("build_memory_mb", &l.MemoryMB)
	if s, err := db.GetSetting(ctx, "build_cpus"); err == nil {
		if v, err := strconv.ParseFloat(s.Value, 64); err == nil && v > 0 {
			l.CPUs = v
		}
	}
	return l
}

// Semaphore bounds concurrent builds globally while allowing dynamic limit changes.
type Semaphore struct {
	mu      sync.Mutex
	inUse   int
	waiters []chan struct{}
}

func NewSemaphore() *Semaphore {
	return &Semaphore{}
}

func (s *Semaphore) Acquire(ctx context.Context, limit int) (func(), error) {
	if limit <= 0 {
		limit = 1
	}
	for {
		s.mu.Lock()
		if s.inUse < limit {
			s.inUse++
			s.mu.Unlock()
			var once sync.Once
			return func() {
				once.Do(s.release)
			}, nil
		}
		ch := make(chan struct{})
		s.waiters = append(s.waiters, ch)
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			s.mu.Lock()
			for i, w := range s.waiters {
				if w == ch {
					s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
					break
				}
			}
			s.mu.Unlock()
			return nil, ctx.Err()
		case <-ch:
		}
	}
}

// ActiveCount returns the number of builds currently holding a semaphore slot.
func (s *Semaphore) ActiveCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inUse
}

// IsActive reports whether any on-server build is currently running.
func (s *Semaphore) IsActive() bool {
	return s.ActiveCount() > 0
}

func (s *Semaphore) release() {
	s.mu.Lock()
	if s.inUse > 0 {
		s.inUse--
	}
	// Wake waiting goroutines so one claims the freed slot against its current limit.
	waiters := s.waiters
	s.waiters = nil
	s.mu.Unlock()
	for _, ch := range waiters {
		close(ch)
	}
}
