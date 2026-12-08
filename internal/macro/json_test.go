package macro

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
)

func TestStepJSONPersistsReadableStringEnumsAndReadsLegacyIntegers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "macro.json")
	steps := []Step{
		{Kind: TextStep, TextKind: app.TextInsert, Text: "hello"},
		{Kind: TextStep, TextKind: app.TextPaste, Text: "world"},
		{Kind: TextStep, TextKind: app.TextCommandEvent, Command: app.TextMoveWordLeftAndModifySelection},
		{Kind: CodeStep, Code: components.CodeEditorDuplicateLinesDown},
	}
	if err := Save(path, steps); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, wantToken := range []string{
		`"text_kind":"insert"`,
		`"text_kind":"paste"`,
		`"text_kind":"command"`,
		`"command":"move-word-left-select"`,
		`"code":"duplicate-lines-down"`,
	} {
		if !strings.Contains(text, wantToken) {
			t.Fatalf("serialized macro missing stable string enum %s:\n%s", wantToken, text)
		}
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, steps) {
		t.Fatalf("round-trip string enum macro = %+v, %v", got, err)
	}

	// Legacy integer-encoded macro file must load identically into the same Steps.
	legacyJSON := `{"version":1,"steps":[` +
		`{"kind":"text","text_kind":1,"text":"hello"},` +
		`{"kind":"text","text_kind":6,"text":"world"},` +
		`{"kind":"text","text_kind":4,"command":23},` +
		`{"kind":"code","code":8}` +
		`]}`
	if err := os.WriteFile(path, []byte(legacyJSON), 0600); err != nil {
		t.Fatal(err)
	}
	loadedLegacy, err := Load(path)
	if err != nil || !reflect.DeepEqual(loadedLegacy, steps) {
		t.Fatalf("legacy integer macro = %+v, err=%v, want %+v", loadedLegacy, err, steps)
	}
}

func TestStepJSONAllKnownEnumsRoundTripAndMatchLegacyInts(t *testing.T) {
	for _, spec := range textEventKindSpecs {
		if int64(spec.val) != spec.legacyInt {
			t.Fatalf("TextEventKind %s: live=%d legacy=%d", spec.name, spec.val, spec.legacyInt)
		}
		step := Step{Kind: TextStep, TextKind: spec.val}
		data, err := json.Marshal(step)
		if err != nil {
			t.Fatalf("marshal %s: %v", spec.name, err)
		}
		if !strings.Contains(string(data), fmt.Sprintf(`"text_kind":%q`, spec.name)) {
			t.Fatalf("marshal %s produced %s", spec.name, data)
		}
		var out Step
		if err := json.Unmarshal(data, &out); err != nil || out.TextKind != spec.val {
			t.Fatalf("unmarshal string %s: %+v, %v", spec.name, out, err)
		}
		legacy := fmt.Sprintf(`{"kind":"text","text_kind":%d}`, spec.legacyInt)
		var outLegacy Step
		if err := json.Unmarshal([]byte(legacy), &outLegacy); err != nil || outLegacy.TextKind != spec.val {
			t.Fatalf("unmarshal legacy int %d (%s): %+v, %v", spec.legacyInt, spec.name, outLegacy, err)
		}
	}

	for _, spec := range textCommandSpecs {
		if int64(spec.val) != spec.legacyInt {
			t.Fatalf("TextCommand %s: live=%d legacy=%d", spec.name, spec.val, spec.legacyInt)
		}
		step := Step{Kind: TextStep, TextKind: app.TextCommandEvent, Command: spec.val}
		data, err := json.Marshal(step)
		if err != nil {
			t.Fatalf("marshal %s: %v", spec.name, err)
		}
		if !strings.Contains(string(data), fmt.Sprintf(`"command":%q`, spec.name)) {
			t.Fatalf("marshal %s produced %s", spec.name, data)
		}
		var out Step
		if err := json.Unmarshal(data, &out); err != nil || out.Command != spec.val {
			t.Fatalf("unmarshal string %s: %+v, %v", spec.name, out, err)
		}
		legacy := fmt.Sprintf(`{"kind":"text","text_kind":4,"command":%d}`, spec.legacyInt)
		var outLegacy Step
		if err := json.Unmarshal([]byte(legacy), &outLegacy); err != nil || outLegacy.Command != spec.val {
			t.Fatalf("unmarshal legacy int %d (%s): %+v, %v", spec.legacyInt, spec.name, outLegacy, err)
		}
	}

	for _, spec := range codeEditorCommandSpecs {
		if int64(spec.val) != spec.legacyInt {
			t.Fatalf("CodeEditorCommand %s: live=%d legacy=%d", spec.name, spec.val, spec.legacyInt)
		}
		step := Step{Kind: CodeStep, Code: spec.val}
		data, err := json.Marshal(step)
		if err != nil {
			t.Fatalf("marshal %s: %v", spec.name, err)
		}
		if !strings.Contains(string(data), fmt.Sprintf(`"code":%q`, spec.name)) {
			t.Fatalf("marshal %s produced %s", spec.name, data)
		}
		var out Step
		if err := json.Unmarshal(data, &out); err != nil || out.Code != spec.val {
			t.Fatalf("unmarshal string %s: %+v, %v", spec.name, out, err)
		}
		legacy := fmt.Sprintf(`{"kind":"code","code":%d}`, spec.legacyInt)
		var outLegacy Step
		if err := json.Unmarshal([]byte(legacy), &outLegacy); err != nil || outLegacy.Code != spec.val {
			t.Fatalf("unmarshal legacy int %d (%s): %+v, %v", spec.legacyInt, spec.name, outLegacy, err)
		}
	}
}

