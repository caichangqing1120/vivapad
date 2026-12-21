package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"vivapad/internal/document"
	"vivapad/internal/privilegedsave"
)

func (state *model) announceLargeFileOpen(doc *document.Document, elapsed time.Duration) {
	if doc == nil || doc.LargeFile() == nil {
		return
	}
	if elapsed <= 0 {
		elapsed = 100 * time.Microsecond
	}
	state.ensureDocSession(doc).largeOpenDuration = elapsed
	if doc.LargeContentLen() >= 1<<20 {
		ms := max(0.1, float64(elapsed.Microseconds())/1000.0)
		mb := float64(doc.LargeContentLen()) / (1 << 20)
		state.showToast(fmt.Sprintf(
			state.tr("Opened %.1f MiB large file in %.1f ms", "极速打开 %.1f MiB 大文件（%.1f ms）"),
			mb, ms,
		))
	}
}

func (state *model) openRemembered(path string, encodings map[string]string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = resolved
	}
	if label := encodings[absolute]; label != "" {
		format, ok := document.EncodingFromLabel(label)
		if !ok {
			return fmt.Errorf("unsupported session encoding %q", label)
		}
		return state.openPathOrCompressed(absolute, func(target string) error {
			return state.space.OpenWithEncoding(target, format)
		})
	}
	return state.openPathOrCompressed(absolute, state.space.Open)
}

func (state *model) beginNativePicker() (func(), bool) {
	if state == nil {
		return func() {}, true
	}
	if state.nativePickerActive {
		return nil, false
	}
	state.nativePickerActive = true
	return func() { state.nativePickerActive = false }, true
}

func (state *model) openFilesNative(options app.OpenFileOptions) ([]string, error) {
	done, ok := state.beginNativePicker()
	if !ok {
		return nil, app.ErrCanceled
	}
	defer done()
	picker := app.OpenFiles
	if state != nil && state.openFilesPicker != nil {
		picker = state.openFilesPicker
	}
	return picker(options)
}

func (state *model) saveFileNative(options app.SaveFileOptions) (string, error) {
	return state.saveFileNativeWith(nil, options)
}

func (state *model) saveFileNativeWith(picker func(app.SaveFileOptions) (string, error), options app.SaveFileOptions) (string, error) {
	done, ok := state.beginNativePicker()
	if !ok {
		return "", app.ErrCanceled
	}
	defer done()
	if picker == nil {
		picker = app.SaveFile
	}
	return picker(options)
}

func (state *model) saveFileWithCheckboxNative(options app.SaveFileOptions, checkbox app.SaveFileCheckbox) (app.SaveFileSelection, error) {
	if state == nil || state.saveSessionPicker == nil {
		return app.SaveFileSelection{}, app.ErrUnsupported
	}
	done, ok := state.beginNativePicker()
	if !ok {
		return app.SaveFileSelection{}, app.ErrCanceled
	}
	defer done()
	return state.saveSessionPicker(options, checkbox)
}

func (state *model) openDirectoryNative(options app.OpenDirectoryOptions) (string, error) {
	done, ok := state.beginNativePicker()
	if !ok {
		return "", app.ErrCanceled
	}
	defer done()
	return app.OpenDirectory(options)
}

func (state *model) openFiles() {
	if state.nativePickerActive {
		return
	}
	state.cancelFileCommandComposition(state.space.Current())
	defer state.requestNativeChooserFocus()
	paths, err := state.openFilesNative(app.OpenFileOptions{Title: state.tr("Open", "打开文件"), AllowMultiple: true})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			state.notice = err.Error()
		}
		return
	}
	state.openDocumentPaths(paths)
}

func (state *model) openDocumentPaths(paths []string) bool {
	return state.openDocumentBatch(paths, func(path string) error {
		return state.openPathOrCompressed(path, state.space.OpenInteractive)
	})
}

func (state *model) openDocumentBatch(paths []string, open func(string) error) (opened bool) {
	for _, path := range paths {
		started := time.Now()
		if err := state.openIntoWorkspace(func() error { return open(path) }); err != nil {
			state.notice = err.Error() + state.hexDecodeHint(err)
			state.offerHexForDecodeError(err)
		} else {
			doc := state.space.Current()
			state.announceLargeFileOpen(doc, time.Since(started))
			state.clearHexOfferPath(doc.Path)
			state.applyEditorConfigForDoc(doc)
			// Keep new tabs in the initiating pane until the batch is complete.
			if _, owned := state.paneOwner[doc]; !owned {
				state.showInActivePane(doc)
			}
			state.rememberRecent(doc)
			opened = true
		}
	}
	if opened {
		state.activateOpenedDocument(state.space.Current())
		state.invalidator.Invalidate()
	}
	return opened
}

