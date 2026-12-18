package outline

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseJSONOutlineAndPaths(t *testing.T) {
	src := "{\n  \"service\": \"vivapad\",\n  \"users\": [\n    {\"name\": \"Alice\", \"active\": true},\n    {\"name\": \"Bob\"}\n  ]\n}"
	nodes, err := Parse(".json", src)
	if err != nil {
		t.Fatalf("Parse JSON error: %v", err)
	}
	if len(nodes) != 1 || len(nodes[0].Children) != 2 {
		t.Fatalf("unexpected root nodes: %+v", nodes)
	}
	users := nodes[0].Children[1]
	if users.Path != "$.users" || users.Line != 3 {
		t.Fatalf("users node = %+v", users)
	}
	if len(users.Children) != 2 || users.Children[1].Children[0].Path != "$.users[1].name" || users.Children[1].Children[0].Line != 5 {
		t.Fatalf("nested child = %+v", users.Children)
	}

	flat := Flatten(nodes, map[string]bool{"$": true}, "bob")
	if len(flat) != 4 || flat[3].Node.Path != "$.users[1].name" {
		t.Fatalf("filtered flatten = %+v", flat)
	}

	streamNodes, _, err := ParseJSONStreamString(`{"http.status": 200, "k8s-pod": {"id": "a1"}}`, 100, 6)
	if err != nil || len(streamNodes) != 2 {
		t.Fatalf("ParseJSONStreamString special keys: nodes=%+v err=%v", streamNodes, err)
	}
	if streamNodes[0].Path != "$['http.status']" || streamNodes[1].Path != "$['k8s-pod']" || streamNodes[1].Children[0].Path != "$['k8s-pod'].id" {
		t.Fatalf("unexpected bracketed stream JSONPaths: %+v", streamNodes)
	}
}

func TestParseXMLOutlineAndXPaths(t *testing.T) {
	src := "<root>\n  <item id=\"a\"><title>One</title></item>\n  <item id=\"b\"><title>Two</title></item>\n</root>\n"
	nodes, err := Parse(".xml", src)
	if err != nil {
		t.Fatalf("Parse XML error: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Path != "/root" {
		t.Fatalf("root = %+v", nodes)
	}
	if len(nodes[0].Children) != 2 {
		t.Fatalf("children = %+v", nodes[0].Children)
	}
	second := nodes[0].Children[1]
	if second.Path != "/root/item[2]" || second.Line != 3 || second.Children[0].Path != "/root/item[2]/title[1]" {
		t.Fatalf("second item = %+v", second)
	}
}

func TestParseMarkdownOutlineSectionsFencesAndCap(t *testing.T) {
	src := strings.Join([]string{
		"# Title",
		"Intro body.",
		"## Section A",
		"```markdown",
		"~~~",
		"# Not a heading inside backtick fence",
		"```",
		"### Child A1",
		"Child body.",
		"## Section B",
		"Section B body.",
	}, "\n")
	nodes, err := Parse(".md", src)
	if err != nil {
		t.Fatalf("Parse Markdown error: %v", err)
	}
	if len(nodes) != 1 || len(nodes[0].Children) != 2 {
		t.Fatalf("expected 1 root with 2 H2 sections (ignoring fenced heading), got %+v", nodes)
	}
	secA := nodes[0].Children[0]
	gotA := ExtractSubtree(src, secA)
	if !strings.Contains(gotA, "Child body.") || strings.Contains(gotA, "## Section B") {
		t.Fatalf("Section A subtree should include child body and stop before Section B, got:\n%s", gotA)
	}
	secB := nodes[0].Children[1]
	gotB := ExtractSubtree(src, secB)
	if !strings.Contains(gotB, "Section B body.") {
		t.Fatalf("Section B subtree should span to EOF, got:\n%s", gotB)
	}

	// Node count must be capped at maxOutlineNodes.
	var huge strings.Builder
	for i := 0; i < maxOutlineNodes+200; i++ {
		fmt.Fprintf(&huge, "## Heading %d\n", i)
	}
	capped, err := Parse(".md", huge.String())
	if err != nil {
		t.Fatalf("Parse huge Markdown error: %v", err)
	}
	total, _ := CountStats(capped)
	if total != maxOutlineNodes {
		t.Fatalf("Markdown outline nodes = %d, want capped at %d", total, maxOutlineNodes)
	}
}
