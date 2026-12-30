package document

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"weak"

	"github.com/vivaui/viva/text"
	"vivapad/internal/largefile"
)

var (
	LightweightThreshold int64 = 16 << 20
	// LongLineThreshold routes a single very long line through the lightweight
	// editor path before it reaches the platform text engine's full caret table.
	LongLineThreshold        int64 = 4 << 20
	LargeFileThreshold       int64 = 64 << 20
	ErrLargeFileReadOnly           = errors.New("Large File (Read-Only): editing and saving are unavailable")
	ErrOverlaySaveInProgress       = errors.New("large-file save is already in progress")

	// overlayRebasePaths associates each Document that has a pending post-write
	// Rebase with the exact target path committed on disk, without pinning Document.
	overlayRebasePaths sync.Map // map[weak.Pointer[Document]]string

	// Test seam invoked after a streaming Save/SaveAs commits on disk and before OpenSaved/Rebase.
	overlayAfterWriteTestHook func(path string)
)

func (doc *Document) getOverlayRebasePath() string {
	if doc == nil {
		return ""
	}
	v, ok := overlayRebasePaths.Load(weak.Make(doc))
	if !ok {
		return ""
	}
	path, _ := v.(string)
	return path
}

func (doc *Document) setOverlayRebasePath(path string) {
	if doc == nil {
		return
	}
	wp := weak.Make(doc)
	if path == "" {
		overlayRebasePaths.Delete(wp)
		return
	}
	if _, loaded := overlayRebasePaths.Swap(wp, path); !loaded {
		runtime.AddCleanup(doc, func(key weak.Pointer[Document]) {
			overlayRebasePaths.Delete(key)
		}, wp)
	}
}

// OpenLarge opens a recovery base in large-file mode regardless of its size.
func OpenLarge(path string) (*Document, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return openLarge(absolute, nil)
}

func openLarge(path string, selected *Encoding) (*Document, error) {
	if selected != nil {
		return nil, fmt.Errorf("Large File (Read-Only): open without an explicit legacy encoding to use the UTF-8 viewer")
	}
	file, err := largefile.Open(path)
	if err != nil {
		return nil, err
	}
	return &Document{
		Path: path, Name: filepath.Base(path), Editor: text.NewEditor(""), large: file,
		newline: "\n", savedNewline: "\n",
	}, nil
}

// NewLightDraft keeps a recovered large buffer on the lightweight journal
// path without granting it a disk binding to the externally changed source.
func NewLightDraft(name string) *Document {
	doc := newDocument(name, text.NewEditor(""))
	doc.lightweight = true
	doc.Editor.TrackHistory()
	return doc
}

func (doc *Document) Lightweight() bool { return doc.lightweight }

func (doc *Document) LargeFile() *largefile.File { return doc.large }

// EnableOverlayEdit is the sole opt-in switch. It never changes the viewer's
// sparse base index or text.Editor. The application must first stop monitoring
// and obtain confirmation. The base index must already be complete.
func (doc *Document) EnableOverlayEdit() error {
	return doc.EnableOverlayEditObserved(nil)
}

// EnableOverlayEditObserved publishes the editing facade only after setup has
// secured recovery. A setup failure leaves the document in read-only mode.
func (doc *Document) EnableOverlayEditObserved(setup func(*largefile.ObservedOverlay) error) error {
	if doc.OverlaySaving() {
		return ErrOverlaySaveInProgress
	}
	if doc.large == nil {
		return ErrLargeFileReadOnly
	}
	if doc.overlay == nil {
		if !doc.large.Progress().Done {
			return largefile.ErrIndexIncomplete
		}
		observed := largefile.Observe(largefile.NewOverlay(doc.large))
		if err := observed.EnableLineIndex(); err != nil {
			return err
		}
		if err := doc.cacheLargeNewline(observed); err != nil {
			return err
		}
		if setup != nil {
			if err := setup(observed); err != nil {
				return err
			}
		}
		doc.overlay = observed
	}
	return nil
}

func (doc *Document) Overlay() *largefile.ObservedOverlay { return doc.overlay }
func (doc *Document) OverlayEditing() bool                { return doc.overlay != nil }
func (doc *Document) OverlaySaving() bool                 { return doc.overlaySave != nil }

