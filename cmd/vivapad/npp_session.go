package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"golang.org/x/text/unicode/norm"
	"vivapad/internal/document"
	"vivapad/internal/session"
	"vivapad/internal/syntax"
)

func nppBytePosition(doc *document.Document, index int) int64 {
	value := doc.Editor.String()
	sourceOffset := doc.Editor.ByteOffset(index)
	// Scintilla records positions in its decoded UTF-8 buffer, including CRLF.
	physicalOffset := sourceOffset
	line := 0
	for position := 0; position < sourceOffset; position++ {
		if value[position] == '\n' {
			if doc.LineEndingAt(line) == "\r\n" {
				physicalOffset++
			}
			line++
		}
	}
	return int64(physicalOffset)
}

func nppSelectionAt(doc *document.Document, start, end int64) text.Range {
	lo, hi := min(start, end), max(start, end)
	var selection text.Range
	var offset int64
	line := 0
	for _, character := range doc.Editor.String() {
		width := utf8.RuneLen(character)
		if character == '\n' {
			if doc.LineEndingAt(line) == "\r\n" {
				width = 2
			}
			line++
		}
		offset += int64(width)
		if offset > hi {
			break
		}
		selection.End++
		if offset <= lo {
			selection.Start++
		}
	}
	if start > end {
		selection.Start, selection.End = selection.End, selection.Start
	}
	return selection
}

func nppCodepage(doc *document.Document) int {
	if codePage, ok := doc.SavedEncoding().CodePage(); ok {
		return codePage
	}
	return -1
}

func nppLanguage(extension string) string {
	if extension == ".txt" {
		return "normal"
	}
	if spec, ok := syntax.LanguageByMode(extension); ok {
		return spec.NPPName
	}
	return ""
}

func nppExtension(language string) (string, error) {
	if language == "" {
		return "", nil
	}
	if strings.EqualFold(language, "text") || strings.EqualFold(language, "txt") {
		return "", nil
	}
	if spec, ok := syntax.LanguageByNPP(language); ok {
		return spec.Mode, nil
	}
	return "", fmt.Errorf("unsupported NPP language %q", language)
}

func (state *model) nppSessionState() (session.NPPState, error) {
	return state.nppSessionStateWithFolders(state.folderVisible)
}

func (state *model) nppSessionStateWithFolders(includeWorkspace bool) (session.NPPState, error) {
	result := session.NPPState{}
	for pane := range 2 {
		if pane == 1 && !state.splitEnabled {
			break
		}
		docs := state.space.Documents
		if state.splitEnabled {
			docs = state.paneTabs(pane)
		}
		for _, doc := range docs {
			if doc.Dirty() {
				return session.NPPState{}, fmt.Errorf("Save modified tabs before exporting an NPP session")
			}
			if doc.Path == "" {
				continue
			}
			selection := doc.Editor.Selection()
			marks := state.bookmarkLines(doc)
			if !state.bookmarksReady(doc) {
				return session.NPPState{}, fmt.Errorf("%s", state.notice)
			}
			entry := session.NPPFile{
				Path: doc.Path, Encoding: nppCodepage(doc), Language: nppLanguage(state.languageFor(doc)),
				StartPos: nppBytePosition(doc, selection.Start), EndPos: nppBytePosition(doc, selection.End),
				Marks: append([]int(nil), marks...), Folds: state.foldHeaders(doc), ReadOnly: state.readOnly[doc] && state.monitors[doc] == nil, Pinned: state.isPinned(doc), Color: state.tabColors[doc], RTL: doc.RTL,
			}
			if selection.Start != selection.End && doc.Editor.Caret() == selection.Start {
				entry.StartPos, entry.EndPos = entry.EndPos, entry.StartPos
			}
			if pane == 0 {
				result.Main = append(result.Main, entry)
			} else {
				result.Sub = append(result.Sub, entry)
			}
		}
	}
	activePath := state.space.Current().Path
	mainPath := activePath
	if state.splitEnabled && state.paneDocs[0] != nil {
		mainPath = state.paneDocs[0].Path
	}
	for index, file := range result.Main {
		if file.Path == mainPath {
			result.ActiveMain = index
		}
	}
	if state.splitEnabled && len(result.Sub) > 0 {
		result.ActiveView = state.activePane
		if state.paneDocs[1] != nil {
			for index, file := range result.Sub {
				if file.Path == state.paneDocs[1].Path {
					result.ActiveSub = index
				}
			}
		}
	}
	if includeWorkspace {
		if err := state.exportNPPFolders(&result); err != nil {
			return session.NPPState{}, err
		}
	}
	return result, nil
}

