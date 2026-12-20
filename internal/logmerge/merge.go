package logmerge

import (
	"bufio"
	"compress/gzip"
	"container/heap"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vivapad/internal/logfilter"
)

// DefaultSourcePalette provides distinct readable tags/colors for merged log sources.
var DefaultSourcePalette = []string{
	"#4f46e5", "#0d9488", "#d97706", "#db2777", "#2563eb", "#059669", "#7c3aed", "#dc2626",
}

// Source describes one input log file (plain text or .gz compressed).
type Source struct {
	Label string
	Path  string
	Color string
}

// Entry represents a timestamped log record plus any attached continuation lines (stack traces).
type Entry struct {
	SourceIndex int
	SourceLabel string
	Timestamp   time.Time
	HasTime     bool
	Lines       []string
	seq         uint64
}

// Stats summarizes a completed multi-file time merge.
type Stats struct {
	Sources    []Source
	EntryCount int
	LineCount  int
	MinTime    time.Time
	MaxTime    time.Time
	HasTime    bool
	Truncated  bool
}

type sourceStream struct {
	index   int
	label   string
	closer  []io.Closer
	scanner *bufio.Scanner
	pending string
	hasPend bool
	eof     bool
	seq     uint64
}

func openSourceStream(idx int, src Source) (*sourceStream, error) {
	f, err := os.Open(src.Path)
	if err != nil {
		return nil, err
	}
	closers := []io.Closer{f}
	var reader io.Reader = f
	if strings.HasSuffix(strings.ToLower(src.Path), ".gz") {
		gz, gerr := gzip.NewReader(f)
		if gerr != nil {
			_ = f.Close()
			return nil, gerr
		}
		closers = append([]io.Closer{gz}, closers...)
		reader = gz
	}
	sc := bufio.NewScanner(reader)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	label := strings.TrimSpace(src.Label)
	if label == "" {
		label = filepath.Base(src.Path)
	}
	return &sourceStream{index: idx, label: label, closer: closers, scanner: sc}, nil
}

func (s *sourceStream) close() {
	for _, c := range s.closer {
		_ = c.Close()
	}
}

func (s *sourceStream) nextEntry() (Entry, bool, error) {
	if s.eof && !s.hasPend {
		return Entry{}, false, nil
	}
	var first string
	if s.hasPend {
		first = s.pending
		s.hasPend = false
	} else {
		if !s.scanner.Scan() {
			s.eof = true
			return Entry{}, false, s.scanner.Err()
		}
		first = s.scanner.Text()
	}
	ts, hasTime := logfilter.ExtractTimestampExtended(first)
	s.seq++
	entry := Entry{
		SourceIndex: s.index,
		SourceLabel: s.label,
		Timestamp:   ts,
		HasTime:     hasTime,
		Lines:       []string{first},
		seq:         s.seq,
	}
	// Attach subsequent untimestamped continuation lines (e.g. stack traces) to this entry.
	for s.scanner.Scan() {
		line := s.scanner.Text()
		if _, ok := logfilter.ExtractTimestampExtended(line); ok {
			s.pending = line
			s.hasPend = true
			return entry, true, nil
		}
		// Keep leading untimestamped lines separated only if current entry also had no timestamp
		// and we already hit a reasonable chunk cap.
		if len(entry.Lines) >= 200 {
			s.pending = line
			s.hasPend = true
			return entry, true, nil
		}
		entry.Lines = append(entry.Lines, line)
	}
	s.eof = true
	return entry, true, s.scanner.Err()
}

type heapItem struct {
	entry  Entry
	stream *sourceStream
}

type entryHeap []heapItem

