package workbench

import (
	"sync"
	"testing"
)

type fakeCtx struct {
	doc         DocumentState
	toasted     string
	noticed     string
	invalidated int
	executed    []string
}

func (f *fakeCtx) ActiveDocument() DocumentState {
	if !f.doc.HasDocument && f.doc.Name == "" && f.doc.Path == "" {
		return DocumentState{
			HasDocument: true,
			Name:        "a.go",
			Path:        "a.go",
			Language:    ".go",
		}
	}
	return f.doc
}
func (f *fakeCtx) ActiveText() string                    { return "hello" }
func (f *fakeCtx) ActiveSelection() string               { return "he" }
func (f *fakeCtx) ActiveLanguage() string                { return ".go" }
func (f *fakeCtx) ActiveFilePath() string                { return "a.go" }
func (f *fakeCtx) IsReadOnly() bool                      { return f.doc.ReadOnly }
func (f *fakeCtx) IsLargeFile() bool                     { return f.doc.LargeFile }
func (f *fakeCtx) ReplaceActiveText(string) error        { return nil }
func (f *fakeCtx) OpenScratchTab(string, string, string) {}
func (f *fakeCtx) ShowToast(m string)                    { f.toasted = m }
func (f *fakeCtx) ShowNotice(m string)                   { f.noticed = m }
func (f *fakeCtx) Invalidate()                           { f.invalidated++ }
func (f *fakeCtx) ExecuteCommand(id string) bool {
	f.executed = append(f.executed, id)
	return true
}

func TestRegistryLifecycleAndSourceRemoval(t *testing.T) {
	reg := NewRegistry()
	if err := reg.RegisterCommand(Command{
		ID:       "ext.demo.hello",
		Label:    "Demo: Say Hello",
		Aliases:  []string{"Say Hello Legacy"},
		TitleEN:  "Say Hello",
		TitleZH:  "打招呼",
		Category: "Tools",
		Source:   "ext:demo",
		Flags:    CancelsIME | SupportsLargeFile,
		Run:      func(ctx CommandContext) { ctx.ShowToast("hi"); ctx.Invalidate() },
	}); err != nil {
		t.Fatal(err)
	}
	reg.SetDecorations("a.go", "ext:demo", []LineDecoration{{Line: 3, Badge: "ERR", Color: "#ef4444"}})

	ctx := &fakeCtx{}
	if !reg.Execute("ext.demo.hello", ctx) || ctx.toasted != "hi" || ctx.invalidated != 1 {
		t.Fatalf("execute by ID failed: toasted=%q invalidated=%d", ctx.toasted, ctx.invalidated)
	}
	ctx.toasted = ""
	if !reg.Execute("Demo: Say Hello", ctx) || ctx.toasted != "hi" {
		t.Fatalf("execute by legacy label failed: toasted=%q", ctx.toasted)
	}
	ctx.toasted = ""
	if !reg.Execute("Say Hello Legacy", ctx) || ctx.toasted != "hi" {
		t.Fatalf("execute by alias failed: toasted=%q", ctx.toasted)
	}
	if len(reg.Decorations("a.go")) != 1 {
		t.Fatal("expected decorations present")
	}

	reg.RemoveSource("ext:demo")
	if _, ok := reg.Command("ext.demo.hello"); ok {
		t.Fatal("command not removed with source")
	}
	if _, ok := reg.Spec("Demo: Say Hello"); ok {
		t.Fatal("label mapping not removed with source")
	}
	if _, ok := reg.Spec("Say Hello Legacy"); ok {
		t.Fatal("alias mapping not removed with source")
	}
	if len(reg.Decorations("a.go")) != 0 {
		t.Fatal("expected all source contributions removed")
	}
	reg.SetDecorations("scratch", "ext:other", []LineDecoration{{Line: 1, Color: "#22c55e"}})
	reg.ClearDocumentDecorations("scratch")
	if len(reg.Decorations("scratch")) != 0 {
		t.Fatal("expected ClearDocumentDecorations to drop document decorations")
	}
}