func (state *model) saveNPPSession(includeWorkspace bool) {
	if state.nativePickerActive {
		return
	}
	if _, err := state.nppSessionStateWithFolders(includeWorkspace); err != nil {
		state.saveSessionError = err.Error()
		return
	}
	state.saveSessionOptionsOpen = false
	defer state.requestNativeChooserFocus()
	path, err := state.saveFileNative(app.SaveFileOptions{Title: state.tr("Save Session", "保存会话"), SuggestedName: "session.xml", DefaultExtension: "xml"})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			state.notice = err.Error()
		}
		return
	}
	state.saveNPPSessionSelection(app.SaveFileSelection{Path: path, Checked: includeWorkspace})
}

func (state *model) saveNPPSessionSelection(selection app.SaveFileSelection) {
	stored, err := state.nppSessionStateWithFolders(selection.Checked)
	if err != nil {
		state.notice = err.Error()
		return
	}
	state.writeNPPSession(selection.Path, stored)
}

func (state *model) writeNPPSession(path string, stored session.NPPState) {
	absolute, err := document.CanonicalSavePath(path)
	if err != nil {
		state.notice = err.Error()
		return
	}
	if state.isPrivateDataPath(absolute) {
		state.notice = "Session destination is an internal VivaPad data file"
		return
	}
	target, _ := os.Stat(absolute)
	for _, doc := range state.space.Documents {
		if doc.Path != "" && destinationMatchesFile(absolute, target, doc.Path) {
			state.notice = "Session destination is already open in a tab"
			return
		}
	}
	if err := session.SaveNPP(absolute, stored); err != nil {
		state.notice = err.Error()
		return
	}
	state.notice = "Saved session " + filepath.Base(absolute)
}

type preparedNPPFile struct {
	file     session.NPPFile
	doc      *document.Document
	pane     int
	language string
}

type nppSessionPaths map[string][]string

func nppSessionPathKey(path string) string {
	// Use one key for every spelling in a Unicode simple-fold cycle.
	return strings.Map(func(r rune) rune {
		if r <= unicode.MaxASCII {
			return unicode.ToUpper(r)
		}
		key := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			key = min(key, next)
		}
		return key
	}, norm.NFC.String(path))
}

func (paths nppSessionPaths) resolve(path string) (string, error) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	key := nppSessionPathKey(canonical)
	var matched string
	var info os.FileInfo
	for _, name := range paths[key] {
		if name != canonical {
			if info == nil {
				info, err = os.Stat(canonical)
				if err != nil {
					return "", err
				}
			}
			// A matching key only suggests an alias. The filesystem may keep
			// spellings distinct, and a redirected tab cannot claim a new file.
			if other, err := os.Stat(name); err != nil || !os.SameFile(info, other) || document.CheckRecordedPath(name) != nil {
				continue
			}
		}
		if matched != "" && name != matched {
			return "", fmt.Errorf("file is already open in multiple tabs: %s", canonical)
		}
		matched = name
	}
	if matched != "" {
		return matched, nil
	}
	paths[key] = append(paths[key], canonical)
	return canonical, nil
}

func (state *model) loadNPPSession() {
	if state.nativePickerActive {
		return
	}
	defer state.requestNativeChooserFocus()
	paths, err := state.openFilesNative(app.OpenFileOptions{Title: state.tr("Load Session", "加载会话")})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			state.notice = err.Error()
		}
		return
	}
	if len(paths) == 0 {
		return
	}
	stored, err := session.LoadNPP(paths[0])
	if err != nil {
		state.notice = "Session not loaded: " + err.Error()
		return
	}
	prepared, err := state.prepareNPPSession(stored, nil)
	if err == nil {
		defer prepared.close()
		err = state.installNPPSession(prepared)
	}
	if err != nil {
		state.notice = err.Error()
	}
}

type nppPreparedSession struct {
	stored   session.NPPState
	files    []preparedNPPFile
	panes    [2][]*document.Document
	folders  []session.NPPFolderRoot
	selected string
	opened   []*document.Document
}

func (prepared *nppPreparedSession) close() {
	for _, doc := range prepared.opened {
		_ = doc.Close()
	}
	prepared.opened = nil
}

// These immutable values let a background importer run the same validation
// against live tabs without reading their editors from another goroutine.
type nppSessionDocumentSnapshot struct {
	encoding        document.Encoding
	lineCount       int
	value, language string
	dirty           bool
}
type nppSessionTargetSnapshot struct {
	documents   map[string]nppSessionDocumentSnapshot
	folderRoots []string
}

