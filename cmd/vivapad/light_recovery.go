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
	"vivapad/internal/privatejson"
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
	submitted              bool
	encoding               document.Encoding
	lineEnding             document.LineEnding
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
	wake    func()
	owned   bool
}

func (state *model) newLightRecoveryJournal(path string, fingerprint recovery.LightFingerprint, name string, writer *recovery.LightWriter) *lightRecoveryJournal {
	journal := &lightRecoveryJournal{
		path: path, fingerprint: fingerprint, name: name, writer: writer, owned: writer != nil, wake: state.invalidator.Invalidate,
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
	defer journal.wake()
	journal.mu.Lock()
	if journal.writer == nil {
		writer, _, err := recovery.OpenLight(journal.path, journal.fingerprint, journal.name)
		if err != nil {
			journal.lastErr = err.Error()
			journal.mu.Unlock()
			return
		}
		journal.writer = writer
		journal.owned = true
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
		if remove {
			_ = writer.Remove()
		} else {
			_ = writer.Close()
		}
	} else if remove && journal.owned {
		_ = recovery.DiscardLight(journal.path)
	}
}

// recoveryRoot is the private directory holding this window's recovery state.
func (state *model) recoveryRoot() string {
	if state.windowRecoveryRoot != "" {
		return state.windowRecoveryRoot
	}
	if state.independentWindow || state.sessionPath == "" {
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
func newWindowRecoveryRoot(sessionPath string) (string, *privatejson.FileLock, error) {
	base := filepath.Join(filepath.Dir(sessionPath), windowRecoveryDirectory)
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", nil, err
	}
	if info, err := os.Lstat(base); err != nil || !info.IsDir() {
		return "", nil, errors.New("invalid window recovery directory")
	}
	if err := os.Chmod(base, 0700); err != nil {
		return "", nil, err
	}
	root := filepath.Join(base, newWindowRecoveryID())
	// Acquire before publishing the directory. The lock lives outside it, so
	// Windows can also remove a consumed directory while ownership is exclusive.
	lock, err := privatejson.AcquireLock(root)
	if err != nil {
		return "", nil, err
	}
	if err := os.Mkdir(root, 0700); err != nil {
		_ = lock.Release()
		return "", nil, err
	}
	return root, lock, nil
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
	_ = state.windowRecoveryLock.Release()
	state.windowRecoveryLock = nil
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

// A conflict draft may still own the journal of the same disk path. Give
// every new buffer its own record, while accepting pre-upgrade names.
func newLightJournalPath(dir, path string) string {
	base := recovery.LightJournalPath(dir, path)
	return strings.TrimSuffix(base, ".vplight") + "-" + newWindowRecoveryID() + ".vplight"
}

func validLightJournalPath(dir, source, path string) bool {
	base := recovery.LightJournalPath(dir, source)
	if path == base {
		return true
	}
	id, ok := strings.CutPrefix(path, strings.TrimSuffix(base, ".vplight")+"-")
	if !ok {
		return false
	}
	id, ok = strings.CutSuffix(id, ".vplight")
	return ok && validWindowRecoveryID(id)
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
		if !doc.Lightweight() || (doc.Path == "" && state.lightRecovery[doc] == nil) {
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
				// Still checkpoint a deleted or inaccessible source. A negative size
				// cannot match a future disk file, so replay will detach the draft.
				fingerprint = recovery.LightFingerprint{Path: doc.Path, Size: -1}
			}
			entry = &lightRecoveryEntry{
				journal: state.newLightRecoveryJournal(newLightJournalPath(dir, doc.Path), fingerprint, doc.Name, nil),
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
		if entry.submitted && entry.lastCheckpointRevision == revision && entry.encoding == doc.Encoding() && entry.lineEnding == doc.LineEnding() && !entry.lastCheckpoint.IsZero() {
			if entry.journal.LastError() == "" {
				continue
			}
			retry := entry.lastCheckpoint.Add(lightRecoveryMaxInterval)
			if now.Before(retry) {
				recordDeadline(retry)
				continue
			}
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
		snapshot := state.lightSnapshotFor(doc)
		// A detached draft retains the journal identity but has no disk digest.
		// It must never regain a writable path just because the file reappears.
		snapshot.Path = entry.journal.fingerprint.Path
		entry.journal.submit(snapshot)
		entry.submitted, entry.encoding, entry.lineEnding = true, snapshot.Encoding, snapshot.LineEnding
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
	if !remove {
		_ = state.windowRecoveryLock.Release()
		state.windowRecoveryLock = nil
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
			!validLightJournalPath(dir, fingerprint.Path, path) {
			state.notice = "Light recovery unavailable: invalid journal identity"
			_ = recovery.RemoveLightLock(path)
			continue
		}
		current, err := recovery.ComputeLightFingerprint(fingerprint.Path)
		baseMatches := err == nil && current == fingerprint
		writer, recovered, err := recovery.OpenLight(path, fingerprint, name)
		if err != nil {
			state.notice = "Light recovery unavailable: " + err.Error()
			continue
		}
		if !recovered.Found {
			// A crash between creating the journal and the first checkpoint has
			// nothing to restore.
			_ = writer.Remove()
			continue
		}
		if err := state.restoreLightSnapshot(recovered.Snapshot, writer, path, fingerprint, baseMatches); err != nil {
			_ = writer.Close()
			_ = recovery.RemoveLightLock(path)
			state.notice = "Light recovery unavailable: " + err.Error()
			continue
		}
		restored++
	}
	return restored
}

func (state *model) restoreLightSnapshot(snapshot recovery.LightSnapshot, writer *recovery.LightWriter, journalPath string, fingerprint recovery.LightFingerprint, baseMatches bool) error {
	if snapshot.Path == "" || snapshot.Path != fingerprint.Path {
		return errors.New("light recovery snapshot does not match its base")
	}
	var doc *document.Document
	if baseMatches && snapshot.DiskDigest != "" {
		// The sampling fingerprint may have been taken after an external edit.
		// Only the full digest and decoder captured at open identify the bytes
		// this draft actually came from. Never replace an already dirty tab.
		encoding := document.UTF8
		if snapshot.DiskEncoding.IsLegacy() {
			encoding = snapshot.DiskEncoding
		}
		if err := state.space.OpenRecorded(fingerprint.Path, encoding); err == nil {
			candidate := state.space.Current()
			if candidate.Path == fingerprint.Path && candidate.Lightweight() && !candidate.Dirty() && state.monitors[candidate] == nil &&
				candidate.DiskDigest() == snapshot.DiskDigest && candidate.SavedEncoding() == snapshot.DiskEncoding {
				doc = candidate
			}
		}
	}
	if doc == nil {
		doc = document.NewLightDraft("Recovered " + filepath.Base(fingerprint.Path))
		state.space.AddRecovered(doc)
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
		journal: state.newLightRecoveryJournal(journalPath, fingerprint, doc.Name, writer),
		path:    doc.Path, lastRevision: revision, lastCheckpointRevision: revision, submitted: true, encoding: doc.Encoding(), lineEnding: doc.LineEnding(),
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
	if _, err := os.Stat(filepath.Join(root, "recovery.json")); !errors.Is(err, os.ErrNotExist) {
		return
	}
	if _, err := os.Stat(filepath.Join(root, "session-drafts.json")); !errors.Is(err, os.ErrNotExist) {
		return
	}
	if entries, err := os.ReadDir(filepath.Join(root, lightRecoveryDirectory)); err == nil {
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".vplight") {
				return
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return
	}
	_ = os.RemoveAll(root)
}

// restoreWindowDrafts runs while holding the abandoned window's lock. A
// second crash must find a durable copy before the old record is consumed.
func (state *model) restoreWindowDrafts(root string) (int, error) {
	path := filepath.Join(root, "recovery.json")
	stored, exists, err := recovery.LoadExisting(path)
	if err != nil || !exists {
		return 0, err
	}
	if state.recoveryWriter == nil {
		return 0, errors.New("no local recovery writer")
	}
	restored := state.restoreDetachedRecovery(stored)
	if restored > 0 {
		current := state.currentRecovery()
		if err := recovery.Save(state.recoveryPath, current); err != nil {
			return restored, err
		}
		state.lastRecovery = current
	}
	if err := recovery.Clear(path); err != nil {
		return restored, err
	}
	return restored, session.ClearDrafts(filepath.Join(root, "session-drafts.json"))
}

func (state *model) restoreStartupExtras() {
	if state.sessionPath == "" || state.recoveryRoot() == "" {
		return
	}
	own := state.recoveryRoot()
	ordinary, large := 0, 0
	var warning string
	for _, root := range state.lightRecoveryRoots() {
		if root == own {
			large += state.restoreLightRecoveryRoot(root)
			continue
		}
		// A busy or inaccessible directory belongs to someone else. Do not
		// restore, prune, or even inspect its individual records.
		lock, err := privatejson.AcquireLockTimeout(root, time.Nanosecond)
		if err != nil {
			continue
		}
		n, err := state.restoreWindowDrafts(root)
		ordinary += n
		if err != nil {
			warning = "Window recovery unavailable: " + err.Error()
		}
		large += state.restoreLightRecoveryRoot(root)
		_ = lock.Release()
	}
	if ordinary > 0 {
		state.notice = fmt.Sprintf("Recovered %d unsaved document(s) from another window", ordinary)
	}
	if large > 0 {
		state.notice = fmt.Sprintf("Recovered %d unsaved large document(s)", large)
		for doc := range state.lightRecovery {
			if doc.Path == "" {
				state.notice += state.tr("; original file changed or missing, recovered as a separate draft", "；原文件已更改或丢失，已恢复为独立草稿")
				break
			}
		}
	}
	if warning != "" {
		state.notice = warning
	}
}
