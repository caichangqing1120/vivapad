package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/vivaui/viva/app"
	"vivapad/internal/document"
	"vivapad/internal/foldertree"
)

const (
	quickNotesCommand = "Quick Notes..."
	notesTrayCommand  = "Hide Window to Tray"
)

// Cache the canonical parent so the edit loop never has to resolve paths.
// Resolve only the state directory, never a redirected notes directory.
func (state *model) resolveNotesDir() {
	root := state.storageLayout().StateDir
	if root == "" {
		return
	}
	if parent, err := filepath.EvalSymlinks(root); err == nil {
		state.notesDir = filepath.Join(parent, "notes")
	}
}

func (state *model) isQuickNote(doc *document.Document) bool {
	return state.notesDir != "" && doc != nil && filepath.Ext(doc.Path) == ".txt" && filepath.Dir(doc.Path) == state.notesDir
}

func validNoteName(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && !strings.HasSuffix(name, ".") &&
		!strings.ContainsAny(name, "/\\:*\"?<>|") && strings.IndexFunc(name, unicode.IsControl) < 0 && filepath.IsLocal(name+".txt")
}

func (state *model) loadQuickNotes(p *commandPalette) error {
	if state.notesDir == "" {
		state.resolveNotesDir()
		if state.notesDir == "" {
			return errors.New(state.tr("Local storage unavailable", "本机存储不可用"))
		}
	}
	if err := os.Mkdir(state.notesDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := foldertree.CheckCanonicalPath(state.notesDir); err != nil {
		return err
	}
	entries, err := os.ReadDir(state.notesDir)
	if err != nil {
		return err
	}
	if state.isQuickNote(p.activeDoc) {
		p.entries = append(p.entries, paletteEntry{command: notesTrayCommand, label: state.tr(notesTrayCommand, "将窗口收起到托盘")})
	}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".txt")
		if ok && entry.Type().IsRegular() && validNoteName(name) {
			p.entries = append(p.entries, paletteEntry{label: name, path: filepath.Join(state.notesDir, entry.Name())})
		}
	}
	return nil
}

func (p *commandPalette) addNewNoteChoice(tr func(string, string) string) {
	name := p.rawQuery
	if name == "" {
		used := make(map[string]bool, len(p.entries))
		for _, e := range p.entries {
			used[strings.ToLower(e.label)] = true
		}
		for i := 1; ; i++ {
			name = fmt.Sprintf(tr("Note %d", "便签 %d"), i)
			if !used[strings.ToLower(name)] {
				break
			}
		}
	} else {
		if !validNoteName(name) {
			return
		}
		for i, entry := range p.matches {
			if entry.path != "" && strings.EqualFold(name, entry.label) {
				p.matches[0], p.matches[i] = entry, p.matches[0]
				return
			}
		}
	}
	create := paletteEntry{label: name, detail: tr("Create note", "新建便签"), position: len(p.entries), newNote: true}
	if p.rawQuery != "" {
		p.matches = append(p.matches, create)
	} else {
		p.matches = append([]paletteEntry{create}, p.matches...)
	}
}

func (state *model) createQuickNote(name string) {
	if state.notesDir == "" || !validNoteName(name) {
		state.notice = state.tr("Invalid note name", "便签名称无效")
		return
	}
	if err := foldertree.CheckCanonicalPath(state.notesDir); err != nil {
		state.notice = err.Error()
		return
	}
	path := filepath.Join(state.notesDir, name+".txt")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		err = file.Close()
	}
	if err != nil {
		state.notice = state.tr("Cannot create note: ", "无法新建便签：") + err.Error()
		return
	}
	if err := document.CheckRecordedPath(path); err != nil {
		state.notice = err.Error()
		return
	}
	state.openDocumentPaths([]string{path})
}

func (state *model) hideNotesToTray() {
	doc := state.space.Current()
	if !state.isQuickNote(doc) || state.noteTray != nil {
		return
	}
	for _, tab := range state.space.Documents {
		if state.isQuickNote(tab) && tab.Dirty() && !state.tryAutoSaveDocument(tab) {
			state.notice = state.tr("Cannot hide window. Check unsaved note: ", "无法收起窗口，请检查未保存的便签：") + tab.Name
			return
		}
	}
	if state.noteWindow == nil {
		state.notice = state.tr("System tray unavailable", "系统托盘不可用")
		return
	}
	icon := state.noteIcon
	item, err := state.application.AddStatusItem(app.StatusItemConfig{
		Tooltip: state.tr("Show VivaPad Quick Notes", "显示 VivaPad 便签"),
		Icon:    app.StatusIcon{Size: icon.Size, RGBA: icon.RGBA},
		OnClick: func(app.StatusClick) { state.showNotesWindow() },
	})
	if err != nil {
		state.notice = state.tr("System tray unavailable: ", "系统托盘不可用：") + err.Error()
		return
	}
	state.noteTray = item
	state.noteWindow.Hide()
}

func (state *model) showNotesWindow() {
	if state.noteTray != nil {
		state.noteWindow.Show()
	}
}

func (state *model) removeNoteTray() {
	if state.noteTray != nil {
		state.noteTray.Remove()
		state.noteTray = nil
	}
}
