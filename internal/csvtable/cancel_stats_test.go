package csvtable

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCSVStatsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := StreamColumnStatsContext(ctx, strings.NewReader("a,b\n1,2\n"), ',')
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