func (state *model) snapshotNPPSession(stored *session.NPPState) *nppSessionTargetSnapshot {
	if stored == nil {
		return nil
	}
	folds := false
	for _, files := range [][]session.NPPFile{stored.Main, stored.Sub} {
		for _, file := range files {
			folds = folds || len(file.Folds) > 0
		}
	}
	target := &nppSessionTargetSnapshot{documents: map[string]nppSessionDocumentSnapshot{}, folderRoots: slices.Clone(state.folderRoots)}
	for _, doc := range state.space.Documents {
		if doc.Path == "" {
			continue
		}
		snapshot := nppSessionDocumentSnapshot{encoding: doc.SavedEncoding(), lineCount: doc.LineCount(), language: state.languageFor(doc), dirty: doc.Dirty()}
		if folds {
			snapshot.value = doc.Editor.String()
		}
		target.documents[doc.Path] = snapshot
	}
	return target
}

func validateNPPDocument(file session.NPPFile, canonical, language string, snapshot nppSessionDocumentSnapshot) error {
	format, explicit := document.EncodingFromCodePage(file.Encoding)
	if explicit && snapshot.encoding != format || !explicit && snapshot.encoding.IsLegacy() {
		return fmt.Errorf("Session file is already open with another encoding: %s", canonical)
	}
	for _, line := range file.Marks {
		if line >= snapshot.lineCount {
			return fmt.Errorf("Session bookmark line %d is out of range in %s", line, canonical)
		}
	}
	if len(file.Folds) > 0 {
		mode := language
		if file.Language == "" {
			mode = snapshot.language
		}
		valid := map[int]bool{}
		for _, region := range syntax.FoldRegions(mode, snapshot.value) {
			valid[region.Header] = true
		}
		for _, line := range file.Folds {
			if !valid[line] {
				return fmt.Errorf("Session fold line %d is unavailable in %s", line, canonical)
			}
		}
	}
	return nil
}

func (state *model) prepareNPPSession(stored session.NPPState, available map[string]*document.Document, targets ...*nppSessionTargetSnapshot) (result *nppPreparedSession, err error) {
	var target *nppSessionTargetSnapshot
	if len(targets) > 0 {
		target = targets[0]
	}

	var prepared []preparedNPPFile
	var opened []*document.Document
	defer func() {
		if result == nil {
			for _, doc := range opened {
				_ = doc.Close()
			}
		}
	}()
	var paneFiles [2][]*document.Document
	preparedByPath := make(map[string]int)
	openByPath := make(map[string]*document.Document, len(state.space.Documents))
	resolvedPaths := make(nppSessionPaths)
	if target != nil {
		for path := range target.documents {
			key := nppSessionPathKey(path)
			resolvedPaths[key] = append(resolvedPaths[key], path)
		}
	}
	for _, doc := range state.space.Documents {
		if doc.Path != "" {
			if _, ok := openByPath[doc.Path]; !ok {
				openByPath[doc.Path] = doc
			}
			key := nppSessionPathKey(doc.Path)
			resolvedPaths[key] = append(resolvedPaths[key], doc.Path)
		}
	}
	for pane, entries := range [][]session.NPPFile{stored.Main, stored.Sub} {
		seenInView := make(map[string]bool, len(entries))
		for _, file := range entries {
			language, err := nppExtension(file.Language)
			if err != nil {
				return nil, fmt.Errorf("Session not loaded: %w", err)
			}
			canonical, err := resolvedPaths.resolve(file.Path)
			if err != nil {
				return nil, fmt.Errorf("Session not loaded: %w", err)
			}
			if seenInView[canonical] {
				return nil, fmt.Errorf("Session has a duplicate file in one view: %s", canonical)
			}
			seenInView[canonical] = true
			prior, shared := preparedByPath[canonical]
			doc := openByPath[canonical]
			if doc == nil {
				doc = available[canonical]
			}
			if shared {
				doc = prepared[prior].doc
			}
			format, explicit := document.EncodingFromCodePage(file.Encoding)
			if doc == nil && available != nil {
				return nil, errors.New("Session file changed during import")
			}
			if doc == nil {
				if explicit {
					doc, err = document.OpenWithEncoding(canonical, format)
				} else {
					doc, err = document.Open(canonical)
				}
				if err != nil {
					return nil, fmt.Errorf("Session file unavailable: %s: %w", file.Path, err)
				}
				opened = append(opened, doc)
			}
			// Compare with the live target snapshot when importing in the worker.
			snapshot := nppSessionDocumentSnapshot{encoding: doc.SavedEncoding(), lineCount: doc.LineCount(), language: state.languageFor(doc)}
			if len(file.Folds) > 0 {
				snapshot.value = doc.Editor.String()
			}
			if target != nil {
				if existing, ok := target.documents[canonical]; ok {
					snapshot = existing
				}
			}
			if err := validateNPPDocument(file, canonical, language, snapshot); err != nil {
				return nil, err
			}

			if shared {
				item := prepared[prior]
				// Omitted language leaves the existing mode; explicit Normal Text clears it.
				sameLanguage := item.language == language && (item.file.Language == "") == (file.Language == "")
				if !slices.Equal(item.file.Marks, file.Marks) || !slices.Equal(item.file.Folds, file.Folds) ||
					item.file.ReadOnly != file.ReadOnly || item.file.Pinned != file.Pinned || item.file.Color != file.Color || item.file.RTL != file.RTL || !sameLanguage {
					return nil, fmt.Errorf("Session has conflicting document state for %s", canonical)
				}
			} else {
				preparedByPath[canonical] = len(prepared)
			}
			prepared = append(prepared, preparedNPPFile{file: file, doc: doc, pane: pane, language: language})
			paneFiles[pane] = append(paneFiles[pane], doc)
		}
	}
	folderState := state
	if target != nil {
		folderState = &model{folderRoots: target.folderRoots}
	}
	folders, selectedFolder, err := folderState.prepareNPPFolders(stored)
	if err != nil {
		return nil, fmt.Errorf("Session not loaded: %w", err)
	}
	if len(prepared) == 0 && len(folders) == 0 {
		return nil, errors.New("Session contains no saved files")
	}
	return &nppPreparedSession{stored: stored, files: prepared, panes: paneFiles, folders: folders, selected: selectedFolder, opened: opened}, nil
}

