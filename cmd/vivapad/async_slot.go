package main

import (
	"context"
	"sync"
)

// asyncSlot owns one simple task and at most one result. UI code starts, takes,
// and cancels tasks. Workers only publish immutable results. Resource-owning
// callers must clean a rejected Publish result and supply cleanup to Cancel.
// Save transactions intentionally use their existing lifecycle instead.
type asyncSlot[T any] struct {
	mu         sync.Mutex
	generation uint64
	cancel     context.CancelFunc
	value      T
	ready      bool
}

func (s *asyncSlot[T]) Start(cleanup func(T)) (context.Context, uint64) {
	s.mu.Lock()
	s.generation++
	oldCancel, oldValue, oldReady := s.cancel, s.value, s.ready
	var zero T
	s.value, s.ready = zero, false
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	generation := s.generation
	s.mu.Unlock()
	if oldCancel != nil {
		oldCancel()
	}
	if oldReady && cleanup != nil {
		cleanup(oldValue)
	}
	return ctx, generation
}

func (s *asyncSlot[T]) Publish(generation uint64, value T) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != s.generation || s.cancel == nil || s.ready {
		return false
	}
	s.value, s.ready = value, true
	return true
}

func (s *asyncSlot[T]) Take() (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ready := s.value, s.ready
	if ready {
		var zero T
		s.value, s.ready = zero, false
		s.cancel()
		s.cancel = nil
	}
	return value, ready
}

func (s *asyncSlot[T]) Cancel(cleanup func(T)) {
	s.mu.Lock()
	s.generation++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	value, ready := s.value, s.ready
	var zero T
	s.value, s.ready = zero, false
	s.mu.Unlock()
	if ready && cleanup != nil {
		cleanup(value)
	}
}
