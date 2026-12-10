package main

import (
	"io"
	"strings"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

// Capture editor-owned state on the UI thread before passing readers to workers.
type documentSnapshot struct {
	doc          *document.Document
	path         string
	editor       *text.Editor
	revision     uint64
	baseRevision uint64
	file         *largefile.File
	overlay      *largefile.ObservedOverlay
	value        string
	size         int64
}

func captureDocumentSnapshot(doc *document.Document) documentSnapshot {
	s := documentSnapshot{doc: doc, path: doc.Path, file: doc.LargeFile()}
	if s.file == nil {
		s.editor, s.revision = doc.Editor, doc.Editor.TrackEdits()
		s.value = doc.Editor.CommittedString()
		s.size = int64(len(s.value))
	} else if s.overlay = doc.Overlay(); s.overlay != nil {
		s.revision, s.size = s.overlay.Version(), s.overlay.Len()
	} else {
		p := s.file.Progress()
		s.revision, s.size = p.Revision, p.Size
	}
	if s.file != nil {
		s.baseRevision = s.file.Progress().Revision
	}
	return s
}

func (s documentSnapshot) current() bool {
	return s.currentDocument() && s.currentFile()
}

func (s documentSnapshot) currentDocument() bool {
	if s.doc.Path != s.path || s.doc.LargeFile() != s.file {
		return false
	}
	if s.file == nil {
		return s.doc.Editor == s.editor && s.editor.TrackEdits() == s.revision &&
			!s.editor.CompositionActive()
	}
	if s.doc.Overlay() != s.overlay {
		return false
	}
	if s.overlay != nil {
		return s.overlay.Version() == s.revision
	}
	p := s.file.Progress()
	return p.Revision == s.revision && p.Size == s.size
}

// Disk metadata belongs to the worker when checking an export snapshot.
func (s documentSnapshot) currentFile() bool {
	if s.file == nil {
		return true
	}
	_, err := s.file.Refresh()
	return err == nil && s.file.Progress().Revision == s.baseRevision
}

func (s documentSnapshot) reader() io.ReaderAt {
	if s.file == nil {
		return strings.NewReader(s.value)
	}
	return s
}

func (s documentSnapshot) ReadAt(p []byte, off int64) (int, error) {
	if s.file.Progress().Revision != s.baseRevision {
		return 0, largefile.ErrChanged
	}
	var n int
	var err error
	if s.overlay != nil {
		if s.overlay.Version() != s.revision {
			return 0, largefile.ErrOverlayStaleSearch
		}
		n, err = s.overlay.ReadAt(p, off)
		if s.overlay.Version() != s.revision {
			return n, largefile.ErrOverlayStaleSearch
		}
	} else {
		n, err = s.file.ReadAt(p, off)
	}
	if s.file.Progress().Revision != s.baseRevision {
		return 0, largefile.ErrChanged
	}
	return n, err
}
