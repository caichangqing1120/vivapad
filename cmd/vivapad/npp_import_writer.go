package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"vivapad/internal/document"
	"vivapad/internal/macro"
	"vivapad/internal/nppimport"
	"vivapad/internal/preferences"
	"vivapad/internal/runcommand"
	"vivapad/internal/session"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

// The adapter contains paths and private snapshots only. Its saves run in the
// worker; live model changes are installed by consumeNPPImportJob on the UI thread.
type nppImportWriter struct {
	paths                map[nppimport.Kind]string
	configDir, backupDir string
	catalog              []shortcuts.Command
	prefs                preferences.State
	registry             *shortcuts.Registry
	lockFile             *os.File
	udls                 []syntax.UDL
	macros               []macro.Named
	runs                 []runcommand.Named
	prepared             *nppPreparedSession
	sessionTarget        *nppSessionTargetSnapshot
	completed            []nppimport.Kind
}

var _ nppimport.Writer = (*nppImportWriter)(nil)

func newNPPImportWriter(state *model, plan *nppimport.Plan) *nppImportWriter {
	w := &nppImportWriter{paths: map[nppimport.Kind]string{}, catalog: state.shortcutCatalog(), prefs: state.currentPreferences(), sessionTarget: state.snapshotNPPSession(plan.Session)}
	// The model owns every destination; filenames are never inferred from source XML.
	if len(plan.UDLs) > 0 {
		w.paths[nppimport.UDL] = state.udlPath
	}
	if len(plan.Shortcuts) > 0 {
		w.paths[nppimport.Shortcut] = state.shortcuts.Path()
	}
	if len(plan.Macros) > 0 {
		w.paths[nppimport.Macro] = state.namedMacroPath
	}
	if len(plan.RunCommands) > 0 {
		w.paths[nppimport.RunCommand] = state.runPath
	}
	if !plan.Preferences.Empty() || len(plan.Themes) > 0 {
		w.paths[nppimport.Preference] = state.preferencesPath
	}
	if plan.Session != nil {
		w.paths[nppimport.Session] = state.sessionPath
	}
	if layout := state.storageLayout(); layout.SettingsDir != "" {
		w.configDir = layout.SettingsDir
	} else if state.preferencesPath != "" {
		w.configDir = filepath.Dir(state.preferencesPath)
	} else if state.sessionPath != "" {
		w.configDir = filepath.Dir(state.sessionPath)
	}
	return w
}

