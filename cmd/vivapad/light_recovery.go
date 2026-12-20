package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/text"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/recovery"
	"vivapad/internal/session"
)

const (
	// A checkpoint is attempted only after typing pauses, or at this maximum
	// interval during continuous editing. Both run away from the key path; the
	// disk write itself happens on the journal worker.
	lightRecoveryDebounce    = 800 * time.Millisecond
	lightRecoveryMaxInterval = 30 * time.Second
	lightRecoveryDirectory   = "light-recovery"
	windowRecoveryDirectory  = "window-recovery"
)

// lightRecoveryEntry tracks one lightweight document's checkpoint cadence.
type lightRecoveryEntry struct {
	journal                *lightRecoveryJournal
	path                   string
	lastRevision           uint64
	lastCheckpointRevision uint64
	lastEdit               time.Time
	lastCheckpoint         time.Time
	lastError              string
}

// lightRecoveryJournal serializes checkpoint writes for one document. The UI
// thread only enqueues the latest snapshot; a worker owns the file and the
// potentially slow fsync.
type lightRecoveryJournal struct {
	path        string
	fingerprint recovery.LightFingerprint
	name        string

	updates  chan recovery.LightSnapshot
	quit     chan struct{}
	done     chan struct{}
	stopOnce sync.Once

	mu      sync.Mutex
	writer  *recovery.LightWriter
	lastErr string
}

func newLightRecoveryJournal(path string, fingerprint recovery.LightFingerprint, name string, writer *recovery.LightWriter) *lightRecoveryJournal {
	journal := &lightRecoveryJournal{
		path: path, fingerprint: fingerprint, name: name, writer: writer,
		updates: make(chan recovery.LightSnapshot, 1), quit: make(chan struct{}), done: make(chan struct{}),
	}
	crashguard.Go(journal.run)
	return journal
}

func (journal *lightRecoveryJournal) run() {
	defer close(journal.done)
	for {
		select {
		case snapshot := <-journal.updates:
			journal.checkpoint(snapshot)
		case <-journal.quit:
			// A snapshot submitted just before stop must not be lost; drain the
			// coalescing slot before retiring.
			for {
				select {
				case snapshot := <-journal.updates:
					journal.checkpoint(snapshot)
				default:
					return
				}
			}
		}
	}
}

// submit coalesces to the newest snapshot; an older unsent one is obsolete.
func (journal *lightRecoveryJournal) submit(snapshot recovery.LightSnapshot) {
	select {
	case journal.updates <- snapshot:
		return
	default:
	}
	select {
	case <-journal.updates:
	default:
	}
	select {
	case journal.updates <- snapshot:
	default:
	}
}

func (journal *lightRecoveryJournal) checkpoint(snapshot recovery.LightSnapshot) {
	journal.mu.Lock()
	if journal.writer == nil {
		writer, _, err := recovery.OpenLight(journal.path, journal.fingerprint, journal.name)
		if err != nil {
			journal.lastErr = err.Error()
			journal.mu.Unlock()
			return
		}
		journal.writer = writer
	}
	writer := journal.writer
	journal.mu.Unlock()
	if err := writer.Checkpoint(snapshot); err != nil {
		// Retire the writer rather than appending after a partial frame. The
		// next checkpoint reopens and trims any torn suffix; memory edits stay.
		_ = writer.Close()
		journal.mu.Lock()
		if journal.writer == writer {
			journal.writer = nil
		}
		journal.lastErr = err.Error()
		journal.mu.Unlock()
		return
	}
	journal.mu.Lock()
	journal.lastErr = ""
	journal.mu.Unlock()
}

func (journal *lightRecoveryJournal) LastError() string {
	journal.mu.Lock()
	defer journal.mu.Unlock()
	return journal.lastErr
}

// stop finishes any in-flight checkpoint, then optionally deletes the journal.
func (journal *lightRecoveryJournal) stop(remove bool) {
	journal.stopOnce.Do(func() { close(journal.quit) })
	<-journal.done
	journal.mu.Lock()
	writer := journal.writer
	journal.writer = nil
	journal.mu.Unlock()
	if writer != nil {
		_ = writer.Close()
	}
	if remove {
		_ = recovery.DiscardLight(journal.path)
	}
}