// DisableCleanOverlay returns a successfully saved file to its read-only viewer
// when recovery is unavailable. Never detach an unsaved or in-flight overlay.
func (doc *Document) DisableCleanOverlay() {
	if doc.overlay != nil && !doc.OverlaySaving() && !doc.Dirty() {
		doc.overlay = nil
	}
}

func (doc *Document) LargeContentLen() int64 {
	if doc.overlaySave != nil {
		return doc.overlaySave.length
	}
	if doc.overlay != nil {
		return doc.overlay.Len()
	}
	if doc.large != nil {
		return doc.large.Progress().Size
	}
	return 0
}

// OverlaySave separates background I/O from the UI-owned Document handle swap.
// Begin/Finish, like other Document mutations, belong to the owning/UI thread.
// Call Run exactly once in a worker, then Finish after receiving its completion.
// While pending, Dirty/length use snapshots so painting never waits on Save's
// exclusive overlay lock. Callers must not edit the overlay until Finish.
type OverlaySave struct {
	doc      *Document
	overlay  *largefile.ObservedOverlay
	base     *largefile.File
	next     *largefile.File
	path     string
	saveAs   bool
	dirty    bool
	length   int64
	progress largefile.Progress
	written  bool
	done     bool
	err      error
}

func (doc *Document) BeginOverlaySave() (*OverlaySave, error) {
	if doc.OverlaySaving() {
		return nil, ErrOverlaySaveInProgress
	}
	if doc.large == nil || doc.overlay == nil {
		return nil, ErrLargeFileReadOnly
	}
	reuseCommittedWrite := doc.overlayRebasePending && doc.getOverlayRebasePath() == doc.Path && !doc.overlay.Dirty()
	job := &OverlaySave{doc: doc, overlay: doc.overlay, base: doc.large, path: doc.Path,
		dirty: doc.Dirty(), length: doc.overlay.Len(), written: reuseCommittedWrite, progress: doc.LargeProgress()}
	doc.overlaySave = job
	return job, nil
}

// BeginOverlaySaveAs starts a background streaming save-as into targetPath.
func (doc *Document) BeginOverlaySaveAs(targetPath string) (*OverlaySave, error) {
	if doc.OverlaySaving() {
		return nil, ErrOverlaySaveInProgress
	}
	if doc.large == nil || doc.overlay == nil || targetPath == "" {
		return nil, ErrLargeFileReadOnly
	}
	abs, err := filepath.Abs(targetPath)
	if err != nil {
		return nil, err
	}
	job := &OverlaySave{doc: doc, overlay: doc.overlay, base: doc.large, path: abs, saveAs: true,
		dirty: doc.Dirty(), length: doc.overlay.Len(), progress: doc.LargeProgress()}
	doc.overlaySave = job
	return job, nil
}

func (job *OverlaySave) Run(ctx context.Context) error {
	defer func() { job.done = true }()
	if !job.written {
		if job.saveAs {
			job.err = job.overlay.Overlay.SaveAs(ctx, job.path)
		} else {
			job.err = job.overlay.Overlay.Save(ctx)
		}
		if job.err != nil {
			return job.err
		}
		job.written = true
		if overlayAfterWriteTestHook != nil {
			overlayAfterWriteTestHook(job.path)
		}
	}
	// Once committed, finish adoption even if cancellation arrived after the
	// atomic replacement. A committed save must never be reported as canceled.
	// OpenSaved reuses the streaming line index and digest metadata when the
	// committed file is unchanged, avoiding full-file re-index and re-hash reads.
	job.next, job.err = job.overlay.Overlay.OpenSaved(job.path)
	if job.err == nil {
		job.err = job.overlay.Rebase(job.next)
	}
	if job.err != nil && job.next != nil {
		_ = job.next.Close()
		job.next = nil
	}
	return job.err
}

