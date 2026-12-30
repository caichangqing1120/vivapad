package preferences

import "testing"

func FuzzMarkdownPreviewPreferenceValidation(f *testing.F) {
	f.Add("edit", float32(0.5))
	f.Add("split", float32(0.2))
	f.Add("only", float32(0.8))
	f.Add("invalid", float32(1.5))
	f.Fuzz(func(t *testing.T, mode string, ratio float32) {
		state := Default()
		state.MarkdownPreviewMode = mode
		state.MarkdownPreviewRatio = ratio
		err := state.validate()
		validMode := mode == "" || mode == "edit" || mode == "split" || mode == "only"
		validRatio := ratio == 0 || ratio >= 0.2 && ratio <= 0.8
		if validMode && validRatio && err != nil {
			t.Fatalf("valid markdown preferences rejected: mode=%q ratio=%g err=%v", mode, ratio, err)
		}
		if !validMode && err == nil {
			t.Fatalf("invalid markdown mode accepted: %q", mode)
		}
		if validMode && !validRatio && err == nil {
			t.Fatalf("invalid markdown ratio accepted: %g", ratio)
		}
	})
}