func TestStepJSONRejectsUnknownValuesAndInvalidTypes(t *testing.T) {
	// Unknown enum values must fail MarshalJSON instead of leaking raw ints.
	for _, bad := range []Step{
		{Kind: TextStep, TextKind: app.TextEventKind(250)},
		{Kind: TextStep, TextKind: app.TextCommandEvent, Command: app.TextCommand(250)},
		{Kind: CodeStep, Code: components.CodeEditorCommand(250)},
	} {
		if _, err := json.Marshal(bad); err == nil {
			t.Fatalf("MarshalJSON accepted unknown enum value: %+v", bad)
		}
	}

	// Unknown strings, unknown legacy ints, wrong types, and unknown fields must fail UnmarshalJSON.
	for _, raw := range []string{
		`{"kind":"text","text_kind":"nonexistent"}`,
		`{"kind":"text","text_kind":99}`,
		`{"kind":"text","text_kind":-1}`,
		`{"kind":"text","text_kind":1.5}`,
		`{"kind":"text","text_kind":true}`,
		`{"kind":"text","text_kind":"command","command":"future-cmd"}`,
		`{"kind":"text","text_kind":"command","command":200}`,
		`{"kind":"code","code":"future-code"}`,
		`{"kind":"code","code":77}`,
		`{"kind":"text","text_kind":"insert","extra_unknown":1}`,
	} {
		var step Step
		if err := json.Unmarshal([]byte(raw), &step); err == nil {
			t.Fatalf("UnmarshalJSON accepted invalid input %s -> %+v", raw, step)
		}
	}

	// Legacy named macros file with integer enums also loads cleanly.
	namedPath := filepath.Join(t.TempDir(), "named-macros.json")
	legacyNamed := `{"version":1,"macros":[{"name":"Legacy","steps":[{"kind":"text","text_kind":1,"text":"hi"},{"kind":"code","code":4}]}]}`
	if err := os.WriteFile(namedPath, []byte(legacyNamed), 0600); err != nil {
		t.Fatal(err)
	}
	gotNamed, err := LoadNamed(namedPath)
	if err != nil || len(gotNamed) != 1 || gotNamed[0].Steps[0].TextKind != app.TextInsert || gotNamed[0].Steps[1].Code != components.CodeEditorToggleComment {
		t.Fatalf("LoadNamed legacy = %+v, %v", gotNamed, err)
	}
}
