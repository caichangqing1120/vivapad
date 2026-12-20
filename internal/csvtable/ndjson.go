package csvtable

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"math/bits"
	"sort"
	"strconv"
	"strings"
)

const (
	// DefaultNDJSONInferLines sets how many lines are inspected to infer NDJSON column headers.
	DefaultNDJSONInferLines = 1000
	hllPrecision            = 10
	hllRegisters            = 1 << hllPrecision // 1024 bytes per column — O(1) memory even on 10 GB CSV
)

// StreamColStat summarizes a single CSV column scanned in constant memory.
type StreamColStat struct {
	Header         string
	Count          int64
	NonEmpty       int64
	NullRate       float64
	ApproxDistinct uint64
	HasNumeric     bool
	NumericCount   int64
	Min            float64
	Max            float64
	Sum            float64
	Avg            float64
	MinText        string
	MaxText        string
}

type hllSketch struct {
	reg [hllRegisters]uint8
}

func (h *hllSketch) add(val string) {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte(val))
	x := hasher.Sum64()
	// SplitMix64 finalizer ensures uniform upper bits for short sequential ASCII keys.
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	idx := x >> (64 - hllPrecision)
	w := x << hllPrecision
	rho := uint8(bits.LeadingZeros64(w)) + 1
	if w == 0 {
		rho = 64 - hllPrecision + 1
	}
	if rho > h.reg[idx] {
		h.reg[idx] = rho
	}
}

func (h *hllSketch) count() uint64 {
	const alpha = 0.7213 / (1.0 + 1.079/float64(hllRegisters))
	sum := 0.0
	zeros := 0
	for _, r := range h.reg {
		sum += math.Ldexp(1.0, -int(r))
		if r == 0 {
			zeros++
		}
	}
	est := alpha * float64(hllRegisters) * float64(hllRegisters) / sum
	if est <= 2.5*float64(hllRegisters) && zeros > 0 {
		// Small-range linear counting correction gives near-exact cardinality.
		est = float64(hllRegisters) * math.Log(float64(hllRegisters)/float64(zeros))
	}
	return uint64(math.Round(est))
}

// StreamColumnStats computes per-column count, null rate, HyperLogLog approximate distinct count,
// and numeric/lexicographical min/max in streaming constant memory suitable for GB-scale CSVs.
func StreamColumnStats(r io.Reader, delim rune) ([]StreamColStat, error) {
	return StreamColumnStatsContext(context.Background(), r, delim)
}

// StreamColumnStatsContext checks cancellation on each record and each input read.
func StreamColumnStatsContext(ctx context.Context, r io.Reader, delim rune) ([]StreamColStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r = statsContextReader{ctx, r}
	if delim == 0 {
		delim = ','
	}
	cr := csv.NewReader(bufio.NewReaderSize(r, 128<<10))
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.ReuseRecord = true

	headerRow, err := cr.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, err
	}
	cols := len(headerRow)
	stats := make([]StreamColStat, cols)
	sketches := make([]hllSketch, cols)
	for i, h := range headerRow {
		name := strings.TrimSpace(h)
		if name == "" {
			name = fmt.Sprintf("col_%d", i+1)
		}
		stats[i].Header = name
	}

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rec, rerr := cr.Read()
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			var parseErr *csv.ParseError
			if !errors.As(rerr, &parseErr) {
				return nil, rerr
			}
			// Skip malformed rows gracefully on dirty production CSVs.
			continue
		}
		for i := 0; i < cols; i++ {
			st := &stats[i]
			st.Count++
			val := ""
			if i < len(rec) {
				val = strings.TrimSpace(rec[i])
			}
			if val == "" || strings.EqualFold(val, "null") || strings.EqualFold(val, "nan") {
				continue
			}
			st.NonEmpty++
			sketches[i].add(val)
			if st.MinText == "" || val < st.MinText {
				st.MinText = val
			}
			if st.MaxText == "" || val > st.MaxText {
				st.MaxText = val
			}
			if f, ferr := strconv.ParseFloat(val, 64); ferr == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				if !st.HasNumeric {
					st.Min, st.Max = f, f
					st.HasNumeric = true
				} else {
					if f < st.Min {
						st.Min = f
					}
					if f > st.Max {
						st.Max = f
					}
				}
				st.NumericCount++
				st.Sum += f
			}
		}
	}
	for i := range stats {
		st := &stats[i]
		if st.Count > 0 {
			st.NullRate = float64(st.Count-st.NonEmpty) / float64(st.Count)
		}
		st.ApproxDistinct = sketches[i].count()
		if st.NumericCount > 0 {
			st.Avg = st.Sum / float64(st.NumericCount)
		}
	}
	return stats, nil
}

