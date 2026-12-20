package document

import (
	"fmt"

	"github.com/vivaui/viva/text"
)

// RedactMaskRune returns the mask rune appropriate for this document's
// encoding. Legacy code pages only guarantee ASCII, so they use '#' or '.'.
func (doc *Document) RedactMaskRune(bullet bool) rune {
	if doc != nil && doc.Encoding().IsLegacy() {
		if bullet {
			return '.'
		}
		return '#'
	}
	if bullet {
		return '●'
	}
	return '█'
}

// ValidateRedactRanges checks that ranges are sorted, non-overlapping, and
// within runeCount. Empty ranges are allowed and ignored by the masker.
func ValidateRedactRanges(ranges []text.Range, runeCount int) error {
	previous := 0
	for index, selection := range ranges {
		if selection.Start < previous || selection.End < selection.Start || selection.End > runeCount {
			return fmt.Errorf("invalid or overlapping redaction range %d", index)
		}
		previous = selection.End
	}
	return nil
}

// maskRuneRanges replaces each non-newline rune inside ranges with mask while
// preserving physical line separators. It returns the replacement edits and
// whether any rune actually changed.
func maskRuneRanges(characters []rune, ranges []text.Range, mask rune) ([]text.Replacement, bool, error) {
	if err := ValidateRedactRanges(ranges, len(characters)); err != nil {
		return nil, false, err
	}
	edits := make([]text.Replacement, 0, len(ranges))
	changed := false
	for _, selection := range ranges {
		if selection.Start == selection.End {
			continue
		}
		replacement := make([]rune, selection.End-selection.Start)
		for offset, character := range characters[selection.Start:selection.End] {
			replacement[offset] = mask
			if character == '\r' || character == '\n' {
				replacement[offset] = character
			} else if character != mask {
				changed = true
			}
		}
		edits = append(edits, text.Replacement{Range: selection, Text: string(replacement)})
	}
	return edits, changed, nil
}

// MaskTextRanges returns a copy of value with ranges masked by mask, leaving
// line separators intact. Ranges are rune offsets.
func MaskTextRanges(value string, ranges []text.Range, mask rune) (string, bool, error) {
	characters := []rune(value)
	edits, changed, err := maskRuneRanges(characters, ranges, mask)
	if err != nil {
		return "", false, err
	}
	if !changed {
		return value, false, nil
	}
	for _, edit := range edits {
		replacement := []rune(edit.Text)
		copy(characters[edit.Range.Start:edit.Range.End], replacement)
	}
	return string(characters), true, nil
}

func (doc *Document) RedactRanges(ranges []text.Range, bullet bool) (bool, error) {
	characters := []rune(doc.Editor.String())
	edits, changed, err := maskRuneRanges(characters, ranges, doc.RedactMaskRune(bullet))
	if err != nil {
		return false, err
	}
	if !changed {
		return false, nil
	}
	if err := doc.Editor.ReplaceRanges(edits); err != nil {
		return false, err
	}
	return true, nil
}
