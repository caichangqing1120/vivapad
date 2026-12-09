package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
	"vivapad/internal/overlaylog"
)

type largeRecoveryCandidate struct {
	path string
	base overlaylog.Fingerprint
	err  error
}

var (
	largeRecoverID         = tree.ID(page, "large-recover")
	largeRecoveryDiscardID = tree.ID(page, "large-recovery-discard")
	largeRecoveryKeepID    = tree.ID(page, "large-recovery-keep")
)

func (state *model) largeRecoveryDir() string {
	if state.sessionPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(state.sessionPath), "large-recovery")
}

func (state *model) bindOverlayJournal(doc *document.Document, o *largefile.ObservedOverlay, w *overlaylog.Writer) {
	j := newOverlayJournal(w, state.invalidator.Invalidate)
	if state.overlayJournals == nil {
		state.overlayJournals = make(map[*document.Document]*overlayJournal)
	}
	state.overlayJournals[doc] = j
	o.SetObserver(j.edit)
	o.SetSavedObserver(func() {
		// Called by the save worker, after Rebase. Sampling therefore never happens
		// in an edit callback or on the painting thread.
		j.saved(o.Fingerprint())
	})
}

func (state *model) enableOverlayJournal(doc *document.Document) error {
	if doc.OverlayEditing() {
		return nil
	}
	if journal := state.overlayJournals[doc]; journal != nil {
		select {
		case <-journal.done:
			delete(state.overlayJournals, doc)
		default:
			return fmt.Errorf("previous recovery journal is still closing")
		}
	}
	// Models embedded without session storage still need a real recovery home.
	// Native startup refuses editing if session storage is unavailable. This
	// transient configuration branch is for sessionless embedders
	// and in-memory Drivers, and never writes to the user's real configuration.
	if state.sessionPath == "" {
		if state.overlaySessionRequired {
			return fmt.Errorf("session configuration directory unavailable")
		}
		dir, err := os.MkdirTemp("", "vivapad-session-")
		if err != nil {
			return err
		}
		state.sessionPath = filepath.Join(dir, "session.json")
	}
	dir := state.largeRecoveryDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return err
	}
	return doc.EnableOverlayEditObserved(func(o *largefile.ObservedOverlay) error {
		fp, err := o.Fingerprint()
		if err != nil {
			return err
		}
		w, err := overlaylog.Create(overlaylog.LogPath(dir, fp.Path), fp)
		if err != nil {
			return err
		}
		state.bindOverlayJournal(doc, o, w)
		return nil
	})
}

func (state *model) scanLargeRecovery() {
	dir := state.largeRecoveryDir()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		state.notice = state.tr("Large-file recovery unavailable: ", "大文件恢复不可用：") + err.Error()
		return
	}
	for _, entry := range entries {
		// Never follow subdirectories or symlinks, or scan any other directory.
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".olog") {
			continue
		}
		candidate := largeRecoveryCandidate{path: filepath.Join(dir, entry.Name())}
		candidate.base, candidate.err = overlaylog.ReadHeader(candidate.path)
		if candidate.err == nil {
			if !filepath.IsAbs(candidate.base.Path) || filepath.Clean(candidate.base.Path) != candidate.base.Path || overlaylog.LogPath(dir, candidate.base.Path) != candidate.path {
				candidate.err = overlaylog.ErrInvalidHeader
			} else if err = overlaylog.CheckAvailable(candidate.path, candidate.base); err != nil {
				candidate.err = err
			} else {
				current, e := overlaylog.ComputeFingerprint(candidate.base.Path)
				if e != nil || current != candidate.base {
					candidate.err = overlaylog.ErrBaseChanged
				} else if recovered, e := overlaylog.Replay(candidate.path, candidate.base); e == nil && len(recovered.Records) == 0 {
					// A process killed after editing was enabled but before any edit
					// leaves a journal with no records. There is nothing to restore, so
					// remove it silently instead of asking the user about it. Only a
					// journal whose base still matches is cleaned up; changed or damaged
					// journals are kept for the user to decide.
					if overlaylog.Discard(candidate.path, candidate.base) == nil {
						continue
					}
				}
			}
		}
		state.largeRecovery = append(state.largeRecovery, candidate)
	}
	if len(state.largeRecovery) > 0 {
		state.notice = state.tr("Large-file recovery available", "发现大文件恢复日志")
	}
}

