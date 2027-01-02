package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestSearchRegexOptionContainsItsLinuxWidth(t *testing.T) {
	state := newModel()
	state.searchOpen = true
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, size := range []struct {
		name          string
		width, height int
	}{{"desktop", 1280, 800}, {"compact", 640, 400}} {
		t.Run(size.name, func(t *testing.T) {
			if err := session.Resize(size.width, size.height); err != nil {
				t.Fatal(err)
			}
			snapshot := session.Snapshot()
			snapshot.TextWidths = append([]float32(nil), snapshot.TextWidths...)
			matched := 0
			for index, text := range snapshot.Texts {
				if text.Value == "Regular expression" {
					snapshot.TextWidths[index] = 105
					matched++
				}
			}
			if matched != 1 {
				t.Fatalf("search regex label count = %d", matched)
			}
			if problems := headless.CheckLayout(snapshot); len(problems) != 0 {
				t.Fatalf("Linux-width search label spills at %s: %+v", size.name, problems)
			}
		})
	}
}

func TestCompactFindBarFitsLinuxRegexWithBothScopes(t *testing.T) {
	state := newModel()
	state.command("Replace...")
	state.searchOptions.Regex = true
	const pattern = `\b\d{1,3}(?:\.\d{1,3}){3}\b`
	state.query.Insert(pattern)
	session, driver := openHeadlessState(t, state, 640, 400)
	clickID(t, driver, replacementID)
	for _, id := range []gfx.ID{findAllCurrentID, findAllOpenID} {
		if _, ok := hitByID(driver, id); !ok {
			t.Fatalf("missing search scope %v", id)
		}
	}
	snapshot := session.Snapshot()
	snapshot.TextWidths = append([]float32(nil), snapshot.TextWidths...)
	for i, label := range snapshot.Texts {
		if label.Value == pattern {
			// Ubuntu measures the IPv4 expression at 165.88 logical pixels.
			snapshot.TextWidths[i] = max(snapshot.TextWidths[i], 166)
			if problems := headless.CheckLayout(snapshot); len(problems) != 0 {
				t.Fatalf("compact query clipped: %+v", problems)
			}
			return
		}
	}
	t.Fatal("missing IPv4 expression")
}

// Windows UI Automation uses the full accessible name, even when the
// narrow Find bar paints a shorter caption. The two scopes must be distinct.
func TestFindBarScopeNamesAndFocus(t *testing.T) {
	for _, view := range []struct {
		name string
		w, h int
	}{{"compact", 640, 400}, {"desktop", 960, 600}} {
		t.Run(view.name, func(t *testing.T) {
			state := newModel()
			state.space.Current().Editor.Insert("hit in another tab")
			doc := state.space.NewDocument()
			doc.Editor.Insert("anchor\nhit one\nhit two\n")
			state.showInActivePane(doc)
			session := openUXSession(t, state, view.w, view.h)
			driver := session.Driver()
			clickID(t, driver, searchID)
			clickID(t, driver, queryID)
			if err := driver.Type("hit"); err != nil {
				t.Fatal(err)
			}
			for id, name := range map[gfx.ID]string{
				findAllCurrentID: "Find All in Current Document",
				findAllOpenID:    "Find All in Open Documents",
			} {
				hit, ok := hitByID(driver, id)
				if !ok || hit.Label != name || hit.Role != gfx.RoleButton || hit.Disabled {
					t.Fatalf("expected an enabled %q button, found %q", name, hit.Label)
				}
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("Find bar layout: %v", problems)
			}
			saveUXShot(t, session, "find-scopes-"+view.name+".png")
			clickID(t, driver, findAllCurrentID)
			if state.resultDocument != doc || len(state.fileResults.Matches) != 2 || !state.resultsOpen {
				t.Fatal("current-document search included another tab or lost a match")
			}
			clickID(t, driver, editorID)
			before := doc.Editor.Selection()
			for _, key := range []gfx.Key{gfx.KeyF7, gfx.KeyDown, gfx.KeyF7} {
				if err := driver.Key(key, 0); err != nil {
					t.Fatal(err)
				}
			}
			if driver.Snapshot().Focused != editorID || doc.Editor.Selection() != before || state.resultSelected != 0 {
				t.Fatal("F7 did not return to the unchanged selection after moving to the first result")
			}
			for _, key := range []gfx.Key{gfx.KeyF7, gfx.KeyDown, gfx.KeyEnter} {
				if err := driver.Key(key, 0); err != nil {
					t.Fatal(err)
				}
			}
			if line, _ := doc.Position(); line != 3 || driver.Snapshot().Focused != editorID {
				t.Fatal("Enter did not open the second match in the editor")
			}
			saveUXShot(t, session, "find-results-"+view.name+".png")
		})
	}
}
