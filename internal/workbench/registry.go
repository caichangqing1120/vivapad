package workbench

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// CommandFlags declares behavioral contracts for a workbench command so the host
// dispatcher can enforce read-only, large-file, IME, focus, and macro gates
// declaratively instead of maintaining scattered string-matching tables.
type CommandFlags uint32

const (
	// MutatesText marks commands that modify document text or document-level
	// encoding/EOL metadata. Implies RequiresWritable during gate checks.
	MutatesText CommandFlags = 1 << iota
	// CancelsIME marks commands that cancel any active IME composition before running.
	CancelsIME
	// RestoresFocus marks commands that should return keyboard focus to the active
	// editor after execution when no modal dialog or menu blocks focus.
	RestoresFocus
	// SupportsLargeFile marks commands that are safe to invoke while the active
	// document is backed by a paged LargeFile.
	SupportsLargeFile
	// MacroSafe marks commands that can execute during macro recording without
	// canceling the active recording.
	MacroSafe
	// RequiresWritable marks commands that cannot execute on a read-only document
	// (or a LargeFile without active writable overlay editing).
	RequiresWritable
)

// Has reports whether flag is present in f.
func (f CommandFlags) Has(flag CommandFlags) bool {
	return f&flag != 0
}

// HasAll reports whether every bit in flags is set in f.
func (f CommandFlags) HasAll(flags CommandFlags) bool {
	return f&flags == flags
}

// EffectiveRequiresWritable reports whether f requires a writable active document.
func (f CommandFlags) EffectiveRequiresWritable() bool {
	return f.Has(RequiresWritable) || f.Has(MutatesText)
}

// String formats set flags in deterministic order for diagnostics and tests.
func (f CommandFlags) String() string {
	if f == 0 {
		return "None"
	}
	var parts []string
	if f.Has(MutatesText) {
		parts = append(parts, "MutatesText")
	}
	if f.Has(CancelsIME) {
		parts = append(parts, "CancelsIME")
	}
	if f.Has(RestoresFocus) {
		parts = append(parts, "RestoresFocus")
	}
	if f.Has(SupportsLargeFile) {
		parts = append(parts, "SupportsLargeFile")
	}
	if f.Has(MacroSafe) {
		parts = append(parts, "MacroSafe")
	}
	if f.Has(RequiresWritable) {
		parts = append(parts, "RequiresWritable")
	}
	return strings.Join(parts, "|")
}

// DocumentState snapshots the active document's host capabilities so commands
// and declarative gates do not depend on concrete editor internals.
type DocumentState struct {
	HasDocument    bool
	Name           string
	Path           string
	Language       string
	ReadOnly       bool
	LargeFile      bool
	OverlayEditing bool
	OverlaySaving  bool
	Lightweight    bool
	Dirty          bool
}

// IsWritable reports whether edits are permitted on the snapshotted document.
func (d DocumentState) IsWritable() bool {
	if !d.HasDocument || d.ReadOnly {
		return false
	}
	if d.LargeFile && (!d.OverlayEditing || d.OverlaySaving) {
		return false
	}
	return true
}

// GateStatus describes whether a command is allowed under the active context.
type GateStatus uint8

const (
	GateAllowed GateStatus = iota
	GateNotFound
	GateNoHandler
	GateDisabled
	GateLargeFileUnsupported
	GateReadOnly
)

// Allowed reports whether execution is permitted.
func (g GateStatus) Allowed() bool {
	return g == GateAllowed
}

// String returns a concise diagnostic name for GateStatus.
func (g GateStatus) String() string {
	switch g {
	case GateAllowed:
		return "allowed"
	case GateNotFound:
		return "not_found"
	case GateNoHandler:
		return "no_handler"
	case GateDisabled:
		return "disabled"
	case GateLargeFileUnsupported:
		return "large_file_unsupported"
	case GateReadOnly:
		return "read_only"
	default:
		return fmt.Sprintf("gate(%d)", g)
	}
}

// CommandContext exposes a narrow host contract to registered feature commands,
// doubling as the foundation for external process extensions.
type CommandContext interface {
	ActiveDocument() DocumentState
	ActiveText() string
	ActiveSelection() string
	ActiveLanguage() string
	ActiveFilePath() string
	IsReadOnly() bool
	IsLargeFile() bool
	ReplaceActiveText(next string) error
	OpenScratchTab(title, content, language string)
	ShowToast(message string)
	ShowNotice(message string)
	Invalidate()
	ExecuteCommand(id string) bool
}

