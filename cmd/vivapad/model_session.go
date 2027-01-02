package main

import (
	"fmt"
	"path/filepath"
	"sync"

	"vivapad/assets"
	"vivapad/internal/document"
	"vivapad/internal/macro"
	"vivapad/internal/preferences"
	"vivapad/internal/projects"
	"vivapad/internal/recent"
	"vivapad/internal/recovery"
	"vivapad/internal/runcommand"
	"vivapad/internal/session"
	"vivapad/internal/sharepack"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
)

func newModelWithFiles(paths []string) *model {
	return newStartupModel(paths, "")
}

func newStartupModel(paths []string, sessionPath string) *model {
	return newStartupModelMode(paths, sessionPath, false)
}

func newStartupModelMode(paths []string, sessionPath string, independent bool) *model {
	return newStartupModelLayout(paths, sharepack.Paths{}, sessionPath, independent)
}

// newStartupModelLayout builds a startup model from an explicit three-layer
// storage layout. sessionPath is passed separately so tests and embedders can
// keep custom session file names.
func newStartupModelLayout(paths []string, layout sharepack.Paths, sessionPath string, independent bool) *model {
	// Decode the embedded PNG while loading preferences, files and recovery.
	// Only the first window needs this result. Avoid a process-wide pixel cache.
	icon := sync.OnceValue(assets.WindowIcon)
	go icon()
	state := newModel()
	state.startupIcon = icon
	state.storage = layout
	state.sessionPath = sessionPath
	state.resolveNotesDir()
	state.overlaySessionRequired = true
	defer state.initCrashGuard()
	defer state.scanLargeRecovery()
	state.independentWindow = independent
	if sessionPath != "" {
		storage := state.storageLayout()
		state.udlPath = storage.UDLFile()
		if definitions, err := syntax.LoadUDLs(state.udlPath); err == nil {
			state.udls = definitions
		} else {
			state.notice = "User languages not restored: " + err.Error()
		}
		_, _ = syntax.LoadLanguagePacks(storage.LangPacksDir())
		state.loadSavedCustomThemes()
		state.loadSavedLogRuleSets()
		state.projectsPath = storage.ProjectsFile()
		if groups, err := projects.Load(state.projectsPath); err == nil {
			state.projects.groups = groups
			if len(groups) != 0 {
				state.projects.selected = 0
			}
		} else {
			state.notice = "Projects not restored: " + err.Error()
		}
		state.closedPath = storage.ClosedFile()
		if entries, err := recent.Load(state.closedPath); err != nil {
			state.notice = "Closed files unavailable: " + err.Error()
		} else {
			state.closedHistory = entries
		}
		state.draftTrashPath = storage.DraftTrashFile()
		state.recentPath = storage.RecentFile()
		if entries, err := recent.Load(state.recentPath); err != nil {
			state.notice = "Recent files unavailable: " + err.Error()
		} else {
			state.recentEntries = entries
		}
		state.macroPath = storage.MacroFile()
		if steps, err := macro.Load(state.macroPath); err != nil {
			state.notice = "Macro unavailable: " + err.Error()
		} else {
			state.macroLast = steps
		}
		state.namedMacroPath = storage.NamedMacrosFile()
		if named, err := macro.LoadNamed(state.namedMacroPath); err != nil {
			state.notice = "Named macros unavailable: " + err.Error()
		} else {
			state.namedMacros = named
		}
		state.runPath = storage.RunFile()
		if named, err := runcommand.Load(state.runPath); err != nil {
			state.notice = "Run commands unavailable: " + err.Error()
		} else {
			state.namedRuns = named
		}
		var shortcutErr error
		state.shortcuts, shortcutErr = shortcuts.Load(storage.ShortcutsFile(), state.shortcutCatalog())
		if shortcutErr != nil {
			state.notice = "Shortcuts not restored: " + shortcutErr.Error()
		}
		state.preferencesPath = storage.SettingsFile()
		state.localStatePath = storage.LocalStateFile()
		if stored, err := preferences.Load(state.preferencesPath); err != nil {
			state.notice = "Settings not restored: " + err.Error()
		} else {
			if local, localErr := preferences.LoadLocal(state.localStatePath); localErr != nil {
				state.notice = "Window and history state not restored: " + localErr.Error()
			} else if !local.IsZero() {
				stored.SetLocal(local)
			} else if legacy := stored.Local(); !legacy.IsZero() {
				// First run after the split: migrate volatile values that older
				// versions kept in settings.json into the machine-local store.
				_ = preferences.SaveLocal(state.localStatePath, legacy)
			}
			state.applyPreferences(stored)
			state.preferencesBase = stored
		}
		state.sessionDraftsPath = storage.SessionDraftsFile()
		state.recoveryPath = storage.RecoveryFile()
		state.windowRecoveryRoot = filepath.Dir(sessionPath)
		if independent {
			// A new window keeps its crash state in an isolated directory so it
			// can never overwrite the main window's recovery records.
			root, lock, rootErr := newWindowRecoveryRoot(sessionPath)
			if rootErr != nil {
				state.notice = "Window recovery unavailable: " + rootErr.Error()
				state.windowRecoveryRoot = ""
				state.recoveryPath = ""
				state.sessionDraftsPath = ""
			} else {
				state.windowRecoveryRoot = root
				state.windowRecoveryLock = lock
				state.recoveryPath = filepath.Join(root, "recovery.json")
				state.sessionDraftsPath = filepath.Join(root, "session-drafts.json")
				state.recoveryWriter = recovery.NewWriter(state.recoveryPath, state.invalidator.Invalidate)
			}
		} else {
			state.recoveryWriter = recovery.NewWriter(state.recoveryPath, state.invalidator.Invalidate)
		}
	}
	var stored session.State
	var sessionErr error
	if sessionPath != "" && (independent || state.restorePreviousSession) {
		stored, sessionErr = session.Load(sessionPath)
	}
	if independent {
		state.openArguments(paths, stored.Encodings)
		state.restoreSessionLanguages(stored.Languages)
		state.paneDocs[0] = state.space.Current()
		state.resetPaneOwnership()
		state.restoreStartupExtras()
		return state
	}
	if state.restorePreviousSession {
		state.documentMapVisible = stored.DocumentMapVisible
	}
	if len(paths) != 0 {
		if state.restorePreviousSession {
			state.openArguments(paths, stored.Encodings)
			state.restoreSessionLanguages(stored.Languages)
			state.restoreSessionFolds(stored.Folds)
			state.restoreSessionReadOnly(stored.ReadOnly)
			state.restoreSessionPinned(stored.Pinned)
			state.restoreSessionDirection(stored.RTL)
			state.restoreTabColors(stored.TabColors)
			argsOpenedFolder := state.folderVisible
			state.restoreFolderWorkspace(stored)
			if argsOpenedFolder {
				state.folderVisible = true
			}
			state.restoreFunctionDock(stored)
		} else {
			state.openArguments(paths, nil)
		}
		state.paneDocs[0] = state.space.Current()
		state.resetPaneOwnership()
		state.restoreStartupDraftsOrRecovery(state.space.Current(), stored.Paths)
		state.restoreStartupExtras()
		return state
	}
	if sessionPath == "" {
		return state
	}
	if !state.restorePreviousSession {
		state.paneDocs[0] = state.space.Current()
		state.resetPaneOwnership()
		state.restoreRecovery(nil)
		state.restoreStartupExtras()
		if state.splitEnabled {
			state.requestInitialViewFocus()
		}
		return state
	}
	if sessionErr != nil {
		state.notice = "Session not restored: " + sessionErr.Error()
	} else {
		for _, path := range stored.Paths {
			if err := state.openRecordedSessionPath(path, stored.Encodings[path]); err != nil {
				state.notice = "Session file unavailable: " + filepath.Base(path)
			}
		}
		state.restoreSessionLanguages(stored.Languages)
		state.restoreSessionFolds(stored.Folds)
		for index, doc := range state.space.Documents {
			if doc.Path == stored.Active {
				state.space.Select(index)
				break
			}
		}
	}
	state.paneDocs[0] = state.space.Current()
	state.resetPaneOwnership()
	state.restoreSessionReadOnly(stored.ReadOnly)
	state.restoreSessionPinned(stored.Pinned)
	state.restoreSessionDirection(stored.RTL)
	state.restoreTabColors(stored.TabColors)
	if sessionErr == nil {
		state.restoreFolderWorkspace(stored)
		state.restoreFunctionDock(stored)
		state.applySessionView(stored.View)
	}
	state.restoreStartupDraftsOrRecovery(nil, stored.Paths)
	state.restoreStartupExtras()
	if state.splitEnabled {
		// The restored active view should accept input on the first frame.
		state.requestInitialViewFocus()
	}
	return state
}

