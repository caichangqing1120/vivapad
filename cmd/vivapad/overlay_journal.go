package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
	"vivapad/internal/crashguard"

	"vivapad/internal/document"
	"vivapad/internal/overlaylog"
)

const overlayQueueCapacity = 64
const overlayShutdownTimeout = 3 * time.Second

type overlayJournalMessage struct {
	record  *overlaylog.Record
	base    *overlaylog.Fingerprint
	baseErr error
	barrier chan error
}

// One worker owns all Writer calls. The bounded FIFO preserves edit/save order.
// Saturation deliberately backpressures the edit callback, outside engine
// locks; a full queue never drops an edit. No timers delay durable writes.
type overlayJournal struct {
	queue         chan overlayJournalMessage
	done          chan struct{}
	gate          sync.Mutex // serializes enqueue with shutdown, never acquired by worker
	closed        bool
	stopOnce      sync.Once
	removeOnClose bool
	removeErr     error
	mu            sync.Mutex
	err           error
	writer        *overlaylog.Writer
	wake          func()
	// appendBatch is the worker's disk operation; overridden only by unit tests
	// to deterministically exercise blocked/failed storage without clock races.
	appendBatch func([]overlaylog.Record) error
}

func newOverlayJournal(w *overlaylog.Writer, wake func()) *overlayJournal {
	j := &overlayJournal{writer: w, queue: make(chan overlayJournalMessage, overlayQueueCapacity), done: make(chan struct{}), wake: wake, appendBatch: w.AppendBatch}
	go j.run()
	return j
}
func (j *overlayJournal) failure() error { j.mu.Lock(); defer j.mu.Unlock(); return j.err }
func (j *overlayJournal) setFailure(err error) {
	j.mu.Lock()
	j.err = err
	j.mu.Unlock()
	if j.wake != nil {
		j.wake()
	}
}
func (j *overlayJournal) enqueue(m overlayJournalMessage) bool {
	j.gate.Lock()
	defer j.gate.Unlock()
	if j.closed {
		return false
	}
	j.queue <- m
	return true
}
func (j *overlayJournal) edit(rec overlaylog.Record) { j.enqueue(overlayJournalMessage{record: &rec}) }
func (j *overlayJournal) saved(fp overlaylog.Fingerprint, err error) {
	j.enqueue(overlayJournalMessage{base: &fp, baseErr: err})
}
func (j *overlayJournal) flush(ctx context.Context) error {
	reply := make(chan error, 1)
	j.gate.Lock()
	if j.closed {
		j.gate.Unlock()
		select {
		case <-j.done:
			return j.failure()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	select {
	case j.queue <- overlayJournalMessage{barrier: reply}:
		j.gate.Unlock()
	case <-ctx.Done():
		j.gate.Unlock()
		return ctx.Err()
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (j *overlayJournal) stop(discard ...bool) {
	j.stopOnce.Do(func() {
		crashguard.Go(func() {
			j.gate.Lock()
			defer j.gate.Unlock()
			if !j.closed {
				j.closed = true
				if len(discard) > 0 {
					j.removeOnClose = discard[0]
				}
				close(j.queue)
			}
		})
	})
}
func (j *overlayJournal) run() {
	defer close(j.done)
	defer func() {
		if err := j.writer.Close(); err != nil {
			j.setFailure(errors.Join(j.failure(), err))
		}
		if j.removeOnClose {
			j.removeErr = j.writer.Remove()
		}
	}()
	var pending *overlayJournalMessage
	for {
		var m overlayJournalMessage
		if pending != nil {
			m = *pending
			pending = nil
		} else {
			var ok bool
			m, ok = <-j.queue
			if !ok {
				return
			}
		}
		switch {
		case m.record != nil:
			records := []overlaylog.Record{*m.record}
			// Drain only edits already available; a control message is a strict fence.
			for len(records) < overlayQueueCapacity {
				select {
				case next, ok := <-j.queue:
					if !ok {
						goto write
					}
					if next.record == nil {
						pending = &next
						goto write
					}
					records = append(records, *next.record)
				default:
					goto write
				}
			}
		write:
			if j.failure() == nil {
				if err := j.appendBatch(records); err != nil {
					j.setFailure(err)
				}
			}
			// On failure keep draining so saving and exit remain usable. The document
			// is explicitly marked recovery-unavailable until a successful saved reset.
		case m.baseErr != nil:
			j.setFailure(m.baseErr)
		case m.base != nil:
			next, err := j.writer.AfterSave(*m.base)
			if next != j.writer {
				j.writer = next
				j.appendBatch = next.AppendBatch
			}
			j.setFailure(err)
		case m.barrier != nil:
			m.barrier <- j.failure()
		}
	}
}

func (state *model) observeOverlayJournalErrors() {
	for doc, j := range state.overlayJournals {
		if err := j.failure(); err != nil {
			state.notice = doc.Name + state.tr(": Recovery unavailable; save your edits: ", "：恢复不可用；请保存修改：") + err.Error()
		}
	}
}

// All queues are closed first, then drained under ONE exit deadline. Slow or
// stuck storage cannot multiply the deadline by the number of open documents.
func (state *model) shutdownOverlayJournals(retire ...bool) {
	if len(state.overlayJournals) == 0 {
		return
	}
	for doc, j := range state.overlayJournals {
		j.stop(len(retire) > 0 && retire[0] && (!doc.Dirty() || state.updates.approved[doc]))
	}
	ctx, cancel := context.WithTimeout(context.Background(), overlayShutdownTimeout)
	defer cancel()
	for _, j := range state.overlayJournals {
		select {
		case <-j.done:
		case <-ctx.Done():
			state.notice = state.tr("Recovery flush timed out; the last edits may be unavailable", "恢复日志刷新超时；最后的修改可能无法恢复")
			return
		}
	}
}

func (state *model) removeOverlayJournal(doc *document.Document) error {
	j := state.overlayJournals[doc]
	if j == nil {
		return nil
	}
	j.stop(true)
	ctx, cancel := context.WithTimeout(context.Background(), overlayShutdownTimeout)
	defer cancel()
	select {
	case <-j.done:
	case <-ctx.Done():
		return ctx.Err()
	}
	// Close precedes deletion on Windows; Writer.Remove checks ownership again.
	err := j.removeErr
	if !j.removeOnClose {
		// A prior shutdown may already have closed this worker. Retire that closed
		// generation off-thread as well, under the same bounded wait.
		reply := make(chan error, 1)
		crashguard.Go(func() { reply <- j.writer.Remove() })
		select {
		case err = <-reply:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	recoveryDir := state.largeRecoveryDir()
	if recoveryDir == "" {
		recoveryDir = filepath.Join(filepath.Dir(state.sessionPath), "large-recovery")
	}
	path := overlaylog.LogPath(recoveryDir, doc.Path)
	if err != nil && !errors.Is(err, overlaylog.ErrLocked) {
		if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
			err = nil
		}
	}
	if err != nil {
		return err
	}
	delete(state.overlayJournals, doc)
	if doc.Overlay() != nil {
		doc.Overlay().SetObserver(nil)
		doc.Overlay().SetSavedObserver(nil)
	}
	return nil
}