func (state *model) acceptLargeRecovery() {
	if len(state.largeRecovery) == 0 {
		return
	}
	candidate := &state.largeRecovery[0]
	if candidate.err != nil {
		state.notice = state.largeRecoveryMessage(*candidate)
		return
	}
	// Check the actual opened base, not merely the startup scan. Small files are
	// forced into large-file mode without changing global thresholds.
	var doc *document.Document
	var existing *document.Document
	for _, open := range state.space.Documents {
		if open.Path == candidate.base.Path {
			existing = open
			break
		}
	}
	if existing != nil && (existing.Dirty() || existing.OverlayEditing() || state.monitors[existing] != nil) {
		state.notice = state.tr("Close the existing tab before recovering this file", "请先关闭该文件的现有标签，再恢复")
		return
	}
	doc, err := document.OpenLarge(candidate.base.Path)
	if err != nil {
		candidate.err = overlaylog.ErrBaseChanged
		state.notice = state.largeRecoveryMessage(*candidate)
		return
	}
	// This fresh handle has no viewer yet. Finish its index before publishing
	// recovered edits; interactive Enable still refuses unfinished indexes.
	if err = doc.LargeFile().WaitInitialIndex(context.Background()); err != nil {
		_ = doc.Close()
		state.notice = err.Error()
		return
	}
	var writer *overlaylog.Writer
	var recovered *overlaylog.Recovered
	err = doc.EnableOverlayEditObserved(func(o *largefile.ObservedOverlay) error {
		fp, e := o.Fingerprint()
		if e != nil {
			if errors.Is(e, largefile.ErrChanged) {
				return overlaylog.ErrBaseChanged
			}
			return e
		}
		writer, recovered, e = overlaylog.Resume(candidate.path, fp)
		if e != nil {
			return e
		}
		if e = o.Restore(recovered.Records); e != nil {
			_ = writer.Close()
			return e
		}
		state.bindOverlayJournal(doc, o, writer)
		return nil
	})
	if err != nil {
		_ = doc.Close()
		candidate.err = err
		state.notice = state.largeRecoveryMessage(*candidate)
		return
	}
	if existing != nil {
		index := state.documentIndex(existing)
		state.space.Documents[index] = doc
		state.releaseDocument(existing)
		state.rebindClosedDocument(existing)
		state.space.Select(index)
	} else if err = state.space.AddOpened(doc); err != nil {
		// Defensive: preserve the journal if workspace adoption ever refuses it.
		j := state.overlayJournals[doc]
		j.stop()
		<-j.done
		delete(state.overlayJournals, doc)
		_ = doc.Close()
		state.notice = err.Error()
		return
	}
	doc.MarkRecovered()
	doc.LargeFile().SetWake(state.invalidator.Invalidate)
	state.activateOpenedDocument(doc)
	state.largeRecovery = state.largeRecovery[1:]
	state.notice = state.tr("Recovered unsaved large-file edits", "已恢复未保存的大文件修改")
	if recovered.Truncated {
		state.notice = state.tr("Journal tail incomplete; recovered through the last complete edit", "日志末尾不完整，已恢复到最后一条完整编辑")
	}
	state.requestEditorCommandFocus()
}

func (state *model) discardLargeRecovery() {
	if len(state.largeRecovery) == 0 {
		return
	}
	c := state.largeRecovery[0]
	if err := overlaylog.Discard(c.path, c.base); err != nil {
		state.notice = state.tr("Cannot discard recovery: ", "无法丢弃恢复日志：") + err.Error()
		return
	}
	state.largeRecovery = state.largeRecovery[1:]
	state.notice = state.tr("Recovery journal discarded", "已丢弃恢复日志")
}
func (state *model) keepLargeRecovery() {
	if len(state.largeRecovery) > 0 {
		state.largeRecovery = state.largeRecovery[1:]
	}
	state.requestEditorCommandFocus()
}
func (state *model) largeRecoveryMessage(c largeRecoveryCandidate) string {
	switch {
	case errors.Is(c.err, overlaylog.ErrLocked):
		return state.tr("Already in use by another window", "已被另一窗口使用")
	case errors.Is(c.err, overlaylog.ErrBaseChanged):
		return state.tr("Cannot recover (original file changed or missing)", "无法恢复（原文件已变化或不存在）")
	case c.err != nil:
		return state.tr("Recovery unavailable: ", "恢复不可用：") + c.err.Error()
	default:
		return state.tr("Recover unsaved large-file edits?", "恢复未保存的大文件修改？")
	}
}
func (state *model) paintLargeRecovery(canvas *gfx.Canvas, size gfx.Size) {
	c := state.largeRecovery[0]
	colors := state.palette()
	canvas.PushFocusScope(overlayPanelID)
	defer canvas.PopFocusScope()
	canvas.TrapFocus(overlayPanelID)
	canvas.SetEscapeTarget(largeRecoveryKeepID)
	canvas.PushLayer(9)
	canvas.Fill(gfx.Rect{Width: size.Width, Height: size.Height}, gfx.RGBA(0, 0, 0, .25))
	canvas.HitWithOptions(overlayBackdrop, gfx.Rect{Width: size.Width, Height: size.Height}, "Large-file recovery", gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	canvas.PushLayer(10)
	width, height := min(float32(720), size.Width-24), float32(260)
	x, y := (size.Width-width)/2, (size.Height-height)/2
	canvas.RoundedBorder(gfx.Rect{X: x, Y: y, Width: width, Height: height}, 5, 1, colors.border, colors.popup)
	state.interfaceLabel(canvas, state.tr("Large-file recovery", "大文件恢复")+fmt.Sprintf(" (%d)", len(state.largeRecovery)), gfx.Rect{X: x + 20, Y: y + 15, Width: width - 40, Height: 30}, colors.text, 15)
	for i, line := range []string{filepath.Base(c.base.Path), state.largeRecoveryMessage(c), state.tr("Keep preserves the journal for a later restart.", "保留后可在下次启动时继续恢复。")} {
		state.interfaceLabel(canvas, canvas.FitLine(line, 12, gfx.WeightRegular, width-40), gfx.Rect{X: x + 20, Y: y + 55 + float32(i)*32, Width: width - 40, Height: 30}, colors.muted, 12)
	}
	if colors.m5Button(canvas, largeRecoverID, gfx.Rect{X: x + 20, Y: y + height - 46, Width: 110, Height: 30}, state.tr("Recover", "恢复"), c.err != nil) {
		state.acceptLargeRecovery()
	}
	if colors.m5Button(canvas, largeRecoveryDiscardID, gfx.Rect{X: x + 140, Y: y + height - 46, Width: 150, Height: 30}, state.tr("Discard journal", "丢弃日志"), errors.Is(c.err, overlaylog.ErrLocked)) {
		state.discardLargeRecovery()
	}
	if colors.m5Button(canvas, largeRecoveryKeepID, gfx.Rect{X: x + width - 120, Y: y + height - 46, Width: 100, Height: 30}, state.tr("Keep", "保留"), false) {
		state.keepLargeRecovery()
	}
	canvas.PopLayer()
	canvas.PopLayer()
}