func (state *model) openFilesWithEncoding(encoding document.Encoding) {
	if state.nativePickerActive {
		return
	}
	state.cancelFileCommandComposition(state.space.Current())
	defer state.requestNativeChooserFocus()
	spec, _ := encoding.LegacySpec()
	title := state.tr("Open as ", "指定编码打开：") + spec.Label
	paths, err := state.openFilesNative(app.OpenFileOptions{Title: title, AllowMultiple: true})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			state.notice = err.Error()
		}
		return
	}
	state.openDocumentBatch(paths, func(path string) error {
		return state.openPathOrCompressed(path, func(target string) error {
			return state.space.OpenInteractiveWithEncoding(target, encoding)
		})
	})
}

func (state *model) save(index int, saveAs bool) bool {
	doc := state.space.Documents[index]
	if doc.LargeFile() != nil {
		if !doc.OverlayEditing() {
			state.notice = document.ErrLargeFileReadOnly.Error()
			return false
		}
		if saveAs {
			if state.nativePickerActive {
				return false
			}
			defer state.requestNativeChooserFocus()
			chosen, err := state.saveFileNativeWith(state.saveLargeFilePicker, app.SaveFileOptions{Title: state.tr("Save As", "另存为"), SuggestedName: doc.Name, DefaultExtension: "txt"})
			if err != nil {
				if !errors.Is(err, app.ErrCanceled) {
					state.notice = err.Error()
				}
				return false
			}
			state.startOverlaySaveAs(doc, chosen)
			return false
		}
		state.startOverlaySave(doc)
		return false
	}
	state.cancelFileCommandComposition(doc)
	archiveMeta := state.compressedArchives[doc]
	if archiveMeta != nil && !saveAs {
		state.notice = state.tr("Compressed archive is opened read-only; use Save As to export uncompressed copy", "压缩日志以只读模式打开；请使用“另存为”导出解压副本")
		return false
	}
	path := doc.Path
	suggestedName := doc.Name
	if archiveMeta != nil && archiveMeta.innerName != "" {
		suggestedName = archiveMeta.innerName
	}
	choosingPath := saveAs || path == ""
	if choosingPath {
		if state.nativePickerActive {
			return false
		}
		defer state.requestNativeChooserFocus()
		chosen, err := state.saveFileNative(app.SaveFileOptions{Title: state.tr("Save As", "另存为"), SuggestedName: suggestedName, DefaultExtension: "txt"})
		if err != nil {
			if !errors.Is(err, app.ErrCanceled) {
				state.notice = err.Error()
			}
			return false
		}
		path = chosen
	}
	if _, ok := state.saveDestination(doc, path, choosingPath); !ok {
		return false
	}
	authorize := state.authorizeSave
	if authorize == nil {
		authorize = privilegedsave.Save
	}
	if err := doc.SaveWithPermission(path, authorize); err != nil {
		if errors.Is(err, privilegedsave.ErrCanceled) {
			state.notice = state.tr("Save canceled; changes remain unsaved", "已取消保存；修改仍未保存")
		} else if errors.Is(err, os.ErrPermission) {
			state.notice = state.tr("Save failed: permission denied", "保存失败：权限不足")
		} else {
			state.notice = state.tr("Save failed: ", "保存失败：") + err.Error()
		}
		return false
	}
	state.notice = "Saved " + filepath.Base(doc.Path)
	// The checkpoint journal is only for unsaved edits; the disk file is now
	// authoritative.
	state.removeLightRecovery(doc, true)
	if archiveMeta != nil {
		state.cleanupCompressedArchive(doc)
		delete(state.readOnly, doc)
	}
	state.recordLocalHistory(doc, "save")
	state.applyEditorConfigForDoc(doc)
	state.showToast(state.statusMessage(state.notice))
	state.stopMonitorAfterPathChange(doc)
	state.rememberRecent(doc)
	return true
}