func (doc *Document) FinishOverlaySave(job *OverlaySave) error {
	if job == nil || doc.overlaySave != job || job.doc != doc || !job.done {
		return errors.New("large-file save has not completed")
	}
	doc.overlaySave = nil
	if job.err == nil {
		doc.overlayRebasePending = false
		doc.setOverlayRebasePath("")
	} else if job.written {
		doc.overlayRebasePending = true
		committedPath := doc.Path
		if job.saveAs {
			committedPath = job.path
		}
		doc.setOverlayRebasePath(committedPath)
	}
	if job.err != nil {
		return job.err
	}
	doc.large = job.next
	if job.saveAs {
		doc.Path = job.path
		doc.Name = filepath.Base(job.path)
	}
	doc.recovered = false
	// Rebase verified the new handle's size, identity and digest and refreshed
	// its info. Close the old base only after adoption, using the existing
	// Windows commitReplacement implementation for open-handle replacement.
	_ = job.base.Close()
	return nil
}

func (doc *Document) saveOverlay(path string) error {
	if doc.overlay == nil {
		return ErrLargeFileReadOnly
	}
	if path != "" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if absolute != doc.Path {
			return ErrLargeFileReadOnly
		}
	}
	job, err := doc.BeginOverlaySave()
	if err != nil {
		return err
	}
	job.Run(context.Background())
	return doc.FinishOverlaySave(job)
}

func (doc *Document) Close() error {
	if doc.OverlaySaving() {
		return ErrOverlaySaveInProgress
	}
	doc.setOverlayRebasePath("")
	if doc.large != nil {
		return doc.large.Close()
	}
	return nil
}

// LargeLineCount and LargeWindow are the only content-mode switch. Read-only
// callers delegate directly to File, preserving its partial-index behavior.
func (doc *Document) LargeLineCount() int {
	if doc.overlaySave != nil {
		return doc.overlaySave.progress.Lines
	}
	if doc.overlay != nil {
		return doc.overlay.LineCount()
	}
	if doc.large != nil {
		return doc.large.Progress().Lines
	}
	return 0
}
func (doc *Document) LargeProgress() largefile.Progress { return doc.LargeViewProgress(nil, nil) }
func (doc *Document) LargeViewProgress(top *int, anchor *largefile.LineAnchor) largefile.Progress {
	if doc.overlaySave != nil {
		return doc.overlaySave.progress
	}
	if doc.overlay == nil {
		return doc.large.Progress()
	}
	p, err := doc.overlay.ViewProgress(context.Background(), top, anchor)
	if err != nil {
		p = largefile.Progress{Lines: doc.overlay.LineCount(), Size: doc.overlay.Len(), Done: true, Err: err}
	}
	return p
}
func (doc *Document) LargeWindow(first, count, focusLine int, focusOffset int64, focusEnd ...int64) ([]largefile.Line, error) {
	if doc.overlay != nil {
		return doc.overlay.Window(context.Background(), first, count, focusLine, focusOffset, focusEnd...)
	}
	return doc.large.Window(first, count, focusLine, focusOffset, focusEnd...)
}

// Overlay P1 hard-clips lines; existing read-only segment navigation is retained.
func (doc *Document) LargeNavigableEnd(line largefile.Line) int64 {
	if doc.overlay != nil {
		return line.DisplayOffset + int64(len(line.Text))
	}
	return line.EndOffset
}

// LargeViewportWindow also binds a viewport anchor after navigation/clamping.
func (doc *Document) LargeViewportWindow(anchor *largefile.LineAnchor, first, count, focusLine int, focusOffset int64, focusEnd ...int64) ([]largefile.Line, error) {
	if doc.overlay != nil {
		return doc.overlay.WindowAnchored(context.Background(), anchor, first, count)
	}
	return doc.large.Window(first, count, focusLine, focusOffset, focusEnd...)
}

// LargeNewline samples at most the first 64 KiB of the base once. The first LF
// chooses CRLF or LF; files without LF use LF. Edits and rebases keep this choice.
func (doc *Document) LargeNewline() string { return doc.largeNewline }

func (doc *Document) cacheLargeNewline(o *largefile.ObservedOverlay) error {
	if doc.largeNewline != "" {
		return nil
	}
	data := make([]byte, min(int64(64<<10), o.Len()))
	if len(data) > 0 {
		if _, err := o.ReadAt(data, 0); err != nil {
			return err
		}
	}
	doc.largeNewline = "\n"
	if i := bytes.IndexByte(data, '\n'); i > 0 && data[i-1] == '\r' {
		doc.largeNewline = "\r\n"
	}
	return nil
}