func (state *model) openRecordedSessionPath(path, label string) error {
	if label == "" {
		return state.space.OpenRecorded(path, document.UTF8)
	}
	format, ok := document.EncodingFromLabel(label)
	if !ok || !format.IsLegacy() {
		return fmt.Errorf("unsupported session encoding %q", label)
	}
	return state.space.OpenRecorded(path, format)
}

func (state *model) restoreStartupDraftsOrRecovery(explicitActive *document.Document, storedPaths []string) {
	if !state.restorePreviousSession {
		state.restoreRecovery(explicitActive)
		return
	}
	switch state.restoreRecoveryWithStatus(explicitActive) {
	case recoveryMissing:
		state.restoreSessionDrafts(explicitActive, storedPaths)
	case recoveryLoadFailed:
		recoveryNotice := state.notice
		state.restoreSessionDrafts(explicitActive, storedPaths)
		if recoveryNotice != "" && state.notice != recoveryNotice {
			if state.notice == "" {
				state.notice = recoveryNotice
			} else {
				state.notice = recoveryNotice + "; " + state.notice
			}
		}
	case recoveryLoaded:
		// A valid recovery record (populated or empty) is authoritative over session drafts.
	}
}

func (state *model) clearRecoveryOnClose() error {
	state.shutdownLightRecovery(true)
	if state.recoveryWriter != nil {
		_ = state.recoveryWriter.Wait()
	}
	if state.recoveryPath == "" {
		return nil
	}
	remove := state.removeRecovery
	if remove == nil {
		remove = recovery.Clear
	}
	return remove(state.recoveryPath)
}