func (state *model) saveDestination(doc *document.Document, path string, choosingPath bool) (string, bool) {
	absolute, err := document.CanonicalSavePath(path)
	if err != nil {
		state.notice = err.Error()
		return "", false
	}
	if state.isPrivateDataPath(absolute) {
		state.notice = "Save destination is an internal VivaPad data file"
		return "", false
	}
	var target os.FileInfo
	if choosingPath {
		target, _ = os.Stat(absolute)
	}
	// The streaming saver replaces its base when both names identify one inode.
	// A distinct hard link would therefore write the source instead of the selected path.
	if doc.LargeFile() != nil && absolute != doc.Path && destinationMatchesFile(absolute, target, doc.Path) {
		if source, err := document.CanonicalSavePath(doc.Path); err != nil || source != absolute {
			state.notice = state.tr("Save destination is another name for this document; choose another path", "保存目标与当前文档指向同一文件；请选择其他路径")
			return "", false
		}
	}
	for _, other := range state.space.Documents {
		if other != doc && other.Path != "" && destinationMatchesFile(absolute, target, other.Path) {
			state.notice = "This file is already open in another tab"
			return "", false
		}
	}
	return absolute, true
}

func (state *model) saveCopy(index int) bool {
	doc := state.space.Documents[index]
	if doc.LargeFile() != nil {
		state.notice = document.ErrLargeFileReadOnly.Error()
		return false
	}
	if state.nativePickerActive {
		return false
	}
	state.cancelFileCommandComposition(doc)
	defer state.requestNativeChooserFocus()
	path, err := state.saveFileNative(app.SaveFileOptions{Title: state.tr("Save a Copy As", "保存副本为"), SuggestedName: doc.Name, DefaultExtension: "txt"})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			state.notice = err.Error()
		}
		return false
	}
	absolute, err := document.CanonicalSavePath(path)
	if err != nil {
		state.notice = err.Error()
		return false
	}
	if state.isPrivateDataPath(absolute) {
		state.notice = "Copy destination is an internal VivaPad data file"
		return false
	}
	target, _ := os.Stat(absolute)
	for _, open := range state.space.Documents {
		if open.Path != "" && destinationMatchesFile(absolute, target, open.Path) {
			state.notice = "Copy destination is already open in a tab"
			return false
		}
	}
	if err := doc.SaveCopy(absolute); err != nil {
		state.notice = err.Error()
		return false
	}
	state.notice = "Copied to " + filepath.Base(absolute)
	return true
}

func (state *model) openBoundNewDocument(path string) *document.Document {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil
	}
	base := filepath.Base(abs)
	if base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return nil
	}
	parent := filepath.Dir(abs)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return nil
	}
	for _, existing := range state.space.Documents {
		if sameLaunchPath(existing.Path, abs) {
			if idx := state.documentIndex(existing); idx >= 0 {
				state.space.Select(idx)
			}
			state.showInActivePane(existing)
			return existing
		}
	}
	var doc *document.Document
	if len(state.space.Documents) == 1 && state.space.IsSoleBlankUntitled() {
		doc = state.space.Current()
	} else {
		doc = state.space.NewDocument()
	}
	if err := doc.BindNewPath(abs); err != nil {
		if !state.space.IsSoleBlankUntitled() {
			_ = state.space.Close(state.documentIndex(doc), true)
		}
		state.notice = "Cannot open " + path + ": " + err.Error()
		return nil
	}
	state.showInActivePane(doc)
	state.configureCode(doc)
	state.invalidator.Invalidate()
	return doc
}

func (state *model) openArguments(paths []string, encodings map[string]string) {
	opened := false
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			if ferr := state.addFolderRoot(path); ferr != nil {
				state.notice = "Folder unavailable: " + ferr.Error()
			} else {
				opened = true
			}
			continue
		}
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			if doc := state.openBoundNewDocument(path); doc != nil {
				opened = true
				continue
			}
			state.notice = "Cannot open " + path
			continue
		}
		started := time.Now()
		if err := state.openRemembered(path, encodings); err != nil {
			state.notice = err.Error()
			state.offerHexForDecodeError(err)
		} else {
			cur := state.space.Current()
			state.announceLargeFileOpen(cur, time.Since(started))
			state.clearHexOfferPath(cur.Path)
			state.applyEditorConfigForDoc(cur)
			state.rememberRecent(cur)
			opened = true
		}
	}
	if opened {
		state.activateOpenedDocument(state.space.Current())
		state.invalidator.Invalidate()
	}
}
