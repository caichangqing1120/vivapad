package macro

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
)

type stepJSONOut struct {
	Selection   SelectionAction `json:"selection,omitempty"`
	SelectFlags SelectionFlags  `json:"select_flags,omitempty"`
	Kind        Kind            `json:"kind"`
	TextKind    string          `json:"text_kind,omitempty"`
	Text        string          `json:"text,omitempty"`
	Command     string          `json:"command,omitempty"`
	Code        string          `json:"code,omitempty"`
	Line        string          `json:"line,omitempty"`
	Comment     string          `json:"comment,omitempty"`
	LinePrefix  string          `json:"line_prefix,omitempty"`
	BlockStart  string          `json:"block_start,omitempty"`
	BlockEnd    string          `json:"block_end,omitempty"`
}

type stepJSONIn struct {
	Selection   SelectionAction `json:"selection,omitempty"`
	SelectFlags SelectionFlags  `json:"select_flags,omitempty"`
	Kind        Kind            `json:"kind"`
	TextKind    json.RawMessage `json:"text_kind,omitempty"`
	Text        string          `json:"text,omitempty"`
	Command     json.RawMessage `json:"command,omitempty"`
	Code        json.RawMessage `json:"code,omitempty"`
	Line        string          `json:"line,omitempty"`
	Comment     string          `json:"comment,omitempty"`
	LinePrefix  string          `json:"line_prefix,omitempty"`
	BlockStart  string          `json:"block_start,omitempty"`
	BlockEnd    string          `json:"block_end,omitempty"`
}

type enumSpec[T comparable] struct {
	val       T
	name      string
	legacyInt int64
}

var textEventKindSpecs = []enumSpec[app.TextEventKind]{
	{app.TextInsert, "insert", 1},
	{app.TextSetMarked, "set-marked", 2},
	{app.TextUnmark, "unmark", 3},
	{app.TextCommandEvent, "command", 4},
	{app.TextSetSelection, "set-selection", 5},
	{app.TextPaste, "paste", 6},
	{app.TextPasteNoText, "paste-no-text", 7},
	{app.TextCancelComposition, "cancel-composition", 8},
}

var textCommandSpecs = []enumSpec[app.TextCommand]{
	{app.TextDeleteBackward, "delete-backward", 1},
	{app.TextDeleteForward, "delete-forward", 2},
	{app.TextMoveLeft, "move-left", 3},
	{app.TextMoveRight, "move-right", 4},
	{app.TextMoveLeftAndModifySelection, "move-left-select", 5},
	{app.TextMoveRightAndModifySelection, "move-right-select", 6},
	{app.TextInsertNewline, "insert-newline", 7},
	{app.TextInsertTab, "insert-tab", 8},
	{app.TextInsertLineBreak, "insert-line-break", 9},
	{app.TextUndo, "undo", 10},
	{app.TextRedo, "redo", 11},
	{app.TextSelectAll, "select-all", 12},
	{app.TextMoveLineStart, "move-line-start", 13},
	{app.TextMoveLineEnd, "move-line-end", 14},
	{app.TextMoveLineStartAndModifySelection, "move-line-start-select", 15},
	{app.TextMoveLineEndAndModifySelection, "move-line-end-select", 16},
	{app.TextMoveDocumentStart, "move-document-start", 17},
	{app.TextMoveDocumentEnd, "move-document-end", 18},
	{app.TextMoveDocumentStartAndModifySelection, "move-document-start-select", 19},
	{app.TextMoveDocumentEndAndModifySelection, "move-document-end-select", 20},
	{app.TextMoveWordLeft, "move-word-left", 21},
	{app.TextMoveWordRight, "move-word-right", 22},
	{app.TextMoveWordLeftAndModifySelection, "move-word-left-select", 23},
	{app.TextMoveWordRightAndModifySelection, "move-word-right-select", 24},
	{app.TextDeleteWordBackward, "delete-word-backward", 25},
	{app.TextDeleteWordForward, "delete-word-forward", 26},
	{app.TextDeleteToLineStart, "delete-to-line-start", 27},
	{app.TextDeleteToLineEnd, "delete-to-line-end", 28},
}

var codeEditorCommandSpecs = []enumSpec[components.CodeEditorCommand]{
	{components.CodeEditorInsertTab, "insert-tab", 1},
	{components.CodeEditorOutdent, "outdent", 2},
	{components.CodeEditorIndent, "indent", 3},
	{components.CodeEditorToggleComment, "toggle-comment", 4},
	{components.CodeEditorMoveLinesUp, "move-lines-up", 5},
	{components.CodeEditorMoveLinesDown, "move-lines-down", 6},
	{components.CodeEditorDuplicateLinesUp, "duplicate-lines-up", 7},
	{components.CodeEditorDuplicateLinesDown, "duplicate-lines-down", 8},
	{components.CodeEditorDeleteLines, "delete-lines", 9},
}