func TestRegistryRegistrationLookupDeduplicationAndConflicts(t *testing.T) {
	reg := NewRegistry()
	if err := reg.RegisterSpec(CommandSpec{ID: "   "}); err == nil {
		t.Fatal("expected error for blank command ID")
	}

	if err := reg.RegisterSpec(CommandSpec{
		ID:       "log.merge",
		Label:    "Merge Logs by Time...",
		Aliases:  []string{"Merge Logs", "Merge Logs", "log.merge", "  "},
		TitleEN:  "Merge Logs by Time...",
		TitleZH:  "按时间戳合并多份日志…",
		Category: "Log Workbench",
		Source:   "feature:logmerge",
		Flags:    CancelsIME | SupportsLargeFile,
	}); err != nil {
		t.Fatalf("RegisterSpec failed: %v", err)
	}

	// Verify O(1) lookup by ID, Label, and deduplicated Alias.
	for _, key := range []string{"log.merge", "Merge Logs by Time...", "Merge Logs"} {
		spec, ok := reg.Spec(key)
		if !ok || spec.ID != "log.merge" {
			t.Fatalf("Spec(%q) = (%+v, %v), want log.merge", key, spec, ok)
		}
		flags, ok := reg.Flags(key)
		if !ok || !flags.HasAll(CancelsIME|SupportsLargeFile) {
			t.Fatalf("Flags(%q) = (%v, %v), want CancelsIME|SupportsLargeFile", key, flags, ok)
		}
		id, ok := reg.ResolveID(key)
		if !ok || id != "log.merge" {
			t.Fatalf("ResolveID(%q) = (%q, %v), want log.merge", key, id, ok)
		}
	}
	spec, _ := reg.Spec("log.merge")
	if len(spec.Aliases) != 1 || spec.Aliases[0] != "Merge Logs" {
		t.Fatalf("expected deduplicated aliases [Merge Logs], got %v", spec.Aliases)
	}

	// Re-registering same ID upgrades in-place without duplicating order and cleans stale labels.
	ran := false
	if err := reg.RegisterCommand(Command{
		ID:       "log.merge",
		Label:    "Merge Logs by Time...",
		Aliases:  []string{"Merge Logs v2"},
		TitleEN:  "Merge Logs by Time...",
		TitleZH:  "按时间戳合并多份日志…",
		Category: "Log Workbench",
		Source:   "feature:logmerge",
		Flags:    CancelsIME | SupportsLargeFile | RestoresFocus,
		Run:      func(ctx CommandContext) { ran = true },
	}); err != nil {
		t.Fatalf("re-register command failed: %v", err)
	}
	if len(reg.Commands()) != 1 || len(reg.Specs()) != 1 {
		t.Fatalf("expected deduplicated registry length 1, got commands=%d specs=%d", len(reg.Commands()), len(reg.Specs()))
	}
	if _, ok := reg.Spec("Merge Logs"); ok {
		t.Fatal("stale alias should have been evicted on re-registration")
	}
	if _, ok := reg.Spec("Merge Logs v2"); !ok {
		t.Fatal("new alias should resolve after re-registration")
	}

	// RegisterSpec on existing ID preserves Run callback.
	if err := reg.RegisterSpec(CommandSpec{
		ID:       "log.merge",
		Label:    "Merge Logs by Time...",
		TitleEN:  "Merge Logs Updated",
		Category: "Log Workbench",
		Source:   "feature:logmerge",
		Flags:    CancelsIME | SupportsLargeFile,
	}); err != nil {
		t.Fatalf("RegisterSpec update failed: %v", err)
	}
	if !reg.Execute("log.merge", &fakeCtx{}) || !ran {
		t.Fatal("expected RegisterSpec update to preserve Run callback")
	}

	// Conflicting label owned by another ID must be rejected atomically.
	if err := reg.RegisterCommand(Command{
		ID:    "log.merge.dup",
		Label: "Merge Logs by Time...",
	}); err == nil {
		t.Fatal("expected duplicate label across different IDs to fail")
	}
	if _, ok := reg.Command("log.merge.dup"); ok {
		t.Fatal("failed registration must not partially insert command")
	}

	// Conflicting ID matching another command's label must fail.
	if err := reg.RegisterSpec(CommandSpec{ID: "Merge Logs by Time..."}); err == nil {
		t.Fatal("expected ID colliding with existing label to fail")
	}

	// Conflicting alias matching another command's ID must fail.
	if err := reg.RegisterSpec(CommandSpec{ID: "csv.stats", Aliases: []string{"log.merge"}}); err == nil {
		t.Fatal("expected alias colliding with existing command ID to fail")
	}
}