// recoveryRoot is the private directory holding this window's recovery state.
func (state *model) recoveryRoot() string {
	if state.windowRecoveryRoot != "" {
		return state.windowRecoveryRoot
	}
	if state.sessionPath == "" {
		return ""
	}
	return filepath.Dir(state.sessionPath)
}

func (state *model) lightRecoveryDir() string {
	root := state.recoveryRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, lightRecoveryDirectory)
}

// validWindowRecoveryID accepts only the generated hexadecimal directory names,
// never user-controlled path text.
func validWindowRecoveryID(name string) bool {
	if len(name) != 16 {
		return false
	}
	_, err := hex.DecodeString(name)
	return err == nil
}

func newWindowRecoveryID() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err == nil {
		return hex.EncodeToString(raw)
	}
	return fmt.Sprintf("%016x", uint64(time.Now().UnixNano()))
}

// newWindowRecoveryRoot creates an isolated recovery directory for an
// independent window so it can never overwrite the main window's records.
func newWindowRecoveryRoot(sessionPath string) (string, error) {
	base := filepath.Join(filepath.Dir(sessionPath), windowRecoveryDirectory)
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	if err := os.Chmod(base, 0700); err != nil {
		return "", err
	}
	root := filepath.Join(base, newWindowRecoveryID())
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	if err := os.Chmod(root, 0700); err != nil {
		return "", err
	}
	return root, nil
}

// clearWindowRecoveryRoot removes only a directory this process created under
// window-recovery; nothing else can match the generated shape.
func (state *model) clearWindowRecoveryRoot() {
	root := state.windowRecoveryRoot
	if !state.independentWindow || root == "" {
		return
	}
	if filepath.Base(filepath.Dir(root)) != windowRecoveryDirectory || !validWindowRecoveryID(filepath.Base(root)) {
		return
	}
	_ = os.RemoveAll(root)
}

func (state *model) lightSnapshotFor(doc *document.Document) recovery.LightSnapshot {
	selection := doc.Editor.Selection()
	if doc.Editor.Caret() == selection.Start {
		selection.Start, selection.End = selection.End, selection.Start
	}
	mode, selected := state.languages[doc]
	// A live IME preedit is transient and must not enter the journal; the
	// committed text still captures any earlier edits. Selection is clamped by
	// the editor on restore if the preedit moved it.
	content := ""
	if state.provisional.doc == doc {
		content = doc.Editor.CommittedString()
	} else if _, composing := doc.Editor.Composition(); composing {
		content = doc.Editor.CommittedString()
	} else {
		content = state.cachedDocText(doc)
	}
	return recovery.LightSnapshot{
		Name: doc.Name, Path: doc.Path, Content: content,
		Encoding: doc.Encoding(), DiskEncoding: doc.SavedEncoding(),
		LineEnding: doc.LineEnding(), LineEndings: doc.EOLSequence(), DiskDigest: doc.DiskDigest(),
		SelectionStart: selection.Start, SelectionEnd: selection.End,
		Language: mode, LanguageSelected: selected, FoldedHeaders: state.foldHeaders(doc),
		ReadOnly: state.readOnly[doc], Pinned: state.isPinned(doc), TabColor: state.tabColors[doc],
		Pane: state.paneOwner[doc], RTL: doc.RTL, Dirty: doc.Dirty(),
	}
}