type enumCodec[T comparable] struct {
	field       string
	zero        T
	valToName   map[T]string
	nameToVal   map[string]T
	legacyToVal map[int64]T
}

func newEnumCodec[T comparable](field string, specs []enumSpec[T]) enumCodec[T] {
	c := enumCodec[T]{
		field:       field,
		valToName:   make(map[T]string, len(specs)),
		nameToVal:   make(map[string]T, len(specs)),
		legacyToVal: make(map[int64]T, len(specs)),
	}
	for _, s := range specs {
		c.valToName[s.val] = s.name
		c.nameToVal[s.name] = s.val
		c.legacyToVal[s.legacyInt] = s.val
	}
	return c
}

func (c enumCodec[T]) format(v T) (string, error) {
	if v == c.zero {
		return "", nil
	}
	name, ok := c.valToName[v]
	if !ok {
		return "", fmt.Errorf("unknown macro %s value %v", c.field, v)
	}
	return name, nil
}

func (c enumCodec[T]) parse(raw json.RawMessage) (T, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return c.zero, nil
	}
	if trimmed[0] == '"' {
		var name string
		if err := json.Unmarshal(trimmed, &name); err != nil {
			return c.zero, fmt.Errorf("invalid macro %s string: %w", c.field, err)
		}
		if name == "" {
			return c.zero, nil
		}
		val, ok := c.nameToVal[name]
		if !ok {
			return c.zero, fmt.Errorf("unknown macro %s %q", c.field, name)
		}
		return val, nil
	}
	// Backward compatibility with legacy integer-encoded macro files.
	num, err := strconv.ParseInt(string(trimmed), 10, 64)
	if err != nil {
		return c.zero, fmt.Errorf("invalid macro %s token %s", c.field, string(trimmed))
	}
	if num == 0 {
		return c.zero, nil
	}
	val, ok := c.legacyToVal[num]
	if !ok {
		return c.zero, fmt.Errorf("unknown legacy macro %s %d", c.field, num)
	}
	return val, nil
}

var (
	textEventKindCodec     = newEnumCodec("text_kind", textEventKindSpecs)
	textCommandCodec       = newEnumCodec("command", textCommandSpecs)
	codeEditorCommandCodec = newEnumCodec("code", codeEditorCommandSpecs)
)

// MarshalJSON persists Viva enum fields as stable human-readable strings so
// upstream Viva iota changes never corrupt saved user macros.
func (s Step) MarshalJSON() ([]byte, error) {
	textKind, err := textEventKindCodec.format(s.TextKind)
	if err != nil {
		return nil, err
	}
	command, err := textCommandCodec.format(s.Command)
	if err != nil {
		return nil, err
	}
	code, err := codeEditorCommandCodec.format(s.Code)
	if err != nil {
		return nil, err
	}
	return json.Marshal(stepJSONOut{
		Selection:   s.Selection,
		SelectFlags: s.SelectFlags,
		Kind:        s.Kind,
		TextKind:    textKind,
		Text:        s.Text,
		Command:     command,
		Code:        code,
		Line:        s.Line,
		Comment:     s.Comment,
		LinePrefix:  s.LinePrefix,
		BlockStart:  s.BlockStart,
		BlockEnd:    s.BlockEnd,
	})
}

// UnmarshalJSON accepts both the stable string enum representation and legacy
// integer enum values from older macro files.
func (s *Step) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var in stepJSONIn
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("macro step has trailing data")
	}
	textKind, err := textEventKindCodec.parse(in.TextKind)
	if err != nil {
		return err
	}
	command, err := textCommandCodec.parse(in.Command)
	if err != nil {
		return err
	}
	code, err := codeEditorCommandCodec.parse(in.Code)
	if err != nil {
		return err
	}
	*s = Step{
		Selection:   in.Selection,
		SelectFlags: in.SelectFlags,
		Kind:        in.Kind,
		TextKind:    textKind,
		Text:        in.Text,
		Command:     command,
		Code:        code,
		Line:        in.Line,
		Comment:     in.Comment,
		LinePrefix:  in.LinePrefix,
		BlockStart:  in.BlockStart,
		BlockEnd:    in.BlockEnd,
	}
	return nil
}