// FormatStreamStatsMarkdown renders streaming column statistics as a readable aligned report.
func FormatStreamStatsMarkdown(stats []StreamColStat) string {
	var b strings.Builder
	b.WriteString("| Column | Rows | Non-Empty | Null % | ~Distinct (HLL) | Min | Max | Avg |\n")
	b.WriteString("| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, s := range stats {
		minS, maxS, avgS := s.MinText, s.MaxText, "-"
		if s.HasNumeric && s.NumericCount*2 >= s.NonEmpty {
			minS = strconv.FormatFloat(s.Min, 'g', 6, 64)
			maxS = strconv.FormatFloat(s.Max, 'g', 6, 64)
			avgS = strconv.FormatFloat(s.Avg, 'g', 6, 64)
		}
		if len(minS) > 24 {
			minS = minS[:23] + "…"
		}
		if len(maxS) > 24 {
			maxS = maxS[:23] + "…"
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %.1f%% | %d | %s | %s | %s |\n",
			s.Header, s.Count, s.NonEmpty, s.NullRate*100, s.ApproxDistinct, minS, maxS, avgS)
	}
	return b.String()
}

// LooksLikeNDJSON reports whether src begins with JSON object lines (NDJSON / JSON Lines).
func LooksLikeNDJSON(src string) bool {
	checked := 0
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "{") || !strings.HasSuffix(line, "}") || !json.Valid([]byte(line)) {
			return false
		}
		checked++
		if checked >= 3 {
			return true
		}
	}
	return checked >= 2
}

// ParseNDJSON parses NDJSON / JSON Lines text into a Table, inferring columns from
// up to DefaultNDJSONInferLines lines. maxRows <= 0 reads all lines.
func ParseNDJSON(src string, maxRows int) (*Table, bool) {
	return ParseNDJSONReader(strings.NewReader(src), DefaultNDJSONInferLines, maxRows)
}

// ParseNDJSONReader streams NDJSON objects from r into a Table with deterministic column order.
func ParseNDJSONReader(r io.Reader, inferLines, maxRows int) (*Table, bool) {
	if inferLines <= 0 {
		inferLines = DefaultNDJSONInferLines
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)

	var objects []map[string]json.RawMessage
	colSet := make(map[string]int)
	var headers []string
	truncated := false
	lineIdx := 0

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if maxRows > 0 && len(objects) >= maxRows {
			truncated = true
			break
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &obj); err != nil || obj == nil {
			continue
		}
		if lineIdx < inferLines {
			keys := make([]string, 0, len(obj))
			for k := range obj {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if _, exists := colSet[k]; !exists {
					colSet[k] = len(headers)
					headers = append(headers, k)
				}
			}
		}
		objects = append(objects, obj)
		lineIdx++
	}
	if err := sc.Err(); err != nil {
		truncated = true
	}
	if len(headers) == 0 || len(objects) == 0 {
		return nil, truncated
	}
	rows := make([][]string, len(objects))
	for i, obj := range objects {
		row := make([]string, len(headers))
		for c, h := range headers {
			raw, ok := obj[h]
			if !ok || len(raw) == 0 {
				continue
			}
			row[c] = formatNDJSONRawCell(raw)
		}
		rows[i] = row
	}
	return &Table{
		Headers:    headers,
		Rows:       rows,
		Delimiter:  ',',
		LineEnding: "\n",
	}, truncated
}

func formatNDJSONRawCell(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal([]byte(trimmed), &s); err == nil {
			return s
		}
	}
	return trimmed
}

func formatNDJSONCell(v any) string {
	switch tv := v.(type) {
	case string:
		return tv
	case float64:
		return strconv.FormatFloat(tv, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(tv)
	default:
		b, err := json.Marshal(tv)
		if err != nil {
			return fmt.Sprint(tv)
		}
		return string(b)
	}
}

type statsContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r statsContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