func TestRegistryLargeFileAndReadOnlyGates(t *testing.T) {
	reg := NewRegistry()

	var executed []string
	mustReg := func(cmd Command) {
		t.Helper()
		if err := reg.RegisterCommand(cmd); err != nil {
			t.Fatal(err)
		}
	}

	mustReg(Command{
		ID:    "edit.format",
		Label: "Format Document",
		Flags: MutatesText | CancelsIME | RestoresFocus,
		Run:   func(ctx CommandContext) { executed = append(executed, "edit.format") },
	})
	mustReg(Command{
		ID:    "doc.rename",
		Label: "Rename...",
		Flags: CancelsIME, // Neither SupportsLargeFile nor RequiresWritable
		Run:   func(ctx CommandContext) { executed = append(executed, "doc.rename") },
	})
	mustReg(Command{
		ID:    "csv.stats",
		Label: "CSV Column Stats (Streaming HLL)",
		Flags: CancelsIME | SupportsLargeFile,
		Run:   func(ctx CommandContext) { executed = append(executed, "csv.stats") },
	})
	mustReg(Command{
		ID:    "large.overlay_paste",
		Label: "Overlay Paste",
		Flags: MutatesText | RequiresWritable | SupportsLargeFile | CancelsIME,
		Run:   func(ctx CommandContext) { executed = append(executed, "large.overlay_paste") },
	})
	mustReg(Command{
		ID:      "gated.disabled",
		Flags:   SupportsLargeFile,
		Enabled: func(ctx CommandContext) bool { return false },
		Run:     func(ctx CommandContext) { executed = append(executed, "gated.disabled") },
	})
	if err := reg.RegisterSpec(CommandSpec{
		ID:    "spec.only",
		Flags: SupportsLargeFile,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Normal writable document: all enabled handlers run.
	normalCtx := &fakeCtx{doc: DocumentState{HasDocument: true, Name: "a.csv"}}
	if st := reg.ExecuteResult("Format Document", normalCtx); st != GateAllowed {
		t.Fatalf("normal Format Document status = %v, want allowed", st)
	}
	if st := reg.ExecuteResult("doc.rename", normalCtx); st != GateAllowed {
		t.Fatalf("normal doc.rename status = %v, want allowed", st)
	}
	if st := reg.ExecuteResult("csv.stats", normalCtx); st != GateAllowed {
		t.Fatalf("normal csv.stats status = %v, want allowed", st)
	}
	if st := reg.ExecuteResult("gated.disabled", normalCtx); st != GateDisabled {
		t.Fatalf("disabled command status = %v, want disabled", st)
	}
	if st := reg.ExecuteResult("spec.only", normalCtx); st != GateNoHandler {
		t.Fatalf("spec-only command status = %v, want no_handler", st)
	}
	if st := reg.ExecuteResult("does.not.exist", normalCtx); st != GateNotFound {
		t.Fatalf("missing command status = %v, want not_found", st)
	}

	// 2. Read-only regular document: MutatesText/RequiresWritable blocked; read-only safe commands allowed.
	roCtx := &fakeCtx{doc: DocumentState{HasDocument: true, Name: "a.csv", ReadOnly: true}}
	if _, st := reg.CheckGate("edit.format", roCtx); st != GateReadOnly {
		t.Fatalf("read-only edit.format gate = %v, want read_only", st)
	}
	if reg.Execute("edit.format", roCtx) {
		t.Fatal("expected read-only edit.format to be blocked")
	}
	if _, st := reg.CheckGate("csv.stats", roCtx); st != GateAllowed {
		t.Fatalf("read-only csv.stats gate = %v, want allowed", st)
	}
	if st := reg.ExecuteResult("csv.stats", roCtx); st != GateAllowed {
		t.Fatalf("read-only csv.stats execute = %v, want allowed", st)
	}

	// 3. Read-only LargeFile (overlay disabled):
	//    - non-SupportsLargeFile blocked with GateLargeFileUnsupported
	//    - SupportsLargeFile + RequiresWritable blocked with GateReadOnly
	//    - SupportsLargeFile without RequiresWritable allowed
	largeROCtx := &fakeCtx{doc: DocumentState{HasDocument: true, Name: "big.csv", LargeFile: true, ReadOnly: true}}
	if st := reg.ExecuteResult("doc.rename", largeROCtx); st != GateLargeFileUnsupported {
		t.Fatalf("large file doc.rename = %v, want large_file_unsupported", st)
	}
	if st := reg.ExecuteResult("edit.format", largeROCtx); st != GateLargeFileUnsupported {
		t.Fatalf("large file edit.format = %v, want large_file_unsupported", st)
	}
	if st := reg.ExecuteResult("large.overlay_paste", largeROCtx); st != GateReadOnly {
		t.Fatalf("large read-only overlay_paste = %v, want read_only", st)
	}
	if st := reg.ExecuteResult("csv.stats", largeROCtx); st != GateAllowed {
		t.Fatalf("large csv.stats = %v, want allowed", st)
	}

	// 4. Writable LargeFile (overlay enabled): SupportsLargeFile + RequiresWritable allowed.
	largeWritableCtx := &fakeCtx{doc: DocumentState{HasDocument: true, Name: "big.csv", LargeFile: true, OverlayEditing: true, ReadOnly: false}}
	if !largeWritableCtx.ActiveDocument().IsWritable() {
		t.Fatal("expected overlay-editable LargeFile to report IsWritable=true")
	}
	if st := reg.ExecuteResult("large.overlay_paste", largeWritableCtx); st != GateAllowed {
		t.Fatalf("large writable overlay_paste = %v, want allowed", st)
	}

	if len(executed) != 6 {
		t.Fatalf("unexpected executed trace (%d): %v", len(executed), executed)
	}
}

func TestRegistryConcurrentAccess(t *testing.T) {
	reg := NewRegistry()
	_ = reg.RegisterCommand(Command{
		ID:    "csv.stats",
		Label: "CSV Stats",
		Flags: SupportsLargeFile | CancelsIME,
		Run:   func(ctx CommandContext) { ctx.Invalidate() },
	})

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := &fakeCtx{}
			for j := 0; j < 100; j++ {
				_, _ = reg.Spec("CSV Stats")
				_, _ = reg.Flags("csv.stats")
				_ = reg.Execute("CSV Stats", ctx)
			}
		}()
	}
	wg.Wait()
}
