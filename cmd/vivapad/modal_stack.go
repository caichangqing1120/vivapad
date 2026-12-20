package main

import "github.com/vivaui/viva/gfx"

type modalPriority uint8

const (
	// modalPrioritySystem sits above context menus and the command palette chord.
	modalPrioritySystem modalPriority = iota
	// modalPriorityOverlay sits above status popups and modeless search panels.
	modalPriorityOverlay
	// modalPriorityDialog covers all standard blocking modal dialogs.
	modalPriorityDialog
)

// modalDescriptor is the single authoritative declaration for a blocking modal
// layer across focus restoration, file drop, window close, shortcuts, and keys.
type modalDescriptor struct {
	name            string
	priority        modalPriority
	active          func(*model) bool
	blocksFocus     bool
	blocksFileDrop  bool
	blocksShortcuts bool
	blocksClose     bool
	closeAction     func(*model)
	closeNotice     func(*model) string
	inputTarget     func(*model, gfx.ID) bool
	shortcutHandler func(*model, gfx.KeyEvent) gfx.EventResult
	keyHandler      func(*model, gfx.KeyEvent) (gfx.EventResult, bool)
}

var modalRegistry []modalDescriptor

func init() {
	modalRegistry = []modalDescriptor{
		{
			name:            "large-overlay",
			priority:        modalPrioritySystem,
			active:          func(s *model) bool { return s.overlayModal() },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel the large-file operation before closing", "请先完成或取消大文件操作，再关闭窗口")
			},
			shortcutHandler: func(s *model, event gfx.KeyEvent) gfx.EventResult {
				s.refuseLargeModalKey(event)
				return gfx.EventResult{Handled: true, Repaint: true}
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				s.refuseLargeModalKey(event)
				return gfx.EventResult{Handled: true, Repaint: true}, true
			},
		},
		{
			name:            "hex-view",
			priority:        modalPrioritySystem,
			active:          func(s *model) bool { return s.hexView != nil },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeAction: func(s *model) {
				s.closeHexView()
				s.invalidator.Invalidate()
			},
			inputTarget: func(s *model, target gfx.ID) bool {
				return s.hexTextInput(target) != nil
			},
			shortcutHandler: func(s *model, event gfx.KeyEvent) gfx.EventResult {
				return s.hexKey(event, true)
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				res := s.hexKey(event, false)
				if !res.Handled && (event.Target == editorID || event.Target == rightEditorID) {
					res.Handled = true
				}
				return res, true
			},
		},
		{
			name:            "command-palette",
			priority:        modalPriorityOverlay,
			active:          func(s *model) bool { return s.commandPalette != nil },
			blocksFocus:     false, // Checked explicitly in editorCommandFocusBlocked.
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeAction: func(s *model) {
				s.closeCommandPalette()
				s.requestEditorCommandFocus()
			},
			inputTarget: func(_ *model, target gfx.ID) bool { return target == paletteInputID },
			shortcutHandler: func(s *model, event gfx.KeyEvent) gfx.EventResult {
				binding, ok := eventShortcut(event)
				return gfx.EventResult{Handled: event.Target != paletteInputID || ok && findShortcut(s.shortcuts, binding) != ""}
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				res := s.paletteKey(event)
				if !res.Handled && (event.Target == editorID || event.Target == rightEditorID) {
					res.Handled = true
				}
				return res, true
			},
		},
		{
			name:            "npp-import",
			priority:        modalPriorityOverlay,
			active:          func(s *model) bool { return s.nppImport != nil },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeAction:     func(s *model) { s.closeNPPImportDialog() },
			inputTarget:     func(s *model, target gfx.ID) bool { return s.nppImport.textInput(target) != nil },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				s.refuseLargeModalKey(event)
				if event.Key == gfx.KeyEscape {
					if !event.Release && s.closeNPPImportDialog() {
						return gfx.EventResult{Handled: true, Repaint: true, Focus: s.commandEditorFocusID()}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == editorID || event.Target == rightEditorID {
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{}, true
			},
		},
		{
			name:            "batch-convert",
			priority:        modalPriorityOverlay,
			active:          func(s *model) bool { return s.batchConvert != nil },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeAction:     func(s *model) { s.closeBatchConvertDialog() },
			inputTarget:     func(s *model, target gfx.ID) bool { return s.batchConvert.textInput(target) != nil },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release && s.closeBatchConvertDialog() {
						return gfx.EventResult{Handled: true, Repaint: true, Focus: s.commandEditorFocusID()}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == editorID || event.Target == rightEditorID {
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{}, true
			},
		},
		{
			name:            "m5-dialog",
			priority:        modalPriorityOverlay,
			active:          func(s *model) bool { return s.m5 != nil },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeAction:     func(s *model) { s.closeM5Dialog() },
			inputTarget:     func(s *model, target gfx.ID) bool { return s.m5TextInput(target) != nil },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.closeM5Dialog()
						return gfx.EventResult{Handled: true, Repaint: true, Focus: s.commandEditorFocusID()}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == editorID || event.Target == rightEditorID {
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{}, true
			},
		},
		{
			name:            "shortcut-mapper",
			priority:        modalPriorityOverlay,
			active:          func(s *model) bool { return s.mapper != nil },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeAction:     func(s *model) { s.closeShortcutMapper() },
			inputTarget: func(s *model, target gfx.ID) bool {
				return s.mapper != nil && !s.mapper.capturing && target == mapperSearchID
			},
			shortcutHandler: func(s *model, event gfx.KeyEvent) gfx.EventResult {
				return s.shortcutMapperKey(event, true)
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				res := s.shortcutMapperKey(event, false)
				if !res.Handled && (event.Target == editorID || event.Target == rightEditorID) {
					res.Handled = true
				}
				return res, true
			},
		},
		{
			name:     "update-prompt",
			priority: modalPriorityOverlay,
			active: func(s *model) bool {
				return s.updates.downgradePrompt || (s.updates.autoPrompt && !s.otherDialogOpen() && s.menuOpen < 0 && !s.winAppMenuOpen && !s.menuOverflowOpen)
			},
			blocksFocus:     false, // Checked explicitly in editorDialogOpen / editorCommandFocusBlocked.
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				if s.updates.downgradePrompt {
					return s.tr("Confirm or cancel downgrade before exiting", "请先确认或取消降级后再退出")
				}
				return s.tr("Install or dismiss the update prompt before exiting", "请先处理更新提示后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						if s.updates.downgradePrompt {
							s.updates.downgradePrompt = false
						} else {
							s.updates.autoPrompt = false
						}
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == editorID || event.Target == rightEditorID {
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{}, true
			},
		},
		{
			name:            "save-session-options",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.saveSessionOptionsOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel Save Session before closing", "请先完成或取消保存会话后再关闭")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Release || event.Repeat {
					return gfx.EventResult{Handled: true}, true
				}
				if event.Key == gfx.KeyEscape {
					s.saveSessionOptionsOpen = false
				} else if event.Key == gfx.KeyEnter {
					switch event.Target {
					case saveSessionCancelID, saveSessionHeaderCloseID:
						s.saveSessionOptionsOpen = false
					case saveSessionWorkspaceID:
						if s.folderVisible {
							s.saveSessionIncludeWorkspace = !s.saveSessionIncludeWorkspace
						}
					default:
						s.saveNPPSession(s.saveSessionIncludeWorkspace)
					}
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			},
		},
		{
			name:            "column-dialog",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.columnDialogOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel Column Editor before closing", "请先完成或取消列块编辑器后再关闭")
			},
			inputTarget: func(s *model, target gfx.ID) bool { return s.columnField(target) },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.columnDialogOpen = false
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Key == gfx.KeyEnter && s.columnField(event.Target) {
					if !event.Release {
						s.applyColumnDialog()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if s.columnField(event.Target) {
					return gfx.EventResult{}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "preferences",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.preferencesOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Preferences before exiting", "请先关闭偏好设置后再退出")
			},
			inputTarget: func(s *model, target gfx.ID) bool {
				return s.preferencesSearchField(target) || s.adminSaveCacheField(target) || s.globalHotkeyField(target) || s.printPreferenceField(target) || s.prefStyleField(target) || (s.preferencesPage == preferencesShortcutsPage && target == prefMapperSearchID)
			},
			shortcutHandler: func(s *model, event gfx.KeyEvent) gfx.EventResult {
				if s.preferencesPage == preferencesShortcutsPage && s.prefMapper != nil && s.prefMapper.capturing {
					return s.shortcutMapperKeyFor(s.prefMapper, event, true, true)
				}
				if s.preferencesSearchField(event.Target) || s.adminSaveCacheField(event.Target) || s.globalHotkeyField(event.Target) || s.printPreferenceField(event.Target) || s.prefStyleField(event.Target) || (s.preferencesPage == preferencesShortcutsPage && event.Target == prefMapperSearchID) {
					return gfx.EventResult{}
				}
				return gfx.EventResult{Handled: true}
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if s.preferencesPage == preferencesShortcutsPage && s.prefMapper != nil && s.prefMapper.capturing {
					return s.shortcutMapperKeyFor(s.prefMapper, event, false, true), true
				}
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.escapePreferences()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Key == gfx.KeyEnter && s.adminSaveCacheField(event.Target) {
					if !event.Release {
						s.applyAdminSaveCacheDraft()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Key == gfx.KeyEnter && s.globalHotkeyField(event.Target) {
					if !event.Release {
						s.applyGlobalHotkeyDraft()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if s.preferencesSearchField(event.Target) || s.adminSaveCacheField(event.Target) || s.globalHotkeyField(event.Target) || s.printPreferenceField(event.Target) || s.prefStyleField(event.Target) || (s.preferencesPage == preferencesShortcutsPage && event.Target == prefMapperSearchID) {
					return gfx.EventResult{}, true
				}
				if event.Release {
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			},
		},
		{
			name:            "run-dialog",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.runDialogOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel Run before closing", "请先完成或取消运行对话框后再关闭")
			},
			inputTarget: func(_ *model, target gfx.ID) bool { return target == runDialogInputID || target == runDialogNameID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				switch event.Key {
				case gfx.KeyEscape:
					if !event.Release {
						s.cancelRunDialog()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				case gfx.KeyEnter:
					if event.Target == runDialogInputID || event.Target == runDialogNameID {
						if !event.Release {
							s.applyRunDialog()
							return gfx.EventResult{Handled: true, Repaint: true}, true
						}
						return gfx.EventResult{Handled: true}, true
					}
				}
				if event.Target == runDialogInputID || event.Target == runDialogNameID {
					return gfx.EventResult{}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "extensions",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.extensions != nil && s.extensions.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Extensions before exiting", "请先关闭扩展管理窗口后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if es := s.extensions; es.pending != nil && !event.Release {
					step := 0
					switch event.Key {
					case gfx.KeyUp:
						step = -1
					case gfx.KeyDown:
						step = 1
					case gfx.KeyPageUp:
						step = -max(1, es.consentVisible)
					case gfx.KeyPageDown:
						step = max(1, es.consentVisible)
					case gfx.KeyHome:
						step = -len(es.pending.cmd.Permissions)
					case gfx.KeyEnd:
						step = len(es.pending.cmd.Permissions)
					}
					if step != 0 {
						es.consentOffset = min(max(0, es.consentOffset+step), max(0, len(es.pending.cmd.Permissions)-max(1, es.consentVisible)))
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
				}
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Key == gfx.KeyEscape && !event.Release {
					if s.extensions.pending != nil {
						s.denyExtensionConsent()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					s.closeExtensionsDialog()
					return gfx.EventResult{Handled: true, Repaint: true, Focus: s.commandEditorFocusID()}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "share-pack",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.sharePackUI.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Share Pack & Sync before exiting", "请先关闭团队配置分享窗口后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Key == gfx.KeyEscape && !event.Release {
					s.closeSharePackDialog()
					return gfx.EventResult{Handled: true, Repaint: true, Focus: s.commandEditorFocusID()}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "log-merge",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.logMergeUI != nil && s.logMergeUI.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Merge Logs before exiting", "请先关闭多日志合并窗口后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Key == gfx.KeyEscape && !event.Release {
					if s.logMergeUI != nil && !s.logMergeUI.busy {
						s.closeLogMergeDialog()
						return gfx.EventResult{Handled: true, Repaint: true, Focus: s.commandEditorFocusID()}, true
					}
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "local-history",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.localHistoryUI != nil && s.localHistoryUI.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Local History before exiting", "请先关闭本地历史记录窗口后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				return s.handleLocalHistoryKey(event), true
			},
		},
		{
			name:            "draft-trash",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.draftTrashUI != nil && s.draftTrashUI.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Closed Drafts before exiting", "请先关闭草稿回收站窗口后再退出")
			},
			inputTarget: func(_ *model, target gfx.ID) bool { return target == draftTrashFilterID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				return s.handleDraftTrashKey(event), true
			},
		},
		{
			name:            "time-slice",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.timeSliceUI != nil && s.timeSliceUI.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Slice Log by Time Window before exiting", "请先关闭按时间窗截取日志窗口后再退出")
			},
			inputTarget: func(s *model, target gfx.ID) bool { return s.timeSliceField(target) != nil },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.closeTimeSliceDialog()
						return gfx.EventResult{Handled: true, Repaint: true, Focus: s.commandEditorFocusID()}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Key == gfx.KeyEnter {
					if !event.Release && !s.timeSliceUI.running {
						s.runTimeSliceExtract()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if s.timeSliceField(event.Target) != nil {
					return gfx.EventResult{}, true
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			},
		},
		{
			name:            "clipboard-ring",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.clipboardRingUI != nil && s.clipboardRingUI.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Clipboard History before exiting", "请先关闭剪贴板历史窗口后再退出")
			},
			inputTarget: func(_ *model, target gfx.ID) bool { return target == clipboardRingFilterID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				return s.handleClipboardRingKey(event), true
			},
		},
		{
			name:            "snippets",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.snippetsUI != nil && s.snippetsUI.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Code Snippets before exiting", "请先关闭代码片段库后再退出")
			},
			inputTarget: func(s *model, target gfx.ID) bool { return s.snippetFieldTarget(target) != nil },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				return s.handleSnippetsKey(event), true
			},
		},
		{
			name:            "onboarding",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.onboarding.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Welcome Guide before exiting", "请先关闭欢迎引导窗口后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.closeOnboardingDialog()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == editorID || event.Target == rightEditorID {
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{}, true
			},
		},
		{
			name:            "feedback",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.feedback.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Feedback dialog before exiting", "请先关闭反馈对话框后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.closeFeedbackDialog()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == editorID || event.Target == rightEditorID {
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{}, true
			},
		},
		{
			name:            "help",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.helpMode != noHelp },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Help dialog before exiting", "请先关闭帮助对话框后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.closeHelp()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == editorID || event.Target == rightEditorID {
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{}, true
			},
		},
		{
			name:            "web-search",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.webSearchOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Search Engine settings before exiting", "请先关闭搜索引擎设置后再退出")
			},
			inputTarget: func(_ *model, target gfx.ID) bool { return target == webSearchTemplateID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				switch {
				case event.Key == gfx.KeyEscape:
					if !event.Release {
						s.closeWebSearchSettings()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				case event.Key == gfx.KeyEnter && event.Target == webSearchTemplateID:
					if !event.Release {
						s.saveWebSearchSettings()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				case event.Target == editorID || event.Target == rightEditorID:
					return gfx.EventResult{Handled: true}, true
				default:
					return gfx.EventResult{}, true
				}
			},
		},
		{
			name:            "summary",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.summaryOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Summary before exiting", "请先关闭文档摘要窗口后再退出")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Release {
					return gfx.EventResult{Handled: true}, true
				}
				if event.Key == gfx.KeyEscape || event.Key == gfx.KeyEnter {
					s.summaryOpen = false
					return gfx.EventResult{Handled: true, Repaint: true, Focus: s.commandEditorFocusID()}, true
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			},
		},
		{
			name:            "windows-dialog",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.windowsDialogOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Windows dialog before exiting", "请先关闭窗口管理对话框后再退出")
			},
			shortcutHandler: func(s *model, event gfx.KeyEvent) gfx.EventResult {
				if event.Key == gfx.KeyUnknown && event.Text == " " {
					return s.windowsDialogSpace(event)
				}
				return gfx.EventResult{Handled: true}
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				return s.windowsDialogKey(event), true
			},
		},
		{
			name:            "tab-picker",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.tabPicker.open },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeAction: func(s *model) {
				s.closeTabOverflowPicker(true)
			},
			inputTarget: func(_ *model, target gfx.ID) bool { return target == tabPickerInputID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				return s.handleTabOverflowPickerKey(event)
			},
		},
		{
			name:            "macro-dialog",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.macroSaveOpen || s.macroRunOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel the macro dialog before closing", "请先完成或取消宏对话框后再关闭")
			},
			inputTarget: func(_ *model, target gfx.ID) bool { return target == macroNameID || target == macroCountID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.closeMacroDialog()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Key == gfx.KeyEnter && (event.Target == macroNameID || event.Target == macroCountID) {
					if !event.Release {
						s.applyMacroDialog()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == macroNameID || event.Target == macroCountID {
					return gfx.EventResult{}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "hash-dialog",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.hashDialogOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Close Hash tool before exiting", "请先关闭哈希计算工具后再退出")
			},
			inputTarget: func(s *model, target gfx.ID) bool { return s.hashMode == hashFromText && target == hashInputID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.closeHashDialog()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if s.hashMode == hashFromText && event.Target == hashInputID {
					return gfx.EventResult{}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "date-time-dialog",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.dateTimeDialogOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel Date Time settings before closing", "请先完成或取消日期时间设置后再关闭")
			},
			inputTarget: func(_ *model, target gfx.ID) bool { return target == dateTimeFieldID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.closeDateTimeDialog()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Key == gfx.KeyEnter && event.Target == dateTimeFieldID {
					if !event.Release {
						s.applyDateTimeSettings()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if event.Target == dateTimeFieldID {
					return gfx.EventResult{}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "rename-dialog",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.renameDoc != nil || s.renamePlan != nil },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel Rename before closing", "请先完成或取消重命名后再关闭")
			},
			inputTarget: func(s *model, target gfx.ID) bool { return s.renameDoc != nil && target == renameFieldID },
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyEscape {
					if !event.Release {
						s.cancelRename()
						return gfx.EventResult{Handled: true, Repaint: true}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				if s.renameDoc != nil {
					if event.Key == gfx.KeyEnter && event.Target == renameFieldID {
						if !event.Release {
							s.applyUntitledRename()
							return gfx.EventResult{Handled: true, Repaint: true}, true
						}
						return gfx.EventResult{Handled: true}, true
					}
					if event.Target == renameFieldID {
						return gfx.EventResult{}, true
					}
					return gfx.EventResult{Handled: true}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "trash-confirm",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.pendingTrash != nil },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel Move to Recycle Bin before closing", "请先完成或取消移到回收站确认后再关闭")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Release {
					return gfx.EventResult{Handled: true}, true
				}
				switch event.Key {
				case gfx.KeyEscape:
					s.dismissTrash()
					return gfx.EventResult{Handled: true, Repaint: true}, true
				case gfx.KeyEnter:
					if event.Target == trashCancelID {
						s.dismissTrash()
					} else {
						s.confirmTrash()
					}
					return gfx.EventResult{Handled: true, Repaint: true}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "replace-confirm",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.replaceConfirmOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel Replace in Files before closing", "请先完成或取消多文件替换后再关闭")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Release {
					return gfx.EventResult{Handled: true}, true
				}
				switch event.Key {
				case gfx.KeyEscape:
					s.cancelReplacePreview()
					return gfx.EventResult{Handled: true, Repaint: true}, true
				case gfx.KeyEnter:
					if event.Repeat || s.filesApplying {
						return gfx.EventResult{Handled: true}, true
					}
					if event.Target == replaceCancelID {
						s.cancelReplacePreview()
					} else if event.Target.Scope() != replaceFileCheckScope && s.replacePlan != nil && s.selectedReplaceFileCount() > 0 {
						s.startReplaceApply()
					}
					return gfx.EventResult{Handled: true, Repaint: true}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "large-replace-confirm",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.largeReplaceConfirmOpen },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel large file replacement before closing", "请先完成或取消大文件替换后再关闭")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Release {
					return gfx.EventResult{Handled: true}, true
				}
				switch event.Key {
				case gfx.KeyEscape:
					s.cancelLargeReplace()
					return gfx.EventResult{Handled: true, Repaint: true}, true
				case gfx.KeyEnter:
					if event.Repeat {
						return gfx.EventResult{Handled: true}, true
					}
					if s.largeReplace != nil && !s.largeReplace.applying {
						switch event.Target {
						case largeReplaceCancelID, largeReplaceHeaderCloseID:
							s.cancelLargeReplace()
						default:
							s.startLargeReplaceApply()
						}
					}
					return gfx.EventResult{Handled: true, Repaint: true}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "pending-close",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.pendingClose >= 0 },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel saving changes before closing", "请先完成或取消保存确认后再关闭")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Release {
					return gfx.EventResult{Handled: true}, true
				}
				switch event.Key {
				case gfx.KeyEscape:
					s.cancelClose()
					return gfx.EventResult{Handled: true, Repaint: true}, true
				case gfx.KeyEnter:
					if event.Repeat {
						return gfx.EventResult{Handled: true}, true
					}
					switch event.Target {
					case cancelCloseID, closeHeaderCloseID:
						s.cancelClose()
					case discardID:
						s.finishClose(true)
					default:
						s.finishClose(false)
					}
					return gfx.EventResult{Handled: true, Repaint: true}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
		{
			name:            "pending-reload",
			priority:        modalPriorityDialog,
			active:          func(s *model) bool { return s.pendingReload >= 0 },
			blocksFocus:     true,
			blocksFileDrop:  true,
			blocksShortcuts: true,
			blocksClose:     true,
			closeNotice: func(s *model) string {
				return s.tr("Finish or cancel Reload from Disk before closing", "请先完成或取消从磁盘重新加载后再关闭")
			},
			keyHandler: func(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
				if event.Key == gfx.KeyTab {
					return gfx.EventResult{}, true
				}
				if event.Release {
					return gfx.EventResult{Handled: true}, true
				}
				switch event.Key {
				case gfx.KeyEscape:
					s.cancelReload()
					return gfx.EventResult{Handled: true, Repaint: true}, true
				case gfx.KeyEnter:
					if event.Target == reloadCancelID {
						s.cancelReload()
					} else {
						index := s.pendingReload
						s.pendingReload = -1
						s.reloadDocument(index, true)
						s.requestEditorCommandFocus()
					}
					return gfx.EventResult{Handled: true, Repaint: true}, true
				}
				return gfx.EventResult{Handled: true}, true
			},
		},
	}
}

// activeBlockingModal returns the topmost active modal descriptor, or nil.
func (state *model) activeBlockingModal() *modalDescriptor {
	for i := range modalRegistry {
		if modalRegistry[i].active(state) {
			return &modalRegistry[i]
		}
	}
	return nil
}

// hasBlockingModal reports whether any blocking modal layer is active.
func (state *model) hasBlockingModal() bool {
	return state.activeBlockingModal() != nil
}

// hasFocusBlockingModal reports whether any focus-blocking modal dialog is open.
func (state *model) hasFocusBlockingModal() bool {
	for i := range modalRegistry {
		if modalRegistry[i].blocksFocus && modalRegistry[i].active(state) {
			return true
		}
	}
	return false
}

// blocksFileDrop reports whether drag-and-drop file opening is currently blocked.
func (state *model) blocksFileDrop() bool {
	if state.byteRangeOpen {
		return true
	}
	for i := range modalRegistry {
		if modalRegistry[i].blocksFileDrop && modalRegistry[i].active(state) {
			return true
		}
	}
	return false
}

// blocksShortcuts reports whether global editor shortcuts are blocked by an active modal.
func (state *model) blocksShortcuts() bool {
	for i := range modalRegistry {
		if modalRegistry[i].blocksShortcuts && modalRegistry[i].active(state) {
			return true
		}
	}
	return false
}

// blocksCloseRequest reports whether a window close request is currently blocked
// by an active modal or close-in-progress workflow.
func (state *model) blocksCloseRequest() bool {
	if state.allowClose != nil || state.batchActive {
		return true
	}
	for i := range modalRegistry {
		if modalRegistry[i].blocksClose && modalRegistry[i].active(state) {
			return true
		}
	}
	return false
}

func (state *model) handleModalCloseRequest() bool {
	// Highest-priority system/overlay modals (e.g. large-overlay, hex, palette,
	// npp-import, batch-convert, m5, shortcut-mapper) handle close before allowClose.
	for i := range modalRegistry {
		desc := &modalRegistry[i]
		if desc.priority > modalPriorityOverlay || !desc.blocksClose || !desc.active(state) {
			continue
		}
		state.applyModalClose(desc)
		return true
	}
	if state.allowClose != nil {
		return true
	}
	if state.batchActive {
		state.notice = state.tr("Finish or cancel the batch close before exiting", "请先完成或取消批量关闭后再退出")
		state.invalidator.Invalidate()
		return true
	}
	for i := range modalRegistry {
		desc := &modalRegistry[i]
		if desc.priority <= modalPriorityOverlay || !desc.blocksClose || !desc.active(state) {
			continue
		}
		state.applyModalClose(desc)
		return true
	}
	return false
}

func (state *model) applyModalClose(desc *modalDescriptor) {
	if desc.closeAction != nil {
		desc.closeAction(state)
		return
	}
	if desc.closeNotice != nil {
		state.notice = desc.closeNotice(state)
	}
	state.invalidator.Invalidate()
}

func isFilesDialogTarget(target gfx.ID) bool {
	switch target {
	case filesSheetID, filesHeaderCloseID, queryID, replacementID, filesRootID, filesPatternID, filesExcludeID,
		filesBrowseID, filesUnicodeID, filesGB18030ID, filesWindowsID, filesRecursiveID, filesGitignoreID,
		matchCaseID, wholeWordID, regexID, preserveCaseID, searchEngineBadgeID, searchErrorHintID,
		replacePreviewID, filesSearchID, filesCancelID:
		return true
	}
	return false
}

func (state *model) dispatchModalShortcut(event gfx.KeyEvent, priority modalPriority) (gfx.EventResult, bool) {
	for i := range modalRegistry {
		desc := &modalRegistry[i]
		if desc.priority != priority || !desc.blocksShortcuts || !desc.active(state) {
			continue
		}
		if desc.shortcutHandler != nil {
			return desc.shortcutHandler(state, event), true
		}
		if desc.inputTarget != nil && desc.inputTarget(state, event.Target) {
			return gfx.EventResult{}, true
		}
		return gfx.EventResult{Handled: true}, true
	}
	if priority == modalPriorityDialog && state.filesDialogOpen {
		inputMethodToggle := event.Modifiers == gfx.ModifierControl &&
			(event.Key == gfx.KeySpace || event.Key == gfx.KeyUnknown && event.Text == " ")
		if isFilesDialogTarget(event.Target) {
			if state.filesDialogField(event.Target) {
				if res, ok := state.handleSearchFieldOptionChord(event); ok {
					return res, true
				}
				if binding, ok := eventShortcut(event); ok {
					cmd := findShortcut(state.shortcuts, binding)
					orig := findShortcut(defaultShortcuts, binding)
					if nativeEditShortcut(cmd) || nativeEditShortcut(orig) {
						return gfx.EventResult{}, true
					}
					switch cmd {
					case "Find...", "Replace...", "Find in Files...", "Replace in Files...", "Mark...", "Go to Line...":
						return gfx.EventResult{}, false
					}
				}
				plainText := event.Key == gfx.KeyUnknown && event.Text != "" && event.Modifiers&^gfx.ModifierShift == 0
				if plainText || inputMethodToggle {
					return gfx.EventResult{}, true
				}
			}
			return gfx.EventResult{Handled: true}, true
		}
		if inputMethodToggle {
			if binding, ok := eventShortcut(event); !ok || findShortcut(state.shortcuts, binding) == "" {
				return gfx.EventResult{Handled: true}, true
			}
		}
	}
	return gfx.EventResult{}, false
}

func (state *model) dispatchModalKey(event gfx.KeyEvent, priority modalPriority) (gfx.EventResult, bool) {
	for i := range modalRegistry {
		desc := &modalRegistry[i]
		if desc.priority != priority || !desc.active(state) {
			continue
		}
		if desc.keyHandler != nil {
			return desc.keyHandler(state, event)
		}
		return gfx.EventResult{Handled: true}, true
	}
	if priority == modalPriorityDialog && state.filesDialogOpen && state.menuOpen < 0 && !state.menuOverflowOpen && !state.winAppMenuOpen {
		if state.filesDialogField(event.Target) {
			if res, ok := state.handleSearchFieldOptionChord(event); ok {
				return res, true
			}
		}
		if event.Key != gfx.KeyEscape && state.wordCompletion == nil &&
			(event.Target == editorID || event.Target == rightEditorID || event.Target == resultsPaneID || event.Target.Scope() == resultScope) {
			state.filesDialogOpen = false
			res := state.handleEditorAndDialogBodyKey(event)
			if !state.markDialogOpen && !state.searchOpen && !state.goToOpen {
				state.filesDialogOpen = true
			}
			return res, true
		}
	}
	return gfx.EventResult{}, false
}