// checkpointLightRecovery runs from the maintenance pass: cheap revision checks
// every tick, content snapshots only at the debounce or maximum interval.
func (state *model) checkpointLightRecovery() {
	if state.closingAccepted {
		return
	}
	dir := state.lightRecoveryDir()
	if dir == "" {
		return
	}
	now := time.Now()
	var nextDeadline time.Time
	recordDeadline := func(at time.Time) {
		if nextDeadline.IsZero() || at.Before(nextDeadline) {
			nextDeadline = at
		}
	}
	present := make(map[*document.Document]bool, len(state.lightRecovery)+len(state.space.Documents))
	for _, doc := range state.space.Documents {
		if !doc.Lightweight() || doc.Path == "" {
			continue
		}
		present[doc] = true
		revision := doc.Editor.TrackEdits()
		entry := state.lightRecovery[doc]
		if entry != nil && entry.path != doc.Path {
			state.removeLightRecovery(doc, true)
			entry = nil
		}
		if !doc.Dirty() {
			if entry != nil {
				state.removeLightRecovery(doc, true)
			}
			continue
		}
		if entry == nil {
			fingerprint, err := recovery.ComputeLightFingerprint(doc.Path)
			if err != nil {
				continue
			}
			entry = &lightRecoveryEntry{
				journal: newLightRecoveryJournal(recovery.LightJournalPath(dir, doc.Path), fingerprint, doc.Name, nil),
				path:    doc.Path, lastRevision: revision, lastEdit: now, lastCheckpoint: now,
			}
			if state.lightRecovery == nil {
				state.lightRecovery = make(map[*document.Document]*lightRecoveryEntry)
			}
			state.lightRecovery[doc] = entry
		}
		if revision != entry.lastRevision {
			entry.lastRevision = revision
			entry.lastEdit = now
		}
		if entry.lastCheckpointRevision == revision && !entry.lastCheckpoint.IsZero() {
			continue
		}
		idle := now.Sub(entry.lastEdit) >= lightRecoveryDebounce
		overdue := now.Sub(entry.lastCheckpoint) >= lightRecoveryMaxInterval
		if !idle && !overdue {
			// Schedule a wake at the earliest due time: no further input event
			// may arrive to run another maintenance pass after typing pauses.
			recordDeadline(entry.lastEdit.Add(lightRecoveryDebounce))
			if !entry.lastCheckpoint.IsZero() {
				recordDeadline(entry.lastCheckpoint.Add(lightRecoveryMaxInterval))
			}
			continue
		}
		entry.journal.submit(state.lightSnapshotFor(doc))
		entry.lastCheckpoint, entry.lastCheckpointRevision = now, revision
	}
	if !nextDeadline.IsZero() && (!now.Before(state.lightRecoveryWakeAt) || nextDeadline.Before(state.lightRecoveryWakeAt)) {
		wait := max(time.Millisecond, nextDeadline.Sub(now))
		state.lightRecoveryWakeAt = nextDeadline
		time.AfterFunc(wait, state.invalidator.Invalidate)
	}
	for doc, entry := range state.lightRecovery {
		if !present[doc] {
			state.removeLightRecovery(doc, true)
			continue
		}
		if text := entry.journal.LastError(); text != "" && text != entry.lastError {
			entry.lastError = text
			state.notice = state.tr("Recovery checkpoint failed; unsaved edits remain in memory: ",
				"恢复检查点写入失败；未保存的修改仍在内存中：") + text
			state.invalidator.Invalidate()
		} else if text == "" && entry.lastError != "" {
			entry.lastError = ""
			if strings.HasPrefix(state.notice, state.tr("Recovery checkpoint failed; unsaved edits remain in memory: ", "恢复检查点写入失败；未保存的修改仍在内存中：")) {
				state.notice = ""
			}
		}
	}
}

func (state *model) removeLightRecovery(doc *document.Document, removeFile bool) {
	entry, ok := state.lightRecovery[doc]
	if !ok {
		return
	}
	// Delete even a zero-valued entry so the document-keyed map never leaks a key.
	delete(state.lightRecovery, doc)
	if entry == nil || entry.journal == nil {
		return
	}
	entry.journal.stop(removeFile)
	state.cleanupJournalWindowRoot(entry.journal.path)
}

// cleanupJournalWindowRoot removes a crashed window's directory once its last
// journal is consumed; either window may have adopted that journal.
func (state *model) cleanupJournalWindowRoot(journalPath string) {
	windowRoot := filepath.Dir(filepath.Dir(journalPath))
	if filepath.Base(filepath.Dir(windowRoot)) != windowRecoveryDirectory || !validWindowRecoveryID(filepath.Base(windowRoot)) {
		return
	}
	state.cleanupWindowRecoveryRoot(windowRoot)
}

func (state *model) shutdownLightRecovery(remove bool) {
	state.lightRecoveryWakeAt = time.Time{}
	for doc := range state.lightRecovery {
		state.removeLightRecovery(doc, remove)
	}
}

