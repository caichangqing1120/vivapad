package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMacroMenuAnchorsToTranslatedLabel(t *testing.T) {
	for _, test := range []struct {
		name     string
		chinese  bool
		textSize string
	}{
		{"English", false, "medium"},
		{"Chinese", true, "medium"},
		{"Chinese large text", true, "large"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := startDriver(t)
			state.winHeaderScheme = "B"
			state.chineseUI = test.chinese
			state.uiTextSize = test.textSize
			if err := driver.Resize(1600, 900); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, menuScope.At(8))
			var label, row gfx.Rect
			for _, hit := range driver.Snapshot().Hits {
				switch hit.ID {
				case menuScope.At(7):
					label = hit.Bounds
				case menuItemScope.At(0):
					row = hit.Bounds
				}
			}
			if label.Width == 0 || row.Width == 0 || row.X != label.X+4 {
				t.Fatalf("macro menu row %+v does not start below label %+v", row, label)
			}
		})
	}
}
