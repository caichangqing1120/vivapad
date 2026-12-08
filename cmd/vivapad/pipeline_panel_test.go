package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

func TestPipelineLargeBufferSelectionBypasses8MiBLimit(t *testing.T) {
	state := newModel()
	doc := state.space.Current()

	head := "ERROR alpha\nINFO beta\nERROR gamma\n"
	tail := strings.Repeat("0123456789abcdef", (9<<20)/16)
	doc.Editor.Insert(head + tail)
	doc.Editor.ClearHistory()

	// Without selection, a >8 MiB normal buffer must still reject full-file pipeline execution.
	doc.Editor.MoveTo(0, false)
	if _, _, _, scope, ok := state.pipelineSource(doc); ok || scope != pipelineScopeNone {
		t.Fatalf("expected >8 MiB unselected doc to fail, got ok=%v scope=%v", ok, scope)
	}
	state.syncPipelinePreview(doc)
	if state.pipelineUI.errText == "" || state.pipelineUI.scope != pipelineScopeNone {
		t.Fatalf("expected size error without selection, got err=%q scope=%v", state.pipelineUI.errText, state.pipelineUI.scope)
	}

	// Selecting a small region inside a >8 MiB document must bypass the 8 MiB full-file guard.
	doc.Editor.SetSelection(text.Range{Start: 0, End: len(head)})
	src, selA, selB, scope, ok := state.pipelineSource(doc)
	if !ok || scope != pipelineScopeSelection || src != head || selA != 0 || selB != len(head) {
		t.Fatalf("pipelineSource(selected) = ok=%v scope=%v sel=(%d,%d) len=%d, want selection of head", ok, scope, selA, selB, len(src))
	}

	ui := state.ensurePipelineUI()
	ui.query = text.NewEditor("grep ERROR")
	state.syncPipelinePreview(doc)
	if ui.errText != "" {
		t.Fatalf("unexpected pipeline error on selection inside >8 MiB doc: %q", ui.errText)
	}
	if ui.scope != pipelineScopeSelection || ui.scopeLines != 3 {
		t.Fatalf("scope = (%v, %d), want (selection, 3)", ui.scope, ui.scopeLines)
	}
	if !slices.Equal(ui.lines, []string{"ERROR alpha", "ERROR gamma"}) {
		t.Fatalf("pipeline output lines = %v, want [ERROR alpha ERROR gamma]", ui.lines)
	}

	state.chineseUI = false
	if got := state.pipelineScopeBadgeText(); got != "Scope: Selection (3 lines)" {
		t.Fatalf("EN badge = %q, want Scope: Selection (3 lines)", got)
	}
	state.chineseUI = true
	if got := state.pipelineScopeBadgeText(); got != "范围：选区（3 行）" {
		t.Fatalf("ZH badge = %q, want 范围：选区（3 行）", got)
	}

	// Applying the pipeline writes back only the selected range and preserves the >8 MiB tail.
	state.applyPipelineToDocument()
	after := doc.Editor.String()
	wantPrefix := "ERROR alpha\nERROR gamma\n"
	if !strings.HasPrefix(after, wantPrefix) || len(after) != len(wantPrefix)+len(tail) {
		t.Fatalf("applyPipelineToDocument corrupted >8 MiB document: prefixOK=%v gotLen=%d wantLen=%d",
			strings.HasPrefix(after, wantPrefix), len(after), len(wantPrefix)+len(tail))
	}
}

func TestPipelineScopeBadgesHeadlessRenderAndLayout(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("ERROR one\nINFO two\nERROR three\n")
	doc.Editor.ClearHistory()

	state.toggleTextPipeline()
	state.ensurePipelineUI().query = text.NewEditor("grep ERROR")

	hasText := func(substr string) bool {
		for _, item := range driver.Snapshot().Texts {
			if strings.Contains(item.Value, substr) {
				return true
			}
		}
		return false
	}

	// 1. Full file scope (EN & ZH)
	state.chineseUI = false
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText("Scope: Full file") {
		t.Fatalf("expected EN full-file scope badge in snapshot, badge=%q", state.pipelineScopeBadgeText())
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("full-file pipeline layout problems: %+v", problems)
	}

	state.chineseUI = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText("范围：全文") {
		t.Fatalf("expected ZH full-file scope badge in snapshot, badge=%q", state.pipelineScopeBadgeText())
	}

	// 2. Selection scope (EN & ZH)
	doc.Editor.SetSelection(text.Range{Start: 0, End: len("ERROR one\nINFO two\n")})
	state.chineseUI = false
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText("Scope: Selection (2 lines)") {
		t.Fatalf("expected EN selection scope badge, badge=%q", state.pipelineScopeBadgeText())
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("selection pipeline layout problems: %+v", problems)
	}

	state.chineseUI = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText("范围：选区（2 行）") {
		t.Fatalf("expected ZH selection scope badge, badge=%q", state.pipelineScopeBadgeText())
	}

	// 3. Large-file viewport-only scope (EN & ZH)
	oldLight, oldLarge := document.LightweightThreshold, document.LargeFileThreshold
	document.LightweightThreshold, document.LargeFileThreshold = 64, 256
	t.Cleanup(func() {
		document.LightweightThreshold, document.LargeFileThreshold = oldLight, oldLarge
	})

	largePath := filepath.Join(t.TempDir(), "large.log")
	var sb strings.Builder
	for i := 0; i < 60; i++ {
		if i%2 == 0 {
			sb.WriteString("ERROR line in huge log file payload\n")
		} else {
			sb.WriteString("INFO line in huge log file payload\n")
		}
	}
	if err := os.WriteFile(largePath, []byte(sb.String()), 0600); err != nil {
		t.Fatal(err)
	}
	if err := state.space.Open(largePath); err != nil {
		t.Fatal(err)
	}
	largeDoc := state.space.Current()
	if largeDoc.LargeFile() == nil {
		t.Fatal("expected largePath to open in LargeFile mode")
	}
	t.Cleanup(func() { _ = largeDoc.Close() })
	state.showInActivePane(largeDoc)

	state.chineseUI = false
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.pipelineUI.scope != pipelineScopeViewport {
		t.Fatalf("expected pipelineScopeViewport for unselected large file, got %v", state.pipelineUI.scope)
	}
	if !hasText("Scope: Visible viewport only (") {
		t.Fatalf("expected EN large-file viewport badge, badge=%q", state.pipelineScopeBadgeText())
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("large-file viewport pipeline layout problems: %+v", problems)
	}

	state.chineseUI = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText("范围：仅当前可见视口（") {
		t.Fatalf("expected ZH large-file viewport badge, badge=%q", state.pipelineScopeBadgeText())
	}
	// Narrower width check to verify badge and recipe chips never overlap.
	if err := driver.Resize(800, 600); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("800x600 pipeline layout problems: %+v", problems)
	}
	_ = gfx.KeyEscape
}
