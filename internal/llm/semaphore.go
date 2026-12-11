package llm

import (
	"context"
	"sync"
)

// Semaphore limits concurrent LLM calls; freed slots go to the highest-priority waiter first.
type Semaphore struct {
	mu      sync.Mutex
	cap     int
	used    int
	waiters [3][]chan struct{}
}

func NewSemaphore(n int) *Semaphore { return &Semaphore{cap: n} }

// Acquire blocks until a slot is free or ctx is done.
func (s *Semaphore) Acquire(ctx context.Context, p Priority) error {
	if p < Interactive || p > Batch {
		p = Batch
	}
	s.mu.Lock()
	if s.used < s.cap && s.noWaiters() {
		s.used++
		s.mu.Unlock()
		return nil
	}
	ch := make(chan struct{})
	s.waiters[p] = append(s.waiters[p], ch)
	s.mu.Unlock()
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		s.mu.Lock()
		defer s.mu.Unlock()
		for i, w := range s.waiters[p] {
			if w == ch {
				s.waiters[p] = append(s.waiters[p][:i], s.waiters[p][i+1:]...)
				return ctx.Err()
			}
		}
		// Slot was granted concurrently; hand it on.
		s.releaseLocked()
		return ctx.Err()
	}
}

// Release frees a slot.
func (s *Semaphore) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releaseLocked()
}

func (s *Semaphore) releaseLocked() {
	for p := range s.waiters {
		if len(s.waiters[p]) > 0 {
			ch := s.waiters[p][0]
			s.waiters[p] = s.waiters[p][1:]
			close(ch) // slot transfers directly to the waiter
			return
		}
	}
	s.used--
}

func (s *Semaphore) noWaiters() bool {
	return len(s.waiters[0])+len(s.waiters[1])+len(s.waiters[2]) == 0
}

// InUse reports used slots (for health/metrics).
func (s *Semaphore) InUse() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used
}

// Cap returns the capacity.
func (s *Semaphore) Cap() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cap
}

// SetCap changes the capacity (bench only; call before use).
func (s *Semaphore) SetCap(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cap = n
}