func (state *model) preserveUnrestoredDrafts() error {
	if !state.unrestoredDrafts || state.sessionDraftsPath == "" {
		return nil
	}
	preserve := state.preserveDraftsBackup
	if preserve == nil {
		preserve = session.PreserveDraftsBackup
	}
	_, err := preserve(state.sessionDraftsPath)
	return err
}

func (state *model) buildSessionCloseState() (session.State, session.DraftState) {
	liveDocs := make(map[*document.Document]bool, len(state.space.Documents))
	for _, doc := range state.space.Documents {
		liveDocs[doc] = true
	}

	stored := session.State{}
	drafts := session.EmptyDraftState()
	stored.FolderRoots = append([]string(nil), state.folderRoots...)
	stored.FolderVisible = state.folderVisible
	stored.DocumentMapVisible = state.documentMapVisible
	stored.FunctionListVisible = state.functionListVisible
	stored.DocumentListVisible = state.documentListVisible
	stored.ActiveLeftDock = state.activeLeftDock
	if stored.ActiveLeftDock == "characters" || stored.ActiveLeftDock == "projects" {
		stored.ActiveLeftDock = ""
	}
	persistedIndex := 0
	for _, doc := range state.closingDocs {
		var draft session.DraftTab
		var addedDraft bool
		if liveDocs[doc] && doc.Dirty() && state.willStoreInSession(doc) {
			draft, addedDraft = state.sessionDraftSnapshot(doc, persistedIndex)
		}
		hasPath := doc.DiskPath() != ""
		if !addedDraft && !hasPath {
			continue
		}
		persistedIndex++
		if addedDraft {
			drafts.Tabs = append(drafts.Tabs, draft)
			draftIdx := len(drafts.Tabs) - 1
			if doc == state.closingActive {
				drafts.Active = draftIdx
			}
			if state.closingSplit {
				if doc == state.closingPaneDocs[0] {
					drafts.LeftActive = draftIdx
				}
				if doc == state.closingPaneDocs[1] {
					drafts.RightActive = draftIdx
				}
			}
		}
		if hasPath {
			persistPath := state.persistentDocPath(doc)
			stored.Paths = append(stored.Paths, persistPath)
			settings, closed := state.closingTabSettings[doc]
			if !closed {
				settings = state.sessionSettingsForTab(doc)
			}
			if len(settings.folds.Headers) != 0 {
				if stored.Folds == nil {
					stored.Folds = make(map[string]session.FoldState)
				}
				stored.Folds[persistPath] = settings.folds
			}
			if settings.languageSelected {
				if stored.Languages == nil {
					stored.Languages = make(map[string]string)
				}
				stored.Languages[persistPath] = settings.language
			}
			if settings.readOnly {
				if stored.ReadOnly == nil {
					stored.ReadOnly = make(map[string]bool)
				}
				stored.ReadOnly[persistPath] = true
			}
			if settings.pinned {
				if stored.Pinned == nil {
					stored.Pinned = make(map[string]bool)
				}
				stored.Pinned[persistPath] = true
			}
			if doc.RTL {
				if stored.RTL == nil {
					stored.RTL = make(map[string]bool)
				}
				stored.RTL[persistPath] = true
			}
			if settings.color > 0 {
				if stored.TabColors == nil {
					stored.TabColors = make(map[string]uint8)
				}
				stored.TabColors[persistPath] = settings.color
			}
			if spec, ok := doc.SavedEncoding().LegacySpec(); ok {
				if stored.Encodings == nil {
					stored.Encodings = make(map[string]string)
				}
				stored.Encodings[persistPath] = spec.Label
			}
		}
	}
	if state.closingActive != nil {
		stored.Active = state.persistentDocPath(state.closingActive)
	}
	if stored.Active != "" {
		found := false
		for _, path := range stored.Paths {
			found = found || path == stored.Active
		}
		if !found {
			stored.Active = ""
		}
	}
	if state.closingSplit {
		stored.View = session.ViewState{Split: true, Horizontal: state.closingSplitHorizontal, ActivePane: state.closingActivePane, Divider: state.closingDivider}
		if doc := state.closingPaneDocs[0]; doc != nil {
			stored.View.Left = doc.DiskPath()
		}
		if doc := state.closingPaneDocs[1]; doc != nil {
			stored.View.Right = doc.DiskPath()
		}
		for _, doc := range state.closingDocs {
			if doc.DiskPath() != "" && state.closingOwners[doc] == 1 {
				stored.View.RightPaths = append(stored.View.RightPaths, doc.Path)
			}
		}
		if len(drafts.Tabs) != 0 {
			drafts.Split, drafts.ActivePane, drafts.Divider = true, state.closingActivePane, state.closingDivider
		}
	}
	return stored, drafts
}