// CommandSpec holds pure declarative command metadata decoupled from execution
// callbacks and localized menu display strings.
type CommandSpec struct {
	ID       string       // Stable canonical identifier (e.g. "log.merge", "csv.stats")
	Label    string       // Optional legacy/menu command label mapped to ID
	Aliases  []string     // Optional extra legacy labels/aliases mapped to ID
	TitleEN  string       // English display title
	TitleZH  string       // Simplified Chinese display title
	Category string       // Logical feature/controller group
	Source   string       // "core", "feature:<name>", or "ext:<id>"
	Flags    CommandFlags // Declarative behavioral attributes
}

// Title returns the localized display title for CommandSpec.
func (s CommandSpec) Title(chinese bool) string {
	if chinese && s.TitleZH != "" {
		return s.TitleZH
	}
	if s.TitleEN != "" {
		return s.TitleEN
	}
	if s.Label != "" {
		return s.Label
	}
	return s.ID
}

// Command describes one executable action registered in the workbench.
type Command struct {
	ID       string
	Label    string
	Aliases  []string
	TitleEN  string
	TitleZH  string
	Category string
	Source   string // "core", "feature:<name>", or "ext:<id>"
	Flags    CommandFlags
	Run      func(ctx CommandContext)
	Enabled  func(ctx CommandContext) bool
}

// Spec extracts the pure declarative CommandSpec from Command.
func (c Command) Spec() CommandSpec {
	var aliases []string
	if len(c.Aliases) > 0 {
		aliases = append([]string(nil), c.Aliases...)
	}
	return CommandSpec{
		ID:       c.ID,
		Label:    c.Label,
		Aliases:  aliases,
		TitleEN:  c.TitleEN,
		TitleZH:  c.TitleZH,
		Category: c.Category,
		Source:   c.Source,
		Flags:    c.Flags,
	}
}

// Title returns the localized display title for Command.
func (c Command) Title(chinese bool) string {
	return c.Spec().Title(chinese)
}

// CheckFlagsGate evaluates declarative large-file and read-only gates for flags
// against ctx without touching registry state.
func CheckFlagsGate(flags CommandFlags, ctx CommandContext) GateStatus {
	if ctx == nil {
		return GateAllowed
	}
	if ctx.IsLargeFile() && !flags.Has(SupportsLargeFile) {
		return GateLargeFileUnsupported
	}
	if flags.EffectiveRequiresWritable() && ctx.IsReadOnly() {
		return GateReadOnly
	}
	return GateAllowed
}

// LineDecoration describes a gutter marker or line badge contributed by extensions/features.
type LineDecoration struct {
	Line   int    `json:"line"`
	Badge  string `json:"badge,omitempty"`
	Color  string `json:"color,omitempty"`
	Hover  string `json:"hover,omitempty"`
	Source string `json:"source,omitempty"`
}

// Registry is a concurrency-safe registry for declarative command specs,
// executable feature commands, and line decorations shared between built-in
// features and out-of-process extensions.
type Registry struct {
	mu          sync.RWMutex
	commands    map[string]Command
	byLabel     map[string]string // legacy label or alias -> canonical command ID
	order       []string
	decorations map[string][]LineDecoration // keyed by doc path/key
}

// NewRegistry initializes an empty workbench Registry.
func NewRegistry() *Registry {
	return &Registry{
		commands:    make(map[string]Command, 64),
		byLabel:     make(map[string]string, 64),
		decorations: make(map[string][]LineDecoration),
	}
}

// RegisterSpec registers or updates declarative command metadata by canonical ID.
// If an executable Command with the same ID already exists, its Run and Enabled
// callbacks are preserved while its metadata and label aliases are refreshed.
func (r *Registry) RegisterSpec(spec CommandSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := strings.TrimSpace(spec.ID)
	existing, exists := r.commands[id]
	cmd := Command{
		ID:       spec.ID,
		Label:    spec.Label,
		Aliases:  spec.Aliases,
		TitleEN:  spec.TitleEN,
		TitleZH:  spec.TitleZH,
		Category: spec.Category,
		Source:   spec.Source,
		Flags:    spec.Flags,
	}
	if exists {
		cmd.Run = existing.Run
		cmd.Enabled = existing.Enabled
	}
	return r.registerLocked(cmd)
}