// lightRecoveryRoots lists this window's own light journal directory and
// directories left behind by crashed independent windows. Every window scans
// the shared window-recovery base, skipping only its own root.
func (state *model) lightRecoveryRoots() []string {
	roots := make([]string, 0, 2)
	if root := state.recoveryRoot(); root != "" {
		roots = append(roots, root)
	}
	if state.sessionPath != "" {
		base := filepath.Join(filepath.Dir(state.sessionPath), windowRecoveryDirectory)
		entries, err := os.ReadDir(base)
		if err != nil {
			return roots
		}
		for _, entry := range entries {
			if entry.IsDir() && validWindowRecoveryID(entry.Name()) {
				root := filepath.Join(base, entry.Name())
				if root != state.recoveryRoot() {
					roots = append(roots, root)
				}
			}
		}
	}
	return roots
}

func (state *model) restoreLightRecovery() int {
	if state.sessionPath == "" {
		return 0
	}
	restored := 0
	for _, root := range state.lightRecoveryRoots() {
		restored += state.restoreLightRecoveryRoot(root)
	}
	if restored > 0 {
		state.notice = fmt.Sprintf("Recovered %d unsaved large document(s)", restored)
	}
	return restored
}

func (state *model) restoreLightRecoveryRoot(root string) int {
	defer state.cleanupWindowRecoveryRoot(root)
	dir := filepath.Join(root, lightRecoveryDirectory)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		state.notice = "Light recovery unavailable: " + err.Error()
		return 0
	}
	restored := 0
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".vplight") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		fingerprint, name, err := recovery.ReadLightHeader(path)
		if err != nil {
			state.notice = "Light recovery unavailable: " + err.Error()
			_ = recovery.RemoveLightLock(path)
			continue
		}
		// The header must name an absolute, canonical path whose hash is this
		// journal name. A crafted journal cannot point elsewhere.
		if !filepath.IsAbs(fingerprint.Path) || filepath.Clean(fingerprint.Path) != fingerprint.Path ||
			recovery.LightJournalPath(dir, fingerprint.Path) != path {
			state.notice = "Light recovery unavailable: invalid journal identity"
			_ = recovery.RemoveLightLock(path)
			continue
		}
		current, err := recovery.ComputeLightFingerprint(fingerprint.Path)
		if err != nil || current != fingerprint {
			state.notice = fmt.Sprintf("Cannot recover %s: original file changed or missing", filepath.Base(fingerprint.Path))
			_ = recovery.RemoveLightLock(path)
			continue
		}
		writer, recovered, err := recovery.OpenLight(path, fingerprint, name)
		if err != nil {
			state.notice = "Light recovery unavailable: " + err.Error()
			continue
		}
		if !recovered.Found {
			// A crash between creating the journal and the first checkpoint has
			// nothing to restore.
			_ = writer.Close()
			_ = recovery.DiscardLight(path)
			continue
		}
		if err := state.restoreLightSnapshot(recovered.Snapshot, writer, path, fingerprint); err != nil {
			_ = writer.Close()
			_ = recovery.RemoveLightLock(path)
			state.notice = "Light recovery unavailable: " + err.Error()
			continue
		}
		restored++
	}
	return restored
}

