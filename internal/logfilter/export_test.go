package logfilter

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestFilterRejectsOversizeLineBeforeMaterializingIt(t *testing.T) {
	_, err := FilterReader(context.Background(), strings.NewReader("ERROR "+strings.Repeat("x", MaxLineBytes)), Options{Pattern: "ERROR"})
	if !errors.Is(err, ErrLineTooLarge) {
		t.Fatalf("oversize line error = %v", err)
	}
}

func TestExportLinesUsesCompleteRangesAndByteBudget(t *testing.T) {
	line := "ERROR " + strings.Repeat("汉", 2000) + " END"
	result, err := FilterString(context.Background(), line+"\r\n", Options{Pattern: "ERROR"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ExportLines(context.Background(), strings.NewReader(line+"\r\n"), result.Matches)
	if err != nil || got != line {
		t.Fatalf("export: %d bytes, error %v", len(got), err)
	}
	matches := make([]Match, 17)
	for i := range matches {
		matches[i] = Match{Offset: 0, End: MaxLineBytes}
	}
	if _, err := ExportLines(context.Background(), strings.NewReader(""), matches); err == nil {
		t.Fatal("export accepted more than the total byte budget")
	}
	if _, err := ExportLines(context.Background(), strings.NewReader("short"), []Match{{End: 20}}); err == nil {
		t.Fatal("export accepted a partial source record")
	}
}
