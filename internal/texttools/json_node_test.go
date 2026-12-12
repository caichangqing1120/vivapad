package texttools

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestJSONNodeRemovalRange(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
		header             int
	}{
		{"first array item", "[\n  {\n    \"名\": \"猫\"\n  },\n  {\"keep\":1}\n]\n", "[\n  {\"keep\":1}\n]\n", 1},
		{"middle array item", "[0,\n  {\n    \"x\": 1\n  },\n  2]", "[0,\n  2]", 1},
		{"last array item", "[\n  0,\n  {\n    \"x\": 1\n  }\n]\n", "[\n  0\n]\n", 2},
		{"only array item", "[\n  {\n    \"x\": 1\n  }\n]\n", "[\n  \n]\n", 1},
		{"first property", "{\n  \"remove\": {\n    \"x\": 1\n  },\n  \"keep\": 2\n}", "{\n  \"keep\": 2\n}", 1},
		{"last property", "{\n  \"keep\": 2,\n  \"remove\": [\n    1\n  ]\n}", "{\n  \"keep\": 2\n}", 2},
		{"only property", "{\n  \"remove\": {\n    \"x\": 1\n  }\n}", "{\n  \n}", 1},
		{"nested property", "{\"parent\": {\n  \"remove\": [\n    {}\n  ],\n  \"keep\": true}}", "{\"parent\": {\n  \"keep\": true}}", 1},
		{"escaped braces and duplicate keys", "{\n  \"x\": \"[\\\"}]\",\n  \"x\": {\n    \"x\": \"}\"\n  },\n  \"x\": 3\n}", "{\n  \"x\": \"[\\\"}]\",\n  \"x\": 3\n}", 2},
		{"CRLF", "[\r\n\t{\r\n\t\t\"名\": \"猫\"\r\n\t},\r\n\t0\r\n]\r\n", "[\r\n\t0\r\n]\r\n", 1},
		{"inline sibling before folded node", "[\n  {}, {\n    \"deleteMe\": 1\n  }\n]", "[\n  {}\n]", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, end, ok := JSONNodeRemovalRange(tc.source, tc.header)
			if !ok {
				t.Fatal("node was not found")
			}
			got := tc.source[:start] + tc.source[end:]
			if got != tc.want || !json.Valid([]byte(got)) {
				t.Fatalf("removed [%d:%d]: got %q, want %q", start, end, got, tc.want)
			}
		})
	}
}

func TestJSONNodeRemovalRangeRejectsUnsafeTargets(t *testing.T) {
	for _, source := range []string{"{\n bad\n}", "[\n {},\n]", "[\n {}\n] true", "{\n\"x\":1\n}", "{\n\"x\":\"{\\\"}\"\n}"} {
		if _, _, ok := JSONNodeRemovalRange(source, 1); ok {
			t.Fatalf("accepted non-container or invalid target: %q", source)
		}
	}
	for _, header := range []int{-1, 0, 8} {
		if _, _, ok := JSONNodeRemovalRange("[\n {}\n]", header); ok {
			t.Fatalf("accepted root or absent line %d", header)
		}
	}
}

func TestJSONNodeRemovalRangeHasNoOutlineNodeLimit(t *testing.T) {
	source := "[" + strings.Repeat("0,", 5100) + "\n{\n\"x\":1\n}\n]"
	start, end, ok := JSONNodeRemovalRange(source, 1)
	if !ok || source[start:end] != ",\n{\n\"x\":1\n}" || !json.Valid([]byte(source[:start]+source[end:])) {
		t.Fatalf("late node range = %d:%d, found=%v", start, end, ok)
	}
}