// RegisterCommand registers or updates an executable command by canonical ID.
func (r *Registry) RegisterCommand(cmd Command) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.registerLocked(cmd)
}

func (r *Registry) registerLocked(cmd Command) error {
	id := strings.TrimSpace(cmd.ID)
	if id == "" {
		return fmt.Errorf("workbench: command ID is required")
	}
	if owner, exists := r.byLabel[id]; exists && owner != id {
		return fmt.Errorf("workbench: command ID %q conflicts with label owned by %q", id, owner)
	}

	cmd.ID = id
	cmd.Label = strings.TrimSpace(cmd.Label)
	if cmd.Source == "" {
		cmd.Source = "core"
	}

	// Normalize and deduplicate label + aliases, keeping order deterministic.
	var keys []string
	seen := map[string]struct{}{id: {}}
	if cmd.Label != "" {
		if _, dup := seen[cmd.Label]; !dup {
			seen[cmd.Label] = struct{}{}
			keys = append(keys, cmd.Label)
		}
	}
	var cleanAliases []string
	for _, raw := range cmd.Aliases {
		alias := strings.TrimSpace(raw)
		if alias == "" {
			continue
		}
		if _, dup := seen[alias]; dup {
			continue
		}
		seen[alias] = struct{}{}
		cleanAliases = append(cleanAliases, alias)
		keys = append(keys, alias)
	}
	cmd.Aliases = cleanAliases

	// Validate that no label/alias collides with another command's ID or label.
	for _, k := range keys {
		if other, exists := r.commands[k]; exists && other.ID != id {
			return fmt.Errorf("workbench: label %q conflicts with existing command ID %q", k, other.ID)
		}
		if owner, exists := r.byLabel[k]; exists && owner != id {
			return fmt.Errorf("workbench: label %q already registered to command %q", k, owner)
		}
	}

	// Remove stale label/alias mappings if updating an existing command ID.
	if prev, exists := r.commands[id]; exists {
		r.deleteLabelMappingsLocked(prev)
	} else {
		r.order = append(r.order, id)
	}

	r.commands[id] = cmd
	for _, k := range keys {
		r.byLabel[k] = id
	}
	return nil
}

func (r *Registry) deleteLabelMappingsLocked(cmd Command) {
	if cmd.Label != "" && r.byLabel[cmd.Label] == cmd.ID {
		delete(r.byLabel, cmd.Label)
	}
	for _, alias := range cmd.Aliases {
		if r.byLabel[alias] == cmd.ID {
			delete(r.byLabel, alias)
		}
	}
}

func (r *Registry) resolveLocked(key string) (Command, bool) {
	if key == "" {
		return Command{}, false
	}
	if cmd, ok := r.commands[key]; ok {
		return cmd, true
	}
	if id, ok := r.byLabel[key]; ok {
		cmd, found := r.commands[id]
		return cmd, found
	}
	return Command{}, false
}

// ResolveID resolves either a canonical command ID or a legacy label/alias to
// its canonical ID in O(1).
func (r *Registry) ResolveID(key string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cmd, ok := r.resolveLocked(key)
	if !ok {
		return "", false
	}
	return cmd.ID, true
}

// Command returns a registered command by canonical ID or legacy label/alias in O(1).
func (r *Registry) Command(key string) (Command, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cmd, ok := r.resolveLocked(key)
	if !ok {
		return Command{}, false
	}
	if len(cmd.Aliases) > 0 {
		cmd.Aliases = append([]string(nil), cmd.Aliases...)
	}
	return cmd, true
}

// Spec returns the declarative CommandSpec for a canonical ID or legacy label/alias in O(1).
func (r *Registry) Spec(key string) (CommandSpec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cmd, ok := r.resolveLocked(key)
	if !ok {
		return CommandSpec{}, false
	}
	return cmd.Spec(), true
}

