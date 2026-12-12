package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
)

func TestJSONFoldNodeSelectDeleteAndUndo(t *testing.T) {
	const source = "[\n  {\"keep\":1},\n  {\n    \"名\": \"猫\",\n    \"items\": [1, 2]\n  }\n]\n"
	const want = "[\n  {\"keep\":1}\n]\n"
	for _, direct := range []bool{false, true} {
		for _, theme := range []string{"Classic Light", "Modern Dark"} {
			for _, size := range [][2]int{{800, 600}, {1280, 800}} {
				t.Run(fmt.Sprintf("direct=%v/%s/%dx%d", direct, theme, size[0], size[1]), func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "nodes.json")
					if err := os.WriteFile(path, []byte(source), 0600); err != nil {
						t.Fatal(err)
					}
					state := newModelWithFiles([]string{path})
					state.preferencesPath = filepath.Join(t.TempDir(), "preferences.json")
					state.command("Theme: " + theme)
					doc := state.space.Current()
					doc.GoToLine(3)
					session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
					if err != nil {
						t.Fatal(err)
					}
					defer session.Close()
					driver := session.Driver()
					if err := driver.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					clickID(t, driver, leftFoldScope.At(2))
					badge := scrollbarBounds(t, session, leftFoldBadgeScope.At(2))
					if err := driver.ClickButton(badge.X+badge.Width/2, badge.Y+badge.Height/2, gfx.PointerButtonSecondary); err != nil {
						t.Fatal(err)
					}
					shot := func(stage string) {
						t.Helper()
						if issues := headless.CheckLayout(driver.Snapshot()); len(issues) != 0 {
							t.Fatalf("%s layout: %+v", stage, issues)
						}
						if output := os.Getenv("VIVAPAD_JSON_NODE_SHOTS"); output != "" && direct {
							if err := os.MkdirAll(output, 0755); err != nil {
								t.Fatal(err)
							}
							name := fmt.Sprintf("%s-%dx%d-%s.png", strings.ReplaceAll(theme, " ", "-"), size[0], size[1], stage)
							if err := session.Screenshot(filepath.Join(output, name)); err != nil {
								t.Fatal(err)
							}
						}
					}
					if hit, ok := contextMenuHit(driver, "Select Entire JSON Node"); !ok || hit.Disabled {
						t.Fatal("fold badge has no node selection action")
					}
					shot("menu")
					if direct {
						clickContextMenu(t, driver, "Delete Entire JSON Node")
					} else {
						clickContextMenu(t, driver, "Select Entire JSON Node")
						sel := doc.Editor.Selection()
						if selected := source[doc.Editor.ByteOffset(sel.Start):doc.Editor.ByteOffset(sel.End)]; selected != ",\n  {\n    \"名\": \"猫\",\n    \"items\": [1, 2]\n  }" {
							t.Fatalf("selected %q", selected)
						}
						if !state.folded[doc][2] || doc.Dirty() || doc.Editor.CanUndo() {
							t.Fatal("node selection expanded its fold or edited the document")
						}
						shot("selected")
						if err := driver.Key(gfx.KeyDelete, 0); err != nil {
							t.Fatal(err)
						}
					}
					if got := doc.Editor.String(); got != want || !doc.Dirty() {
						t.Fatalf("Delete = %q, dirty=%v", got, doc.Dirty())
					}
					shot("deleted")
					rightClickEditor(t, driver, editorID)
					clickContextMenu(t, driver, "Undo")
					if got := doc.Editor.String(); got != source || doc.Dirty() || doc.Editor.CanUndo() {
						t.Fatalf("single Undo = %q, dirty=%v, more undo=%v", got, doc.Dirty(), doc.Editor.CanUndo())
					}
				})
			}
		}
	}
}

