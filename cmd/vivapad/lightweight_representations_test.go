package main

import (
	"strings"
	"testing"
)

func TestLightweightPlainASCIIKeepsControlRepresentationsWhenNeeded(t *testing.T) {
	state := newModel()
	if !lightweightPlainASCII(strings.Repeat("log item 123\n", 32)) {
		t.Fatal("ordinary ASCII text should use the fast representation path")
	}
	for _, value := range []string{"row\x01tail", "row\x7ftail", "row\u200b", "row\u2028"} {
		if lightweightPlainASCII(value) {
			t.Fatalf("representation-bearing text was treated as plain: %q", value)
		}
	}
	if len(state.codeRepresentations()) == 0 {
		t.Fatal("test requires visible control representations in default settings")
	}
}

func TestLightweightPlainASCIIMatchesScalarReferenceAcrossWordBoundaries(t *testing.T) {
	scalar := func(value string) bool {
		for index := 0; index < len(value); index++ {
			character := value[index]
			if character >= 0x7f || character < ' ' && character != '\n' && character != '\r' && character != '\t' {
				return false
			}
		}
		return true
	}
	samples := []string{
		"", "a", "abc", "abcdefg", "abcdefgh", "abcdefghi",
		"\n\r\tabcdefgh", "abcdefg\x00", "abcdefgh\x7f", "abcdefgh\u00e9",
		"abcdefg\x1f", "abcdefgh ", " \n\r\t \n\r\t \n\r\t ",
		"abcdefghabcdefghabcdefghabcdefgh\x7f",
	}
	for _, sample := range samples {
		if got, want := lightweightPlainASCII(sample), scalar(sample); got != want {
			t.Fatalf("lightweightPlainASCII(%q) = %v, want %v", sample, got, want)
		}
	}
	for seed := byte(0); seed < 255; seed++ {
		for pad := 0; pad < 8; pad++ {
			value := strings.Repeat("A", pad) + string([]byte{seed}) + strings.Repeat("z", 8-pad)
			if got, want := lightweightPlainASCII(value), scalar(value); got != want {
				t.Fatalf("byte 0x%02x pad %d: got %v, want %v", seed, pad, got, want)
			}
		}
	}
}