func (state *model) restoreLightSnapshot(snapshot recovery.LightSnapshot, writer *recovery.LightWriter, journalPath string, fingerprint recovery.LightFingerprint) error {
	if snapshot.Path == "" || snapshot.Path != fingerprint.Path {
		return errors.New("light recovery snapshot does not match its base")
	}
	var doc *document.Document
	for _, existing := range state.space.Documents {
		if existing.Path == fingerprint.Path {
			if existing.Dirty() || existing.OverlayEditing() || state.monitors[existing] != nil {
				return errors.New("close the existing tab before recovering this file")
			}
			doc = existing
			break
		}
	}
	if doc == nil {
		encoding := document.UTF8
		if snapshot.DiskEncoding.IsLegacy() {
			encoding = snapshot.DiskEncoding
		}
		if err := state.space.OpenRecorded(fingerprint.Path, encoding); err != nil {
			return err
		}
		doc = state.space.Current()
		if doc.Path != fingerprint.Path {
			return errors.New("the recovered file redirected to another path")
		}
	}
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	doc.Editor.Insert(snapshot.Content)
	doc.Editor.SetSelection(text.Range{Start: snapshot.SelectionStart, End: snapshot.SelectionEnd})
	doc.Editor.BreakUndoGroup()
	doc.SetEncoding(snapshot.Encoding)
	var warning string
	if err := doc.RestoreLineEndings(snapshot.LineEnding, snapshot.LineEndings); err != nil {
		warning = "Light recovery EOL unavailable: " + err.Error()
	}
	if snapshot.LanguageSelected {
		state.languages[doc] = snapshot.Language
		state.configureCode(doc)
	}
	doc.MarkRecovered()
	doc.RTL = snapshot.RTL
	state.recoveredDocCount++
	if err := state.applyFoldHeaders(doc, snapshot.FoldedHeaders); err != nil && warning == "" {
		warning = "Light recovery fold unavailable: " + err.Error()
	}
	state.readOnly[doc] = snapshot.ReadOnly
	state.pinned[doc] = snapshot.Pinned
	if snapshot.TabColor > 0 {
		state.tabColors[doc] = snapshot.TabColor
	}
	state.paneOwner[doc] = 0
	if _, err := doc.ChangeHistory(); err != nil && warning == "" {
		warning = err.Error()
	}
	if warning != "" {
		state.notice = warning
	}
	revision := doc.Editor.TrackEdits()
	if state.lightRecovery == nil {
		state.lightRecovery = make(map[*document.Document]*lightRecoveryEntry)
	}
	state.lightRecovery[doc] = &lightRecoveryEntry{
		journal: newLightRecoveryJournal(journalPath, fingerprint, doc.Name, writer),
		path:    fingerprint.Path, lastRevision: revision, lastCheckpointRevision: revision,
		lastEdit: time.Now(), lastCheckpoint: time.Now(),
	}
	if !state.splitEnabled && state.documentIndex(state.paneDocs[0]) < 0 {
		state.paneDocs[0] = state.space.Current()
	}
	return nil
}

// cleanupWindowRecoveryRoot removes a consumed independent-window directory only
// when it holds no recovery state worth keeping. A window never removes its own
// active root.
func (state *model) cleanupWindowRecoveryRoot(root string) {
	if root == state.recoveryRoot() || filepath.Base(filepath.Dir(root)) != windowRecoveryDirectory || !validWindowRecoveryID(filepath.Base(root)) {
		return
	}
	if _, err := os.Stat(filepath.Join(root, "recovery.json")); err == nil {
		return
	}
	if _, err := os.Stat(filepath.Join(root, "session-drafts.json")); err == nil {
		return
	}
	if entries, err := os.ReadDir(filepath.Join(root, lightRecoveryDirectory)); err == nil {
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".vplight") {
				return
			}
		}
	}
	_ = os.RemoveAll(root)
}

// restoreCrashedWindowRecoveries restores ordinary (non-lightweight) drafts
// recorded by independent windows that did not shut down cleanly. Both the main
// window and a new independent window run this at startup; a window skips only
// its own recovery root.
func (state *model) restoreCrashedWindowRecoveries() int {
	if state.sessionPath == "" {
		return 0
	}
	base := filepath.Join(filepath.Dir(state.sessionPath), windowRecoveryDirectory)
	entries, err := os.ReadDir(base)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		state.notice = "Window recovery unavailable: " + err.Error()
		return 0
	}
	restored := 0
	for _, entry := range entries {
		if !entry.IsDir() || !validWindowRecoveryID(entry.Name()) {
			continue
		}
		root := filepath.Join(base, entry.Name())
		if root == state.recoveryRoot() {
			continue
		}
		path := filepath.Join(root, "recovery.json")
		stored, exists, err := recovery.LoadExisting(path)
		if !exists {
			continue
		}
		if err != nil {
			state.notice = "Window recovery unavailable: " + err.Error()
			continue
		}
		restored += state.restoreDetachedRecovery(stored)
		_ = recovery.Clear(path)
		_ = session.ClearDrafts(filepath.Join(root, "session-drafts.json"))
	}
	if restored > 0 {
		state.notice = fmt.Sprintf("Recovered %d unsaved document(s) from another window", restored)
	}
	return restored
}

// restoreStartupExtras runs after the ordinary session/recovery restore.
// Every startup mode, including an independent window, scans the shared
// window-recovery base for records left by crashed independent windows; each
// window skips only its own root.
func (state *model) restoreStartupExtras() {
	if state.sessionPath == "" {
		return
	}
	state.restoreCrashedWindowRecoveries()
	state.restoreLightRecovery()
}