func TestJSONFoldNodeSelectionInSplitReadOnlyAndRowTargets(t *testing.T) {
	const source = "[\r\n  {\r\n    \"名\": \"猫\"\r\n  },\r\n  0\r\n]\r\n"
	for _, direct := range []bool{false, true} {
		for _, target := range []string{"gutter", "row", "read-only"} {
			t.Run(fmt.Sprintf("direct=%v/%s", direct, target), func(t *testing.T) {
				root := t.TempDir()
				leftPath, rightPath := filepath.Join(root, "left.txt"), filepath.Join(root, "right.json")
				for path, value := range map[string]string{leftPath: "untouched", rightPath: source} {
					if err := os.WriteFile(path, []byte(value), 0600); err != nil {
						t.Fatal(err)
					}
				}
				state := newModelWithFiles([]string{leftPath, rightPath})
				state.toggleSplit()
				doc := state.paneDocument(1)
				state.readOnly[doc] = target == "read-only"
				state.language = "zh-CN"
				state.resolveInterfaceLanguage()
				session, err := headless.Open(newConfig(state), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				driver := session.Driver()
				if err := driver.Resize(1280, 800); err != nil {
					t.Fatal(err)
				}
				clickID(t, driver, rightFoldScope.At(1))
				state.activatePane(0)
				bounds := scrollbarBounds(t, session, rightFoldScope.At(1))
				x, y := bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2
				if target == "row" {
					x += 160
				}
				if err := driver.ClickButton(x, y, gfx.PointerButtonSecondary); err != nil {
					t.Fatal(err)
				}
				if direct {
					if issues := headless.CheckLayout(driver.Snapshot()); len(issues) != 0 {
						t.Fatalf("split menu layout: %+v", issues)
					}
					if output := os.Getenv("VIVAPAD_JSON_NODE_SHOTS"); output != "" {
						if err := os.MkdirAll(output, 0755); err != nil {
							t.Fatal(err)
						}
						if err := session.Screenshot(filepath.Join(output, "split-"+target+"-menu.png")); err != nil {
							t.Fatal(err)
						}
					}
					if target == "read-only" {
						hit, ok := contextMenuHit(driver, "删除整个 JSON 节点")
						if !ok || !hit.Disabled {
							t.Fatalf("read-only node deletion not disabled: %+v", hit)
						}
						if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
							t.Fatal(err)
						}
					} else {
						clickContextMenu(t, driver, "删除整个 JSON 节点")
					}
				} else {
					clickContextMenu(t, driver, "选中整个 JSON 节点")
					if state.activePane != 1 || !state.folded[doc][1] {
						t.Fatalf("wrong pane or expanded fold: pane=%d folded=%v", state.activePane, state.folded[doc])
					}
					if err := driver.Key(gfx.KeyDelete, 0); err != nil {
						t.Fatal(err)
					}
				}
				if state.activePane != 1 {
					t.Fatalf("node operation activated pane %d instead of 1", state.activePane)
				}
				if target == "read-only" && (doc.Dirty() || doc.Editor.CanUndo()) {
					t.Fatal("read-only node deletion modified the document")
				}
				want := "[\r\n  0\r\n]\r\n"
				if target == "read-only" {
					want = source
				}
				if got := doc.Editor.String(); got != strings.ReplaceAll(want, "\r\n", "\n") {
					t.Fatalf("Delete = %q, want normalized %q", got, want)
				}
				if err := doc.Save(""); err != nil {
					t.Fatal(err)
				}
				if disk, err := os.ReadFile(rightPath); err != nil || string(disk) != want {
					t.Fatalf("saved bytes = %q, want %q (%v)", disk, want, err)
				}
				if got := state.paneDocument(0).Editor.String(); got != "untouched" {
					t.Fatalf("other pane changed: %q", got)
				}
			})
		}
	}
}

func TestJSONFoldNodeSelectionRejectsChangedSourceAndInvalidJSON(t *testing.T) {
	const source = "[\n  {\n    \"x\": 1\n  },\n  0\n]\n"
	for _, action := range []string{"Select Entire JSON Node", "Delete Entire JSON Node"} {
		for _, mode := range []string{"edit", "reload", "invalid", "root"} {
			t.Run(action+"/"+mode, func(t *testing.T) {
				value := source
				if mode == "invalid" {
					value = strings.Replace(value, "\"x\": 1", "\"x\": bad", 1)
				}
				path := filepath.Join(t.TempDir(), "nodes.json")
				if err := os.WriteFile(path, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
				state := newModelWithFiles([]string{path})
				doc := state.space.Current()
				session, err := headless.Open(newConfig(state), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				driver := session.Driver()
				header := 1
				if mode == "root" {
					header = 0
				}
				clickID(t, driver, leftFoldScope.At(header))
				b := scrollbarBounds(t, session, leftFoldBadgeScope.At(header))
				if err := driver.ClickButton(b.X+b.Width/2, b.Y+b.Height/2, gfx.PointerButtonSecondary); err != nil {
					t.Fatal(err)
				}
				if mode == "invalid" || mode == "root" {
					if _, ok := contextMenuHit(driver, action); ok {
						t.Fatal("unsafe structural selection was offered")
					}
					return
				}
				if mode == "reload" {
					doc.Editor = text.NewEditor("[]\n")
				} else {
					doc.Editor.MoveTo(0, false)
					doc.Editor.Insert(" ")
				}
				before, sel := doc.Editor.String(), doc.Editor.Selection()
				clickContextMenu(t, driver, action)
				if doc.Editor.String() != before || doc.Editor.Selection() != sel || !strings.Contains(state.notice, "Document changed") {
					t.Fatalf("stale selection accepted: text=%q selection=%v notice=%q", doc.Editor.String(), doc.Editor.Selection(), state.notice)
				}
			})
		}
	}
}

func TestJSONPartialSelectionEndingInsideClosingLineRevealsFold(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	const source = "[\n  {\n    \"x\": 1\n  }\n]"
	doc.Editor.Insert(source)
	state.command("JSON")
	state.toggleFold(doc, 1)
	doc.Editor.SetSelection(text.Range{Start: strings.Index(source, "{"), End: strings.Index(source, "  }") + 1})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.folded[doc][1] {
		t.Fatal("partial closing-line selection remained hidden")
	}
}