func (state *model) installNPPSession(bundle *nppPreparedSession) error {
	stored, prepared, paneFiles := bundle.stored, bundle.files, bundle.panes
	defer func() {
		bundle.opened = slices.DeleteFunc(bundle.opened, func(doc *document.Document) bool { return state.documentIndex(doc) >= 0 })
	}()
	folders, selectedFolder := bundle.folders, bundle.selected
	preparedByPath := make(map[string]bool)
	for _, item := range prepared {
		preparedByPath[item.doc.Path] = true
	}
	oldBlank := state.space.Current()
	if len(state.space.Documents) != 1 || oldBlank.Path != "" || oldBlank.Dirty() {
		oldBlank = nil
	}
	activeViewFiles := make(map[*document.Document]bool, len(paneFiles[stored.ActiveView]))
	for _, doc := range paneFiles[stored.ActiveView] {
		activeViewFiles[doc] = true
	}
	for _, item := range prepared {
		if state.documentIndex(item.doc) < 0 {
			if err := state.space.AddOpened(item.doc); err != nil {
				return fmt.Errorf("Session import failed: %w", err)
			}
		}
		state.paneOwner[item.doc] = item.pane
		state.setBookmarkLines(item.doc, item.file.Marks)
		state.readOnly[item.doc] = item.file.ReadOnly
		state.pinned[item.doc] = item.file.Pinned
		item.doc.RTL = item.file.RTL
		if item.file.Color == 0 {
			delete(state.tabColors, item.doc)
		} else {
			state.tabColors[item.doc] = item.file.Color
		}
		if item.file.Language != "" {
			state.languages[item.doc] = item.language
			state.configureCode(item.doc)
		}
		if err := state.applyFoldHeaders(item.doc, item.file.Folds); err != nil {
			return fmt.Errorf("Session fold unavailable: %w", err)
		}
		// A shared document has one editor selection. Restore it from the active view.
		if item.pane == stored.ActiveView || !activeViewFiles[item.doc] {
			item.doc.Editor.SetSelection(nppSelectionAt(item.doc, item.file.StartPos, item.file.EndPos))
		}
		state.rememberRecent(item.doc)
	}
	if oldBlank != nil && state.documentIndex(oldBlank) < 0 {
		var replacement *document.Document
		if len(paneFiles[0]) > 0 {
			replacement = paneFiles[0][0]
		} else {
			replacement = paneFiles[1][0]
		}
		for pane, current := range state.paneDocs {
			if current == oldBlank {
				state.paneDocs[pane] = replacement
			}
		}
		state.releaseDocument(oldBlank)
	}
	if len(paneFiles[0]) > 0 {
		state.paneDocs[0] = paneFiles[0][stored.ActiveMain]
	}
	if len(paneFiles[1]) > 0 {
		state.splitEnabled = true
		state.paneDocs[1] = paneFiles[1][stored.ActiveSub]
		state.activePane = stored.ActiveView
	} else if len(paneFiles[0]) > 0 {
		state.activePane = 0
	}
	if index := state.documentIndex(state.paneDocument(state.activePane)); index >= 0 {
		state.space.Select(index)
	}
	if err := state.applyNPPFolders(folders, selectedFolder); err != nil {
		return fmt.Errorf("Session folders partially loaded: %w", err)
	}
	state.notice = fmt.Sprintf("Loaded %d session file(s), %d folder(s)", len(preparedByPath), len(folders))
	return nil
}
