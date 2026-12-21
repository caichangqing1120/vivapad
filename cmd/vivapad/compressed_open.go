package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"vivapad/internal/compressedlog"
	"vivapad/internal/document"
	"vivapad/internal/syntax"
)

type compressedDocMeta struct {
	archivePath string
	innerName   string
	entryPath   string
	entries     []string
	entryInfos  []compressedlog.EntryInfo
	displayName string
	cleanup     func() error
}

func (state *model) persistentDocPath(doc *document.Document) string {
	if doc == nil {
		return ""
	}
	if meta := state.compressedArchives[doc]; meta != nil && meta.archivePath != "" {
		return meta.archivePath
	}
	return doc.DiskPath()
}

func (state *model) cleanupCompressedArchive(doc *document.Document) {
	if state.compressedArchives == nil || doc == nil {
		return
	}
	if meta, ok := state.compressedArchives[doc]; ok {
		delete(state.compressedArchives, doc)
		if meta != nil && meta.cleanup != nil {
			_ = meta.cleanup()
		}
	}
}

func (state *model) cleanupAllCompressedArchives() {
	for doc, meta := range state.compressedArchives {
		delete(state.compressedArchives, doc)
		if meta != nil && meta.cleanup != nil {
			_ = meta.cleanup()
		}
	}
}

func (state *model) findOpenCompressedArchive(path string) (int, bool) {
	if len(state.compressedArchives) == 0 {
		return -1, false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return -1, false
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	for idx, doc := range state.space.Documents {
		if meta := state.compressedArchives[doc]; meta != nil && meta.archivePath == abs {
			return idx, true
		}
	}
	return -1, false
}

func (state *model) openPathOrCompressed(path string, openPlain func(string) error) error {
	if !compressedlog.IsCompressedLogPath(path) {
		return openPlain(path)
	}
	if idx, ok := state.findOpenCompressedArchive(path); ok {
		state.space.Select(idx)
		return nil
	}
	extracted, err := compressedlog.OpenToTemp(path, compressedlog.MaxDecompressedBytes)
	if err != nil {
		return err
	}
	if err := openPlain(extracted.TempPath); err != nil {
		if extracted.Cleanup != nil {
			_ = extracted.Cleanup()
		}
		return err
	}
	doc := state.space.Current()
	if doc == nil {
		if extracted.Cleanup != nil {
			_ = extracted.Cleanup()
		}
		return nil
	}
	if state.compressedArchives == nil {
		state.compressedArchives = make(map[*document.Document]*compressedDocMeta)
	}
	state.compressedArchives[doc] = &compressedDocMeta{
		archivePath: extracted.ArchivePath,
		innerName:   extracted.InnerName,
		entryPath:   extracted.EntryPath,
		entries:     extracted.Entries,
		entryInfos:  extracted.EntryInfos,
		displayName: extracted.DisplayName,
		cleanup:     extracted.Cleanup,
	}
	doc.Name = extracted.DisplayName
	if state.readOnly == nil {
		state.readOnly = make(map[*document.Document]bool)
	}
	state.readOnly[doc] = true
	state.assignKnownSyntaxLanguage(doc, syntax.InferModeFromFilename(extracted.InnerName))
	if len(extracted.EntryInfos) > 1 {
		state.seedArchiveExplorerFor(extracted.ArchivePath, extracted.EntryInfos)
		state.archiveExplorer.visible = true
		state.activeLeftDock = "archive"
	}
	msg := fmt.Sprintf(state.tr("Stream-opened %s (Read-Only)", "已零解压流式直开 %s（只读）"), extracted.DisplayName)
	state.notice = msg
	state.showToast(msg)
	return nil
}

func (state *model) cycleCompressedArchiveEntry(doc *document.Document) {
	if doc == nil || state.compressedArchives == nil {
		return
	}
	meta := state.compressedArchives[doc]
	if meta == nil || len(meta.entries) <= 1 {
		return
	}
	curIdx := 0
	for i, e := range meta.entries {
		if e == meta.entryPath {
			curIdx = i
			break
		}
	}
	state.openCompressedArchiveEntry(doc, meta.entries[(curIdx+1)%len(meta.entries)])
}

func (state *model) openCompressedArchiveEntry(doc *document.Document, targetEntry string) {
	if doc == nil || state.compressedArchives == nil {
		return
	}
	meta := state.compressedArchives[doc]
	if meta == nil || targetEntry == "" || targetEntry == meta.entryPath {
		return
	}
	extracted, err := compressedlog.OpenEntryToTemp(meta.archivePath, targetEntry, compressedlog.MaxDecompressedBytes)
	if err != nil {
		state.notice = err.Error()
		return
	}
	idx := state.documentIndex(doc)
	if idx >= 0 {
		_ = state.space.Close(idx, true)
		state.releaseDocument(doc)
	}
	if err := state.space.OpenInteractive(extracted.TempPath); err != nil {
		if extracted.Cleanup != nil {
			_ = extracted.Cleanup()
		}
		state.notice = err.Error()
		return
	}
	opened := state.space.Current()
	entryInfos := extracted.EntryInfos
	if len(entryInfos) == 0 {
		entryInfos = meta.entryInfos
	}
	state.compressedArchives[opened] = &compressedDocMeta{
		archivePath: extracted.ArchivePath,
		innerName:   extracted.InnerName,
		entryPath:   extracted.EntryPath,
		entries:     extracted.Entries,
		entryInfos:  entryInfos,
		displayName: extracted.DisplayName,
		cleanup:     extracted.Cleanup,
	}
	opened.Name = extracted.DisplayName
	if state.readOnly == nil {
		state.readOnly = make(map[*document.Document]bool)
	}
	state.readOnly[opened] = true
	state.assignKnownSyntaxLanguage(opened, syntax.InferModeFromFilename(extracted.InnerName))
	state.activateOpenedDocument(opened)
	msg := fmt.Sprintf(state.tr("Switched archive entry: %s", "已切换归档条目：%s"), extracted.InnerName)
	state.notice = msg
	state.showToast(msg)
}

func (state *model) assignKnownSyntaxLanguage(doc *document.Document, modeOrExt string) {
	if doc == nil || modeOrExt == "" {
		return
	}
	candidate := strings.ToLower(strings.TrimSpace(modeOrExt))
	switch candidate {
	case ".jsonl", ".ndjson":
		candidate = ".json"
	case ".yml":
		candidate = ".yaml"
	case ".mjs", ".cjs":
		candidate = ".js"
	case ".mts", ".cts":
		candidate = ".ts"
	}
	_, known := syntax.LanguageByMode(candidate)
	_, modern := syntax.ModernModeDisplayLabel(candidate)
	if !known && !modern && !(strings.HasPrefix(candidate, "udl:") && state.udlForMode(candidate) != nil) {
		return
	}
	if state.languages == nil {
		state.languages = make(map[*document.Document]string)
	}
	state.languages[doc] = candidate
	if doc.LargeFile() == nil {
		state.configureCode(doc)
	}
}
