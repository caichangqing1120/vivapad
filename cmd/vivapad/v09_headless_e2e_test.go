package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/preferences"
)

func TestV09EndToEndHeadlessVerification(t *testing.T) {
	outDir := os.Getenv("VIVAPAD_V09_VERIFY")
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0755); err != nil {
			t.Fatal(err)
		}
	}

	saveShot := func(t *testing.T, session *headless.Session, name string) {
		t.Helper()
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s CheckLayout failed: %+v", name, problems)
		}
		if outDir != "" {
			if err := session.Screenshot(filepath.Join(outDir, name+".png")); err != nil {
				t.Fatalf("screenshot %s: %v", name, err)
			}
		}
	}

	assertCompactLayout := func(t *testing.T, state *model, session *headless.Session, label string) {
		t.Helper()
		if err := session.Resize(640, 400); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s compact 640x400 CheckLayout failed: %+v", label, problems)
		}
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
	}

	openSession := func(t *testing.T, theme preferences.Theme, zh bool) (*model, *headless.Session, string) {
		t.Helper()
		dir := t.TempDir()
		state := newStartupModel(nil, filepath.Join(dir, "session.json"))
		state.chineseUI = zh
		if zh {
			state.language = "zh-CN"
		} else {
			state.language = "en"
		}
		state.themeChoice = theme
		scale := 1.0
		if outDir != "" {
			scale = 2.0
		}
		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: scale})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { session.Close() })
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		return state, session, dir
	}

	// 1. Smart Scratchpad Tab Titles, Quick Switcher Content Search & Closed Drafts Trash
	t.Run("SmartScratchpadAndClosedDraftTrash", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ClassicLight, true)
		drv := session.Driver()

		clickID(t, drv, editorID)
		sqlSnippet := "SELECT id, amount FROM pay_order WHERE status = 'PENDING';\n"
		if err := drv.Type(sqlSnippet); err != nil {
			t.Fatal(err)
		}
		sqlDoc := state.space.Current()
		if sqlDoc.Name != "new 1" {
			t.Fatalf("canonical doc.Name mutated: %q", sqlDoc.Name)
		}
		foundDerivedSQL := false
		for _, h := range session.Snapshot().Hits {
			if h.ID == tabScope.At(state.tabHitIndex(sqlDoc)) && strings.HasPrefix(h.Label, "#1 · SELECT id, amount") {
				foundDerivedSQL = true
			}
		}
		if !foundDerivedSQL {
			t.Fatalf("tab label did not display derived SQL title; got %q", state.tabDisplayName(sqlDoc, 0))
		}

		// Second scratch tab with JSON (braces skipped cleanly to first meaningful key)
		if _, err := drv.ShortcutChord(primary(), 'n'); err != nil {
			t.Fatal(err)
		}
		jsonSnippet := "{\n  \"orderNo\": \"ORD-20261205-99\",\n  \"amount\": 12800\n}"
		jsonDoc := state.space.Current()
		jsonDoc.Editor.Insert(jsonSnippet)
		state.invalidator.Invalidate()
		_ = drv.Pump()
		saveShot(t, session, "01-smart-scratch-tabs-light")

		// Quick Switcher (Primary+P) finds untitled scratch tab by its derived content!
		if _, err := drv.ShortcutChord(primary(), 'p'); err != nil {
			t.Fatal(err)
		}
		if err := drv.Type("pay_order"); err != nil {
			t.Fatal(err)
		}
		if err := drv.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if state.space.Current() != sqlDoc {
			t.Fatalf("Quick Switcher did not jump to SQL scratch tab; active=%q", state.space.Current().Name)
		}

		// Close both scratch tabs via Discard -> archived in draft_trash.json
		clickID(t, drv, tabCloseScope.At(state.tabHitIndex(sqlDoc)))
		clickID(t, drv, discardID)
		if state.draftTrashCount() != 1 {
			t.Fatalf("expected 1 archived draft, got %d", state.draftTrashCount())
		}
		clickID(t, drv, tabCloseScope.At(state.tabHitIndex(jsonDoc)))
		clickID(t, drv, discardID)
		if state.draftTrashCount() != 2 {
			t.Fatalf("expected 2 archived drafts, got %d", state.draftTrashCount())
		}

		// Empty Launchpad shows "草稿箱 (2)" badge and passes layout at 1280x800 & 640x400
		if !snapshotHasHit(session.Snapshot(), emptyLaunchDraftTrashID) {
			t.Fatal("Empty Launchpad missing Closed Drafts pill")
		}
		saveShot(t, session, "02-launchpad-drafts-badge")
		assertCompactLayout(t, state, session, "LaunchpadWithDraftBadge")

		// Click Launchpad Drafts pill -> opens Gen-3 Closed Drafts modal
		clickID(t, drv, emptyLaunchDraftTrashID)
		if state.draftTrashUI == nil || !state.draftTrashUI.open || len(state.draftTrashUI.entries) != 2 {
			t.Fatalf("Closed Drafts modal did not open: %+v", state.draftTrashUI)
		}
		saveShot(t, session, "03-draft-trash-modal-light")
		assertCompactLayout(t, state, session, "DraftTrashModalLight")

		// Switch theme to Modern Dark and verify visual contrast + header X close safety
		state.command("Theme: Modern Dark")
		_ = drv.Pump()
		saveShot(t, session, "04-draft-trash-modal-dark")
		clickID(t, drv, draftTrashHeaderCloseID)
		if state.draftTrashUI.open {
			t.Fatal("header close button did not close Draft Trash modal")
		}

		// Reopen via File > Recent Files submenu and restore second row (SQL draft)
		clickID(t, drv, menuScope.At(0))
		clickID(t, drv, menuItemScope.At(10))
		clickID(t, drv, recentDraftTrashID)
		clickID(t, drv, draftTrashRowScope.At(1))
		clickID(t, drv, draftTrashRestoreID)
		if !strings.Contains(state.space.Current().Editor.String(), "SELECT id, amount FROM pay_order") || state.draftTrashCount() != 1 {
			t.Fatalf("Restore Draft failed: content=%q remaining=%d", state.space.Current().Editor.String(), state.draftTrashCount())
		}

		// Primary+Shift+T fallback restores the remaining JSON scratch draft when closedHistory is empty!
		if _, err := drv.ShortcutChord(primary()|gfx.ModifierShift, 't'); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(state.space.Current().Editor.String(), `"orderNo": "ORD-20261205-99"`) || state.draftTrashCount() != 0 {
			t.Fatalf("Primary+Shift+T fallback restore failed: content=%q remaining=%d", state.space.Current().Editor.String(), state.draftTrashCount())
		}
	})

	// 2. 1-Step Compare with Clipboard & JSON/XML Semantic Key-Sorted Diff
	t.Run("CompareWithClipboardAndSemanticJSONDiff", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ModernDark, true)
		drv := session.Driver()

		doc := state.space.Current()
		doc.Name = "payload.json"
		doc.Editor.Insert(`{"tenant":"zhongchang","amount":1990,"items":["charge","park"],"version":2}`)
		drv.SetClipboard(`{"version":2,"items":["charge","park"],"amount":2580,"tenant":"zhongchang"}`)
		state.configureCode(doc)
		state.invalidator.Invalidate()
		_ = drv.Pump()

		// Right-click editor -> verify context menu layout & click "与剪贴板对比"
		var edBounds gfx.Rect
		for _, h := range session.Snapshot().Hits {
			if h.ID == editorID {
				edBounds = h.Bounds
				break
			}
		}
		if err := drv.ClickButton(edBounds.X+80, edBounds.Y+80, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		saveShot(t, session, "05-editor-context-menu-v09")
		assertCompactLayout(t, state, session, "EditorContextMenuCompact")
		if err := drv.ClickButton(edBounds.X+80, edBounds.Y+80, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		clickContextMenu(t, drv, "与剪贴板对比")
		if state.comparison == nil || !state.comparison.clipboard {
			t.Fatalf("Compare with Clipboard did not activate: %+v", state.comparison)
		}

		// Click "语义归一" (compareSemanticID) -> sorts keys & pretty-prints both sides so only amount differs!
		clickID(t, drv, compareOptionsID)
		clickID(t, drv, compareSemanticID)
		if !state.comparison.semanticNormalized || len(state.comparison.result.Hunks) != 1 {
			t.Fatalf("expected 1 semantic diff hunk on amount, got normalized=%v hunks=%+v", state.comparison.semanticNormalized, state.comparison.result.Hunks)
		}
		saveShot(t, session, "06-semantic-json-diff-dark")
	})

	// 3. Live Regex Replacement Preview & Search Keyboard Muscle Memory (Shift+Enter, Alt+C/W/R)
	t.Run("LiveRegexPreviewAndSearchShortcuts", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ClassicLight, true)
		drv := session.Driver()

		doc := state.space.Current()
		doc.Editor.Insert("order_1001 paid\norder_1002 refunded\norder_1003 pending\n")
		doc.Editor.MoveTo(0, false)
		if _, err := drv.ShortcutChord(primary(), 'h'); err != nil {
			t.Fatal(err)
		}
		clickID(t, drv, queryID)

		// Toggle Regex (Alt+R) and MatchCase (Alt+C) via keyboard in queryID
		if _, err := drv.ShortcutChord(gfx.ModifierAlt, 'r'); err != nil {
			t.Fatal(err)
		}
		if !state.searchOptions.Regex {
			t.Fatal("Alt+R did not toggle Regex option")
		}
		if _, err := drv.ShortcutChord(gfx.ModifierAlt, 'c'); err != nil {
			t.Fatal(err)
		}
		if !state.searchOptions.MatchCase {
			t.Fatal("Alt+C did not toggle MatchCase option")
		}

		if err := drv.Type(`order_(\d+)`); err != nil {
			t.Fatal(err)
		}
		clickID(t, drv, replacementID)
		if err := drv.Type(`ID=$1`); err != nil {
			t.Fatal(err)
		}
		_ = drv.Pump()

		// Verify live replacement preview readout
		foundPreview := false
		for _, h := range session.Snapshot().Hits {
			if h.ID == replaceLivePreviewID && strings.Contains(h.Label, `"order_1001" → "ID=1001"`) {
				foundPreview = true
			}
		}
		if !foundPreview {
			t.Fatalf("missing live regex replacement preview; hits=%+v", session.Snapshot().Hits)
		}
		saveShot(t, session, "07-regex-replace-live-preview")
		assertCompactLayout(t, state, session, "RegexReplaceLivePreview")

		// Verify Enter (Next) and Shift+Enter (Previous) in queryID
		clickID(t, drv, queryID)
		if err := drv.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if err := drv.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		sel2 := doc.Editor.Selection()
		if doc.Editor.String()[doc.Editor.ByteOffset(sel2.Start):doc.Editor.ByteOffset(sel2.End)] != "order_1002" {
			t.Fatalf("expected second Enter to match order_1002, got sel=%v", sel2)
		}
		if err := drv.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
		sel1 := doc.Editor.Selection()
		if doc.Editor.String()[doc.Editor.ByteOffset(sel1.Start):doc.Editor.ByteOffset(sel1.End)] != "order_1001" {
			t.Fatalf("expected Shift+Enter to jump back to order_1001, got sel=%v", sel1)
		}
	})

	// 4. Visual Multi-Color Token Marker Bar & 1-Click Extract Highlighted Lines
	t.Run("MultiColorTokenMarkerBarAndExtract", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ModernDark, true)
		drv := session.Driver()

		doc := state.space.Current()
		doc.Name = "gateway.log"
		logBody := strings.Join([]string{
			"2026-12-05 19:00:01 INFO  boot complete",
			"2026-12-05 19:00:02 WARN  trace_89a1 upstream retry=1",
			"2026-12-05 19:00:03 INFO  healthcheck ok",
			"2026-12-05 19:00:04 ERROR trace_89a1 ERR_TIMEOUT gateway 504",
			"2026-12-05 19:00:05 ERROR trace_77b2 ERR_TIMEOUT db pool",
			"2026-12-05 19:00:06 INFO  trace_89a1 fallback succeeded",
		}, "\n")
		doc.Editor.Insert(logBody)
		state.configureCode(doc)
		state.invalidator.Invalidate()
		_ = drv.Pump()

		// Highlight "trace_89a1" via Right-Click -> 多色标记选中词
		idx1 := strings.Index(logBody, "trace_89a1")
		doc.Editor.SetSelection(text.Range{Start: idx1, End: idx1 + len("trace_89a1")})
		_ = drv.Pump()
		rightClickEditor(t, drv, editorID)
		clickContextMenu(t, drv, "多色标记选中词")

		// Highlight "ERR_TIMEOUT" in second auto-assigned color
		idx2 := strings.Index(logBody, "ERR_TIMEOUT")
		doc.Editor.SetSelection(text.Range{Start: idx2, End: idx2 + len("ERR_TIMEOUT")})
		_ = drv.Pump()
		rightClickEditor(t, drv, editorID)
		clickContextMenu(t, drv, "多色标记选中词")

		if !snapshotHasHit(session.Snapshot(), tokenMarkerPillScope.At(0)) || !snapshotHasHit(session.Snapshot(), tokenMarkerPillScope.At(1)) {
			t.Fatal("expected two colored token marker pills in marker bar")
		}
		saveShot(t, session, "08-multicolor-token-marker-bar")
		assertCompactLayout(t, state, session, "MultiColorTokenMarkerBar")

		// Click pill 0 -> jumps to next occurrence of trace_89a1
		doc.Editor.MoveTo(0, false)
		_ = drv.Pump()
		clickID(t, drv, tokenMarkerPillScope.At(0))
		sel := doc.Editor.Selection()
		if doc.Editor.String()[doc.Editor.ByteOffset(sel.Start):doc.Editor.ByteOffset(sel.End)] != "trace_89a1" {
			t.Fatalf("clicking marker pill did not navigate to trace_89a1: sel=%v", sel)
		}

		// Click individual clear X on style 0, then re-highlight and Extract Lines!
		clickID(t, drv, tokenMarkerClearScope.At(0))
		if len(state.styleSpans(doc, 0)) != 0 || len(state.styleSpans(doc, 1)) != 2 {
			t.Fatal("individual pill clear button did not clear only style 0")
		}
		doc.Editor.SetSelection(text.Range{Start: idx1, End: idx1 + len("trace_89a1")})
		state.command(highlightTokenAutoCommand)
		_ = drv.Pump()

		clickID(t, drv, tokenMarkerExtractScope.At(0))
		extracted := state.space.Current().Editor.String()
		extractedLines := strings.Split(strings.TrimSpace(extracted), "\n")
		if len(extractedLines) != 4 || strings.Contains(extracted, "healthcheck ok") {
			t.Fatalf("extracted lines = %d, content=%q", len(extractedLines), extracted)
		}
	})

	// 5. M14 Step ②b: Large-File Viewport Direct Input & Multi-Clause CJK IME Candidate Calibration
	t.Run("LargeFileViewportInputAndCJKIMECalibration", func(t *testing.T) {
		oldThreshold := document.LargeFileThreshold
		document.LargeFileThreshold = 1
		t.Cleanup(func() { document.LargeFileThreshold = oldThreshold })

		state, session, dir := openSession(t, preferences.ModernDark, true)
		drv := session.Driver()

		largePath := filepath.Join(dir, "gateway-large.log")
		initial := "2026-12-05\t订单网关\tstatus=OK\n" + strings.Repeat("2026-12-05\t心跳正常\tcode=200\n", 40)
		if err := os.WriteFile(largePath, []byte(initial), 0600); err != nil {
			t.Fatal(err)
		}
		if !state.openDocumentPaths([]string{largePath}) {
			t.Fatal(state.notice)
		}
		doc := state.space.Current()
		t.Cleanup(func() { _ = doc.Close() })
		if err := doc.LargeFile().WaitInitialIndex(context.Background()); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		_ = drv.Pump()

		// Open Gen-3 Enable Large File Editing dialog, check layout & header X close, then enable!
		state.command(enableLargeEditCommand)
		_ = drv.Pump()
		saveShot(t, session, "09-large-overlay-enable-dialog")
		assertCompactLayout(t, state, session, "LargeOverlayEnableDialog")
		clickID(t, drv, overlayHeaderCloseID)
		if doc.OverlayEditing() {
			t.Fatal("header X close enabled overlay editing")
		}
		state.command(enableLargeEditCommand)
		_ = drv.Pump()
		clickID(t, drv, overlayEnableID)
		if !doc.OverlayEditing() {
			t.Fatal("clicking Enable did not enable overlay editing")
		}

		// Direct viewport typing + Undo + Redo
		inputFocus(t, state, drv, doc, 0)
		if err := drv.Type("[LIVE] "); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(overlayBytes(t, doc)), "[LIVE] 2026-12-05") {
			t.Fatalf("direct viewport typing failed: %q", overlayBytes(t, doc)[:32])
		}
		state.command("Undo")
		_ = drv.Pump()
		if !strings.HasPrefix(string(overlayBytes(t, doc)), "2026-12-05") {
			t.Fatal("Undo in large-file viewport failed")
		}
		state.command("Redo")
		_ = drv.Pump()

		// Position caret after "[LIVE] 2026-12-05\t订单网关\t" and verify CJK + Tab + MarkedSelection candidate X!
		prefixStr := "[LIVE] 2026-12-05\t订单网关\t"
		inputFocus(t, state, drv, doc, int64(len(prefixStr)))
		view := state.largeView(doc, 0)
		baseInput := newConfig(state).TextInput(app.TextInputContext{ID: editorID})
		baseCols := largeDisplayColumns(prefixStr, view.tabWidth)
		wantBaseX := view.textArea.X + float32(baseCols)*view.cellWidth - view.scrollX
		if math.Abs(float64(baseInput.Bounds.X-wantBaseX)) > 1.5 {
			t.Fatalf("base IME X = %v, want %v (cols=%d)", baseInput.Bounds.X, wantBaseX, baseCols)
		}

		// Simulate multi-clause Chinese Pinyin preedit: "你好shijie" with active clause MarkedSelection {2, 8}
		largeIMEEvent(t, state, drv, app.TextEvent{
			Kind:             app.TextSetMarked,
			CompositionPhase: text.CompositionUpdate,
			Text:             "你好shijie",
			MarkedSelection:  app.TextRange{Start: 2, End: 8},
		})
		clauseInput := newConfig(state).TextInput(app.TextInputContext{ID: editorID})
		// "你好" = 2 wide CJK runes = +4 display cells!
		wantClauseX := wantBaseX + 4*view.cellWidth
		if math.Abs(float64(clauseInput.Bounds.X-wantClauseX)) > 1.5 {
			t.Fatalf("clause IME candidate X = %v, want %v (+4 cells past 你好)", clauseInput.Bounds.X, wantClauseX)
		}
		saveShot(t, session, "10-large-file-cjk-ime-preedit")

		// Commit "你好世界 " and stream-save via Primary+S
		largeIMEPhase(t, state, drv, text.CompositionResult, "你好世界 ")
		if !strings.HasPrefix(string(overlayBytes(t, doc)), prefixStr+"你好世界 status=OK\n") {
			t.Fatalf("committed CJK IME overlay mismatch: %q", overlayBytes(t, doc)[:64])
		}
		if _, err := drv.ShortcutChord(primary(), 's'); err != nil {
			t.Fatal(err)
		}
		awaitOverlaySave(t, state, drv)
		savedDisk, err := os.ReadFile(largePath)
		if err != nil || !strings.HasPrefix(string(savedDisk), prefixStr+"你好世界 status=OK\n") {
			t.Fatalf("saved large file mismatch: err=%v head=%q", err, savedDisk[:min(64, len(savedDisk))])
		}
	})

	// 6. Secondary Gen-3 Dialogs Header X Close & Tools Menu Clean Arrows
	t.Run("SecondaryDialogsHeaderCloseAndToolsMenu", func(t *testing.T) {
		state, session, _ := openSession(t, preferences.ClassicLight, true)
		drv := session.Driver()

		// Open Tools menu and verify clean layout
		clickID(t, drv, menuScope.At(7))
		saveShot(t, session, "11-tools-menu-clean-arrows")
		_ = drv.Key(gfx.KeyEscape, 0)

		// Batch Convert dialog + header X close
		state.command(batchConvertCommand)
		_ = drv.Pump()
		saveShot(t, session, "12-secondary-batch-convert")
		assertCompactLayout(t, state, session, "BatchConvertDialog")
		clickID(t, drv, batchHeaderCloseID)
		if state.batchConvert != nil {
			t.Fatal("batchHeaderCloseID did not close Batch Convert")
		}

		// Style Configurator + header X close
		state.command(styleConfiguratorCommand)
		_ = drv.Pump()
		saveShot(t, session, "13-secondary-style-configurator")
		assertCompactLayout(t, state, session, "StyleConfiguratorDialog")
		clickID(t, drv, m5HeaderCloseID)
		if state.m5 != nil {
			t.Fatal("m5HeaderCloseID did not close Style Configurator")
		}

		// UDL Manager + header X close
		state.command(udlManagerCommand)
		_ = drv.Pump()
		assertCompactLayout(t, state, session, "UDLManagerDialog")
		clickID(t, drv, m5HeaderCloseID)
		if state.m5 != nil {
			t.Fatal("m5HeaderCloseID did not close UDL Manager")
		}

		// External Extensions + header X close
		state.command(extensionsCommand)
		_ = drv.Pump()
		assertCompactLayout(t, state, session, "ExtensionsDialog")
		clickID(t, drv, extensionsHeaderCloseID)
		if state.extensions != nil && state.extensions.open {
			t.Fatal("extensionsHeaderCloseID did not close Extensions")
		}

		// Replace in Files + header X close
		state.command("Replace in Files...")
		_ = drv.Pump()
		saveShot(t, session, "14-secondary-replace-in-files")
		assertCompactLayout(t, state, session, "ReplaceInFilesDialog")
		clickID(t, drv, filesHeaderCloseID)
		if state.filesDialogOpen {
			t.Fatal("filesHeaderCloseID did not close Replace in Files")
		}
	})
}