func (h entryHeap) Len() int { return len(h) }
func (h entryHeap) Less(i, j int) bool {
	a, b := h[i].entry, h[j].entry
	if a.HasTime && b.HasTime {
		if !a.Timestamp.Equal(b.Timestamp) {
			return a.Timestamp.Before(b.Timestamp)
		}
	} else if a.HasTime != b.HasTime {
		// Emit untimestamped header lines first so logs stay readable.
		return !a.HasTime
	}
	if a.SourceIndex != b.SourceIndex {
		return a.SourceIndex < b.SourceIndex
	}
	return a.seq < b.seq
}
func (h entryHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *entryHeap) Push(x any)   { *h = append(*h, x.(heapItem)) }
func (h *entryHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

// MergeToWriter performs a streaming k-way min-heap merge across sources, tagging every line
// with `[label]` while keeping multi-line stack traces attached to their parent record.
// maxLines <= 0 means unlimited.
func MergeToWriter(ctx context.Context, sources []Source, w io.Writer, maxLines int) (Stats, error) {
	if len(sources) == 0 {
		return Stats{}, fmt.Errorf("at least one log source is required")
	}
	norm := make([]Source, len(sources))
	streams := make([]*sourceStream, 0, len(sources))
	defer func() {
		for _, s := range streams {
			s.close()
		}
	}()
	maxLabel := 0
	for i, src := range sources {
		if src.Label == "" {
			src.Label = trimLogExt(filepath.Base(src.Path))
		}
		if src.Color == "" {
			src.Color = DefaultSourcePalette[i%len(DefaultSourcePalette)]
		}
		if len(src.Label) > maxLabel {
			maxLabel = len(src.Label)
		}
		norm[i] = src
		st, err := openSourceStream(i, src)
		if err != nil {
			return Stats{}, fmt.Errorf("open %s: %w", src.Path, err)
		}
		streams = append(streams, st)
	}
	if maxLabel > 20 {
		maxLabel = 20
	}

	h := &entryHeap{}
	heap.Init(h)
	for _, st := range streams {
		e, ok, err := st.nextEntry()
		if err != nil {
			return Stats{}, err
		}
		if ok {
			heap.Push(h, heapItem{entry: e, stream: st})
		}
	}

	bw := bufio.NewWriterSize(w, 128<<10)
	stats := Stats{Sources: norm}
	for h.Len() > 0 {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		top := heap.Pop(h).(heapItem)
		e := top.entry
		tag := formatTag(e.SourceLabel, maxLabel)
		for li, line := range e.Lines {
			if maxLines > 0 && stats.LineCount >= maxLines {
				stats.Truncated = true
				_ = bw.Flush()
				return stats, nil
			}
			prefix := "[" + tag + "] "
			if li > 0 {
				prefix = "[" + tag + "] │ "
			}
			if _, err := bw.WriteString(prefix); err != nil {
				return stats, err
			}
			if _, err := bw.WriteString(strings.TrimSuffix(line, "\r")); err != nil {
				return stats, err
			}
			if err := bw.WriteByte('\n'); err != nil {
				return stats, err
			}
			stats.LineCount++
		}
		stats.EntryCount++
		if e.HasTime {
			if !stats.HasTime || e.Timestamp.Before(stats.MinTime) {
				stats.MinTime = e.Timestamp
			}
			if !stats.HasTime || e.Timestamp.After(stats.MaxTime) {
				stats.MaxTime = e.Timestamp
			}
			stats.HasTime = true
		}
		next, ok, err := top.stream.nextEntry()
		if err != nil {
			return stats, err
		}
		if ok {
			heap.Push(h, heapItem{entry: next, stream: top.stream})
		}
	}
	if err := bw.Flush(); err != nil {
		return stats, err
	}
	return stats, nil
}

// MergeToTempFile merges sources into a 0600 file inside dir and returns its path and Stats.
func MergeToTempFile(ctx context.Context, sources []Source, dir string, maxLines int) (string, Stats, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", Stats{}, err
	}
	f, err := os.CreateTemp(dir, "merged-*.log")
	if err != nil {
		return "", Stats{}, err
	}
	outPath := f.Name()
	stats, merr := MergeToWriter(ctx, sources, f, maxLines)
	cerr := f.Close()
	if merr != nil {
		_ = os.Remove(outPath)
		return "", stats, merr
	}
	if cerr != nil {
		_ = os.Remove(outPath)
		return "", stats, cerr
	}
	return outPath, stats, nil
}

func trimLogExt(name string) string {
	lower := strings.ToLower(name)
	for _, suf := range []string{".log.gz", ".txt.gz", ".gz", ".log", ".txt"} {
		if strings.HasSuffix(lower, suf) && len(name) > len(suf) {
			return name[:len(name)-len(suf)]
		}
	}
	return name
}

func formatTag(label string, width int) string {
	if len(label) > width {
		return label[:width]
	}
	if len(label) < width {
		return label + strings.Repeat(" ", width-len(label))
	}
	return label
}