// Flags returns the declarative CommandFlags for a canonical ID or legacy label/alias in O(1).
func (r *Registry) Flags(key string) (CommandFlags, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cmd, ok := r.resolveLocked(key)
	if !ok {
		return 0, false
	}
	return cmd.Flags, true
}

// CheckGate evaluates whether the command identified by key (ID, label, or alias)
// is allowed to run under ctx according to its declarative flags and Enabled hook.
func (r *Registry) CheckGate(key string, ctx CommandContext) (CommandSpec, GateStatus) {
	cmd, ok := r.Command(key)
	if !ok {
		return CommandSpec{}, GateNotFound
	}
	if status := CheckFlagsGate(cmd.Flags, ctx); !status.Allowed() {
		return cmd.Spec(), status
	}
	if cmd.Enabled != nil && !cmd.Enabled(ctx) {
		return cmd.Spec(), GateDisabled
	}
	return cmd.Spec(), GateAllowed
}

// ExecuteResult evaluates declarative gates and executes a registered command by
// canonical ID or legacy label/alias, returning the detailed GateStatus.
func (r *Registry) ExecuteResult(key string, ctx CommandContext) GateStatus {
	cmd, ok := r.Command(key)
	if !ok {
		return GateNotFound
	}
	if cmd.Run == nil {
		return GateNoHandler
	}
	if status := CheckFlagsGate(cmd.Flags, ctx); !status.Allowed() {
		return status
	}
	if cmd.Enabled != nil && !cmd.Enabled(ctx) {
		return GateDisabled
	}
	cmd.Run(ctx)
	return GateAllowed
}

// Execute invokes a registered command by ID or legacy label/alias if found,
// permitted by declarative gates, and enabled.
func (r *Registry) Execute(key string, ctx CommandContext) bool {
	return r.ExecuteResult(key, ctx).Allowed()
}

// Commands returns all registered commands in registration order (deduplicated).
func (r *Registry) Commands() []Command {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Command, 0, len(r.order))
	for _, id := range r.order {
		if cmd, ok := r.commands[id]; ok {
			if len(cmd.Aliases) > 0 {
				cmd.Aliases = append([]string(nil), cmd.Aliases...)
			}
			out = append(out, cmd)
		}
	}
	return out
}

// Specs returns all registered CommandSpecs in registration order (deduplicated).
func (r *Registry) Specs() []CommandSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]CommandSpec, 0, len(r.order))
	for _, id := range r.order {
		if cmd, ok := r.commands[id]; ok {
			out = append(out, cmd.Spec())
		}
	}
	return out
}

// SetDecorations replaces line decorations from source for the given document key.
func (r *Registry) SetDecorations(docKey, source string, items []LineDecoration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur := r.decorations[docKey]
	kept := cur[:0]
	for _, d := range cur {
		if d.Source != source {
			kept = append(kept, d)
		}
	}
	for _, d := range items {
		d.Source = source
		kept = append(kept, d)
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].Line < kept[j].Line })
	if len(kept) == 0 {
		delete(r.decorations, docKey)
	} else {
		r.decorations[docKey] = append([]LineDecoration(nil), kept...)
	}
}

// ClearDocumentDecorations removes all line decorations associated with docKey.
func (r *Registry) ClearDocumentDecorations(docKey string) {
	r.mu.Lock()
	delete(r.decorations, docKey)
	r.mu.Unlock()
}

// Decorations returns a snapshot of all line decorations for docKey.
func (r *Registry) Decorations(docKey string) []LineDecoration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]LineDecoration(nil), r.decorations[docKey]...)
}

// RemoveSource removes all commands, label mappings, and decorations owned by source.
func (r *Registry) RemoveSource(source string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, cmd := range r.commands {
		if cmd.Source == source {
			r.deleteLabelMappingsLocked(cmd)
			delete(r.commands, id)
		}
	}
	newOrder := r.order[:0]
	for _, id := range r.order {
		if _, ok := r.commands[id]; ok {
			newOrder = append(newOrder, id)
		}
	}
	r.order = newOrder

	for k, list := range r.decorations {
		var kept []LineDecoration
		for _, d := range list {
			if d.Source != source {
				kept = append(kept, d)
			}
		}
		if len(kept) == 0 {
			delete(r.decorations, k)
		} else {
			r.decorations[k] = kept
		}
	}
}