func (state *model) persistSession() bool {
	// Update discard approvals retire journals only when installation actually
	// invokes quit. A failed installation leaves subscriptions and edits intact.
	if state.independentWindow {
		state.shutdownOverlayJournals(true)
		if err := state.clearRecoveryOnClose(); err != nil {
			state.notice = "Recovery not cleared: " + err.Error()
			return false
		}
		if state.sessionDraftsPath != "" && !state.unrestoredDrafts {
			_ = session.ClearDrafts(state.sessionDraftsPath)
		}
		state.clearWindowRecoveryRoot()
		state.closingAccepted = true
		return true
	}
	if state.sessionPath == "" {
		if err := state.clearRecoveryOnClose(); err != nil {
			state.notice = "Recovery not cleared: " + err.Error()
			return false
		}
		state.shutdownOverlayJournals(true)
		state.closingAccepted = true
		return true
	}
	if !state.restorePreviousSession {
		if err := state.clearRecoveryOnClose(); err != nil {
			state.notice = "Recovery not cleared: " + err.Error()
			return false
		}
		state.shutdownOverlayJournals(true)
		state.closingAccepted = true
		if err := session.Clear(state.sessionPath); err != nil {
			state.notice = "Session not cleared: " + err.Error()
		}
		if state.sessionDraftsPath != "" && !state.unrestoredDrafts {
			if err := session.ClearDrafts(state.sessionDraftsPath); err != nil {
				state.notice = "Session drafts not cleared: " + err.Error()
			}
		}
		state.closingDocs, state.closingActive = nil, nil
		state.closingTabSettings = nil
		state.closingOwners, state.closingPaneDocs = nil, [2]*document.Document{}
		return true
	}

	stored, drafts := state.buildSessionCloseState()
	if state.sessionDraftsPath != "" {
		if len(drafts.Tabs) != 0 {
			if err := state.preserveUnrestoredDrafts(); err != nil {
				state.notice = "Session drafts backup failed: " + err.Error()
				return false
			}
			if err := session.SaveDrafts(state.sessionDraftsPath, drafts); err != nil {
				state.notice = "Session drafts not saved: " + err.Error()
				return false
			}
			state.unrestoredDrafts = false
		}
	}
	if err := state.clearRecoveryOnClose(); err != nil {
		state.notice = "Recovery not cleared: " + err.Error()
		return false
	}
	if state.sessionDraftsPath != "" && len(drafts.Tabs) == 0 && !state.unrestoredDrafts {
		if err := session.ClearDrafts(state.sessionDraftsPath); err != nil {
			state.notice = "Session drafts not cleared: " + err.Error()
		}
	}
	state.shutdownOverlayJournals(true)
	state.closingAccepted = true
	if err := session.Save(state.sessionPath, stored); err != nil {
		state.notice = "Session not saved: " + err.Error()
	}
	state.closingDocs, state.closingActive = nil, nil
	state.closingTabSettings = nil
	state.closingOwners, state.closingPaneDocs = nil, [2]*document.Document{}
	return true
}

type sessionTabSettings struct {
	folds            session.FoldState
	language         string
	languageSelected bool
	readOnly, pinned bool
	color            uint8
}

func (state *model) sessionSettingsForTab(doc *document.Document) sessionTabSettings {
	mode, selected := state.languages[doc]
	settings := sessionTabSettings{
		language: mode, languageSelected: selected,
		readOnly: state.readOnly[doc], pinned: state.isPinned(doc), color: state.tabColors[doc],
	}
	// Fold rows from a discarded draft cannot be paired with the saved digest.
	if !doc.Dirty() {
		settings.folds = session.FoldState{Digest: doc.DiskDigest(), Headers: state.foldHeaders(doc)}
	}
	return settings
}
