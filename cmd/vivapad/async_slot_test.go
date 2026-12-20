package main

import (
	"context"
	"sync"
	"testing"
)

func TestAsyncSlotCancelAndReplacement(t *testing.T) {
	var slot asyncSlot[int]
	ctx, old := slot.Start(nil)
	_, current := slot.Start(nil)
	if ctx.Err() != context.Canceled {
		t.Fatal("replacement did not cancel")
	}
	if slot.Publish(old, 1) {
		t.Fatal("accepted old result")
	}
	if !slot.Publish(current, 2) {
		t.Fatal("rejected current result")
	}
	if value, ok := slot.Take(); !ok || value != 2 {
		t.Fatalf("got %d %v", value, ok)
	}
	if _, ok := slot.Take(); ok {
		t.Fatal("consumed twice")
	}
	slot.Cancel(nil)
}

func TestAsyncSlotConcurrentCleanup(t *testing.T) {
	for i := 0; i < 100; i++ {
		var slot asyncSlot[int]
		_, gen := slot.Start(nil)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !slot.Publish(gen, 1) {
				return
			}
		}()
		slot.Cancel(func(v int) {
			if v != 1 {
				t.Errorf("cleanup %d", v)
			}
		})
		wg.Wait()
		if _, ok := slot.Take(); ok {
			t.Fatal("canceled result survived")
		}
	}
}

func TestAsyncSlotReplacementCleansReadyResult(t *testing.T) {
	var slot asyncSlot[int]
	_, gen := slot.Start(nil)
	slot.Publish(gen, 42)
	cleaned := 0
	slot.Start(func(value int) { cleaned = value })
	if cleaned != 42 {
		t.Fatalf("ready result leaked %d", cleaned)
	}
	slot.Cancel(nil)
}