func (w *nppImportWriter) existing() (nppimport.Existing, error) {
	var result nppimport.Existing
	var err error
	if w.lockFile == nil && len(w.paths) > 0 {
		w.lockFile, err = acquireNPPImportLock(w.configDir)
		if err != nil {
			return result, err
		}
	}
	if path, ok := w.paths[nppimport.UDL]; ok {
		result.UDLs, err = syntax.LoadUDLs(path)
		if err != nil {
			return result, err
		}
	}
	if path, ok := w.paths[nppimport.Macro]; ok {
		result.Macros, err = macro.LoadNamed(path)
		if err != nil {
			return result, err
		}
	}
	if path, ok := w.paths[nppimport.RunCommand]; ok {
		result.RunCommands, err = runcommand.Load(path)
		if err != nil {
			return result, err
		}
	}
	for _, m := range result.Macros {
		w.catalog = append(w.catalog, shortcuts.Command{ID: "macro:" + m.Name})
	}
	for _, r := range result.RunCommands {
		w.catalog = append(w.catalog, shortcuts.Command{ID: "run:" + r.Name})
	}
	if path, ok := w.paths[nppimport.Shortcut]; ok {
		w.registry, err = shortcuts.Load(path, w.catalog)
		if err != nil {
			return result, err
		}
		result.Shortcuts = w.registry.Overrides()
		// Registry.Load deliberately retains dormant overrides for deleted user
		// commands. They cannot conflict until that command is registered again.
		known := map[string]bool{}
		for _, command := range w.catalog {
			known[command.ID] = true
		}
		for id := range result.Shortcuts {
			if !known[id] {
				delete(result.Shortcuts, id)
			}
		}
		result.ShortcutCatalog = w.catalog
	}
	if path, ok := w.paths[nppimport.Preference]; ok {
		if _, err := os.Stat(path); err == nil {
			w.prefs, err = preferences.Load(path)
			if err != nil {
				return result, err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return result, err
		}
	}
	return result, nil
}

var nppImportKinds = []nppimport.Kind{nppimport.UDL, nppimport.Shortcut, nppimport.Macro, nppimport.RunCommand, nppimport.Preference, nppimport.Session}

func (w *nppImportWriter) Backup() error {
	if len(w.paths) == 0 {
		return nil
	}
	if w.configDir == "" {
		return errors.New("configuration storage unavailable")
	}
	// Check every destination before creating a backup, including unavailable paths.
	for _, path := range w.paths {
		if path == "" {
			return errors.New("configuration storage unavailable")
		}
	}
	root := filepath.Join(w.configDir, "backups")
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("backup directory must not be a link")
	}
	stage, err := os.MkdirTemp(root, ".npp-import-"+time.Now().UTC().Format("20060102T150405.000000000Z")+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, kind := range nppImportKinds {
		path, ok := w.paths[kind]
		if !ok {
			continue
		}
		rel, err := filepath.Rel(w.configDir, path)
		if err != nil || !filepath.IsLocal(rel) {
			return errors.New("configuration destination outside configuration directory")
		}
		if err := copyNPPBackup(path, filepath.Join(stage, rel)); err != nil {
			return fmt.Errorf("%s backup: %w", kind, err)
		}
	}
	// Publish only the complete backup directory, on the same volume.
	destination := filepath.Join(root, filepath.Base(stage)[1:])
	if err := os.Rename(stage, destination); err != nil {
		return err
	}
	w.backupDir = destination
	return nil
}

func copyNPPBackup(source, destination string) error {
	bound, err := os.Lstat(source)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bound.Mode().IsRegular() {
		return errors.New("configuration must be a regular file")
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	opened, err := input.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(bound, opened) {
		return errors.New("configuration changed while opening")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(destination), ".copy-*")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	defer output.Close()
	if _, err := io.Copy(output, input); err != nil {
		return err
	}
	if err := output.Sync(); err != nil {
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	// Destination is new, so os.Rename has identical behavior on Windows/Unix.
	return os.Rename(output.Name(), destination)
}

func (w *nppImportWriter) SaveUDLs(items []syntax.UDL) error {
	if err := syntax.SaveUDLs(w.paths[nppimport.UDL], items); err != nil {
		return err
	}
	w.udls = items
	w.completed = append(w.completed, nppimport.UDL)
	return nil
}
func (w *nppImportWriter) SaveShortcuts(items map[string]shortcuts.Chord) error {
	if w.registry == nil {
		var err error
		w.registry, err = shortcuts.Load(w.paths[nppimport.Shortcut], w.catalog)
		if err != nil {
			return err
		}
	}
	candidate := w.registry.Overrides()
	if candidate == nil {
		candidate = map[string]shortcuts.Chord{}
	}
	maps.Copy(candidate, items)
	if err := w.registry.ReplaceOverrides(candidate); err != nil {
		return err
	}
	w.completed = append(w.completed, nppimport.Shortcut)
	return nil
}
func (w *nppImportWriter) SaveMacros(items []macro.Named) error {
	if err := macro.SaveNamed(w.paths[nppimport.Macro], items); err != nil {
		return err
	}
	w.macros = items
	w.completed = append(w.completed, nppimport.Macro)
	return nil
}
func (w *nppImportWriter) SaveRunCommands(items []runcommand.Named) error {
	if err := runcommand.Save(w.paths[nppimport.RunCommand], items); err != nil {
		return err
	}
	w.runs = items
	w.completed = append(w.completed, nppimport.RunCommand)
	return nil
}
func (w *nppImportWriter) MergePreferences(patch nppimport.PreferencesPatch) error {
	base := w.prefs
	merged := patch.Merge(base)
	// Apply only the imported fields to the latest settings on disk so other
	// windows keep their own changes and unknown fields.
	if err := preferences.SaveMerged(w.paths[nppimport.Preference], base, merged); err != nil {
		return err
	}
	w.prefs = merged
	w.completed = append(w.completed, nppimport.Preference)
	return nil
}
func (w *nppImportWriter) SaveSession(stored session.NPPState) error {
	// SaveNPP/LoadNPP remain authoritative for caller-constructed plans too.
	dir, err := os.MkdirTemp("", "vivapad-import-session-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "session.xml")
	if err := session.SaveNPP(path, stored); err != nil {
		return err
	}
	validated, err := session.LoadNPP(path)
	if err != nil {
		return err
	}
	shadow := newModel()
	defer func() {
		for _, doc := range shadow.space.Documents {
			_ = doc.Close()
		}
	}()
	prepared, err := shadow.prepareNPPSession(validated, nil, w.sessionTarget)
	if err != nil {
		return err
	}
	w.prepared = prepared
	native := session.State{Encodings: map[string]string{}, Languages: map[string]string{}, Folds: map[string]session.FoldState{}, ReadOnly: map[string]bool{}, Pinned: map[string]bool{}, RTL: map[string]bool{}, TabColors: map[string]uint8{}}
	for _, item := range prepared.files {
		p := item.doc.Path
		if !slices.Contains(native.Paths, p) {
			native.Paths = append(native.Paths, p)
		}
		if item.file.Language != "" {
			native.Languages[p] = item.language
		}
		if spec, ok := item.doc.SavedEncoding().LegacySpec(); ok {
			native.Encodings[p] = spec.Label
		}
		snapshot := nppSessionDocumentSnapshot{}
		if w.sessionTarget != nil {
			snapshot = w.sessionTarget.documents[p]
		}
		if len(item.file.Folds) > 0 && !snapshot.dirty {
			native.Folds[p] = session.FoldState{Digest: item.doc.DiskDigest(), Headers: slices.Clone(item.file.Folds)}
		}
		if item.file.ReadOnly {
			native.ReadOnly[p] = true
		}
		if item.file.Pinned {
			native.Pinned[p] = true
		}
		if item.file.RTL {
			native.RTL[p] = true
		}
		if item.file.Color > 0 {
			native.TabColors[p] = item.file.Color
		}
	}
	if len(prepared.panes[0]) > 0 {
		native.View.Left = prepared.panes[0][validated.ActiveMain].Path
		native.Active = native.View.Left
		if len(prepared.panes[1]) == 0 {
			native.View.Left = ""
		}
	}
	if len(prepared.panes[1]) > 0 {
		native.View.Split = true
		native.View.Divider = .5
		native.View.ActivePane = validated.ActiveView
		native.View.Right = prepared.panes[1][validated.ActiveSub].Path
		for _, doc := range prepared.panes[1] {
			native.View.RightPaths = append(native.View.RightPaths, doc.Path)
		}
		if validated.ActiveView == 1 {
			native.Active = native.View.Right
		}
	}
	for _, folder := range prepared.folders {
		native.FolderRoots = append(native.FolderRoots, folder.Path)
	}
	native.FolderVisible = len(native.FolderRoots) > 0
	if err := session.Save(w.paths[nppimport.Session], native); err != nil {
		return err
	}
	w.completed = append(w.completed, nppimport.Session)
	return nil
}

func (w *nppImportWriter) close() {
	if w != nil && w.lockFile != nil {
		_ = w.lockFile.Close()
		w.lockFile = nil
	}
	if w != nil && w.prepared != nil {
		w.prepared.close()
		w.prepared = nil
	}
}

func (state *model) reloadNPPImport(w *nppImportWriter) error {
	defer w.close()
	for _, kind := range w.completed {
		switch kind {
		case nppimport.UDL:
			state.udls = w.udls
			clear(state.udlHighlights)
		case nppimport.Shortcut:
			state.shortcuts = w.registry
		case nppimport.Macro:
			state.namedMacros = w.macros
		case nppimport.RunCommand:
			state.namedRuns = w.runs
		case nppimport.Preference:
			state.applyPreferences(w.prefs)
		case nppimport.Session:
			available := map[string]*document.Document{}
			for _, item := range w.prepared.files {
				available[item.doc.Path] = item.doc
			}
			prepared, err := state.prepareNPPSession(w.prepared.stored, available)
			if err != nil {
				return err
			}
			err = state.installNPPSession(prepared)
			w.prepared.opened = slices.DeleteFunc(w.prepared.opened, func(doc *document.Document) bool { return state.documentIndex(doc) >= 0 })
			prepared.close()
			if err != nil {
				return err
			}
		}
	}
	if err := state.shortcuts.Register(state.shortcutCatalog()); err != nil {
		return err
	}
	for _, doc := range state.space.Documents {
		state.configureCode(doc)
	}
	state.invalidator.Invalidate()
	return nil
}
