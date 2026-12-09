package csvtable

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

const (
	// MaxVirtualFilterScanLines caps how many lines a synchronous filter pass scans on huge streams.
	MaxVirtualFilterScanLines = 100_000
	// MaxVirtualFilterMatches caps stored matching line numbers in virtual filter mode.
	MaxVirtualFilterMatches = 20_000
	// MaxVirtualSortRows caps in-memory sort keys for streaming virtual tables.
	MaxVirtualSortRows = 50_000
	// MaxVirtualExportRows caps one-click JSON/Markdown/SQL export on huge streaming tables.
	MaxVirtualExportRows  = 5_000
	MaxVirtualRecordBytes = 1 << 20
	MaxExportBytes        = 16 << 20
)

var ErrTableByteLimit = errors.New("table data exceeds the 16 MiB byte limit")

// LineWindowFunc returns complete physical lines and the current total. The
// budget counts the bytes read plus one byte per record, including empty ones.
type LineWindowFunc func(firstLine, count, budget int) (lines []string, totalLines int, err error)

// VirtualRow represents one materialized row inside the active viewport window.
type VirtualRow struct {
	RowIndex   int
	SourceLine int
	Cells      []string
}

// VirtualTable streams CSV/TSV or NDJSON rows on demand in O(viewport) memory.
type VirtualTable struct {
	Headers       []string
	Delimiter     rune
	IsNDJSON      bool
	FilterPartial bool

	window              LineWindowFunc
	firstDataLine       int
	rawTotalLines       int
	effectiveTotalLines int

	filter        string
	filterErr     error
	filteredLines []int

	sortCol     int
	sortAsc     bool
	sortedLines []int

	winStart  int
	winCount  int
	winTotal  int
	winFilter string
	winSortC  int
	winSortA  bool
	winRows   []VirtualRow
	winErr    error
}

// NewStringLineSource builds a compact checkpointed line reader over an in-memory string
// (used for 16-64 MiB Lightweight buffers without splitting all lines into slices).
func NewStringLineSource(src string) LineWindowFunc {
	const stride = 256
	checkpoints := []int{0}
	lineCount := 1
	pos := 0
	for {
		nl := strings.IndexByte(src[pos:], '\n')
		if nl < 0 {
			break
		}
		pos += nl + 1
		lineCount++
		if (lineCount-1)%stride == 0 {
			checkpoints = append(checkpoints, pos)
		}
	}
	return func(firstLine, count, budget int) ([]string, int, error) {
		if count <= 0 || firstLine > lineCount {
			return nil, lineCount, nil
		}
		if firstLine < 1 {
			firstLine = 1
		}
		cpIdx := (firstLine - 1) / stride
		if cpIdx >= len(checkpoints) {
			cpIdx = len(checkpoints) - 1
		}
		curLine := cpIdx*stride + 1
		off := checkpoints[cpIdx]
		for curLine < firstLine && off <= len(src) {
			nl := strings.IndexByte(src[off:], '\n')
			if nl < 0 {
				return nil, lineCount, nil
			}
			off += nl + 1
			curLine++
		}
		endLine := min(lineCount, firstLine+count-1)
		out := make([]string, 0, endLine-firstLine+1)
		for l := firstLine; l <= endLine; l++ {
			if off > len(src) {
				break
			}
			var seg string
			if nl := strings.IndexByte(src[off:], '\n'); nl >= 0 {
				seg = src[off : off+nl]
				off += nl + 1
			} else {
				seg = src[off:]
				off = len(src) + 1
			}
			seg = strings.TrimSuffix(seg, "\r")
			if len(seg) > MaxVirtualRecordBytes {
				return out, lineCount, fmt.Errorf("line %d exceeds the 1 MiB table record limit", l)
			}
			if len(seg)+1 > budget {
				return out, lineCount, ErrTableByteLimit
			}
			out = append(out, seg)
			budget -= len(seg) + 1
		}
		return out, lineCount, nil
	}
}

// LooksLikeNDJSONLines reports whether initial lines look like JSON Lines / NDJSON objects.
func LooksLikeNDJSONLines(lines []string) bool {
	checked := 0
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if len(line) < 2 || line[0] != '{' || line[len(line)-1] != '}' || !json.Valid([]byte(line)) {
			return false
		}
		checked++
		if checked >= 3 {
			return true
		}
	}
	return checked >= 2
}

// NewVirtualTable inspects only the initial header/schema window of window and prepares
// O(viewport) row streaming for arbitrarily large CSV/TSV/NDJSON datasets.
func NewVirtualTable(window LineWindowFunc, hintDelimiter rune, forceNDJSON bool) (*VirtualTable, error) {
	sample, totalLines, err := window(1, 256, MaxExportBytes)
	if err != nil && len(sample) == 0 {
		return nil, err
	}
	vt := &VirtualTable{
		window:    window,
		Delimiter: hintDelimiter,
		sortCol:   -1,
		sortAsc:   true,
		winStart:  -1,
		winSortC:  -2,
	}
	isNDJSON := forceNDJSON || LooksLikeNDJSONLines(sample)
	if isNDJSON {
		inferSample := sample
		if err == nil && totalLines > len(sample) && DefaultNDJSONInferLines > len(sample) {
			if more, tot, _ := window(1, DefaultNDJSONInferLines, MaxExportBytes); len(more) > len(sample) {
				inferSample = more
				totalLines = tot
			}
		}
		headers := inferNDJSONHeaders(inferSample)
		if len(headers) > 0 {
			vt.IsNDJSON = true
			vt.Headers = headers
			vt.Delimiter = ','
			vt.firstDataLine = 1
			vt.syncTotalLines(totalLines)
			return vt, nil
		}
		if forceNDJSON && (len(sample) > 0 || err != nil) {
			return nil, errors.New("no JSON objects found in the NDJSON sample")
		}
	}

	headerLine := 0
	headerText := ""
	for i, raw := range sample {
		if strings.TrimSpace(raw) != "" {
			headerLine = i + 1
			headerText = raw
			break
		}
	}
	if headerLine == 0 {
		if err != nil {
			return nil, err
		}
		return vt, nil
	}
	if vt.Delimiter == 0 {
		vt.Delimiter = DetectDelimiter(headerText)
	}
	headers, err := ParseCSVLine(headerText, vt.Delimiter)
	if err != nil {
		return nil, err
	}
	vt.Headers = headers
	vt.firstDataLine = headerLine + 1
	vt.syncTotalLines(totalLines)
	return vt, nil
}

func inferNDJSONHeaders(lines []string) []string {
	colSet := make(map[string]int)
	var headers []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil || obj == nil {
			continue
		}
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
	return headers
}

// ParseCSVLine parses a single logical CSV/TSV record using delimiter.
func ParseCSVLine(line string, delimiter rune) ([]string, error) {
	if delimiter == 0 {
		delimiter = ','
	}
	r := csv.NewReader(strings.NewReader(line))
	r.Comma = delimiter
	r.FieldsPerRecord = -1
	rec, err := r.Read()
	if errors.Is(err, io.EOF) {
		return nil, nil
	}
	return rec, err
}

// ParseNDJSONLine extracts fields from a single JSON object line aligned to headers.
func ParseNDJSONLine(line string, headers []string) ([]string, error) {
	cells := make([]string, len(headers))
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return cells, nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("expected a JSON object")
	}
	for i, h := range headers {
		if v, ok := obj[h]; ok && v != nil {
			cells[i] = formatNDJSONCell(v)
		}
	}
	return cells, nil
}

func (vt *VirtualTable) syncTotalLines(totalLines int) {
	if totalLines == vt.rawTotalLines {
		return
	}
	vt.rawTotalLines = totalLines
	eff := totalLines
	if eff >= vt.firstDataLine {
		if tail, _, err := vt.window(eff, 1, MaxExportBytes); err == nil && len(tail) == 1 && strings.TrimSpace(tail[0]) == "" {
			eff--
		}
	}
	vt.effectiveTotalLines = max(0, eff)
	vt.winStart = -1
}

// RefreshTotal polls the underlying line source for updated progressive line counts.
func (vt *VirtualTable) RefreshTotal() {
	if vt == nil || vt.window == nil {
		return
	}
	if _, total, err := vt.window(1, 0, 0); err == nil {
		vt.syncTotalLines(total)
	}
}

// TotalRows returns the total unfiltered data rows currently indexed.
func (vt *VirtualTable) TotalRows() int {
	if vt == nil || len(vt.Headers) == 0 || vt.effectiveTotalLines < vt.firstDataLine {
		return 0
	}
	return vt.effectiveTotalLines - vt.firstDataLine + 1
}

// ActiveRows returns the number of rows in the current view (filtered or full).
func (vt *VirtualTable) ActiveRows() int {
	if vt == nil {
		return 0
	}
	if vt.sortedLines != nil {
		return len(vt.sortedLines)
	}
	if vt.filter != "" {
		return len(vt.filteredLines)
	}
	return vt.TotalRows()
}

// SetFilter applies a case-insensitive substring filter over the virtual stream.
func (vt *VirtualTable) SetFilter(query string) {
	if vt == nil {
		return
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == vt.filter {
		return
	}
	vt.filter = q
	vt.FilterPartial = false
	vt.filterErr = nil
	vt.filteredLines = nil
	vt.sortedLines = nil
	vt.winStart = -1

	if q == "" {
		if vt.sortCol >= 0 {
			_ = vt.applySortIfBounded()
		}
		return
	}

	const batch = 2048
	total := vt.TotalRows()
	limit := min(total, MaxVirtualFilterScanLines)
	if total > MaxVirtualFilterScanLines {
		vt.FilterPartial = true
	}
	scanned := 0
	for scanned < limit && len(vt.filteredLines) < MaxVirtualFilterMatches {
		take := min(batch, limit-scanned)
		startLine := vt.firstDataLine + scanned
		lines, _, err := vt.window(startLine, take, MaxExportBytes)
		for i, line := range lines {
			if strings.Contains(strings.ToLower(line), q) {
				vt.filteredLines = append(vt.filteredLines, startLine+i)
				if len(vt.filteredLines) >= MaxVirtualFilterMatches {
					if scanned+i+1 < total {
						vt.FilterPartial = true
					}
					break
				}
			}
		}
		scanned += len(lines)
		if err != nil && !errors.Is(err, ErrTableByteLimit) {
			vt.FilterPartial = true
			vt.filterErr = err
			break
		}
		if len(lines) == 0 {
			vt.FilterPartial = true
			vt.filterErr = io.ErrUnexpectedEOF
			break
		}
	}
	if vt.sortCol >= 0 {
		_ = vt.applySortIfBounded()
	}
}

// SetSort sorts the active virtual view if its row count is within MaxVirtualSortRows.
// Returns false when the active view exceeds MaxVirtualSortRows so callers can notify the user.
func (vt *VirtualTable) SetSort(col int, asc bool) bool {
	if vt == nil || col < 0 || col >= len(vt.Headers) {
		vt.sortCol, vt.sortAsc = -1, true
		vt.sortedLines = nil
		vt.winStart = -1
		return true
	}
	vt.sortCol, vt.sortAsc = col, asc
	vt.winStart = -1
	return vt.applySortIfBounded()
}

func (vt *VirtualTable) applySortIfBounded() bool {
	vt.sortedLines = nil
	total := vt.ActiveRows()
	if total > MaxVirtualSortRows {
		return false
	}
	rows, err := vt.readRows(0, total)
	if err != nil {
		return false
	}
	type sortEntry struct {
		line int
		val  string
		num  float64
		isN  bool
	}
	entries := make([]sortEntry, 0, len(rows))
	for _, row := range rows {
		val := ""
		if vt.sortCol < len(row.Cells) {
			val = row.Cells[vt.sortCol]
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		entries = append(entries, sortEntry{line: row.SourceLine, val: val, num: f, isN: err == nil})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if !vt.sortAsc {
			a, b = b, a
		}
		if a.isN && b.isN {
			return a.num < b.num
		}
		al, bl := strings.ToLower(a.val), strings.ToLower(b.val)
		if al != bl {
			return al < bl
		}
		return a.val < b.val
	})
	vt.sortedLines = make([]int, 0, len(entries))
	for _, e := range entries {
		vt.sortedLines = append(vt.sortedLines, e.line)
	}
	return true
}

func (vt *VirtualTable) lineAt(activePos int) int {
	if vt.sortedLines != nil {
		return vt.sortedLines[activePos]
	}
	if vt.filter != "" {
		return vt.filteredLines[activePos]
	}
	return vt.firstDataLine + activePos
}

func (vt *VirtualTable) readRows(startRow, count int) ([]VirtualRow, error) {
	// Bound complete source bytes and parsed field storage across every batch.
	remaining := MaxExportBytes
	rows := make([]VirtualRow, 0, min(count, 400))
	for len(rows) < count {
		pos := startRow + len(rows)
		first := vt.lineAt(pos)
		take := 1
		for take < min(400, count-len(rows)) && vt.lineAt(pos+take) == first+take {
			take++
		}
		lines, _, err := vt.window(first, take, remaining)
		for i, raw := range lines {
			line := first + i
			// ParseCSVLine can produce at most one cell per delimiter plus one.
			fields := strings.Count(raw, string(vt.Delimiter)) + 1
			if vt.IsNDJSON {
				fields = len(vt.Headers)
			}
			cost := len(raw) + 1 + 16*fields
			if cost > remaining {
				return rows, ErrTableByteLimit
			}
			remaining -= cost
			var cells []string
			var parseErr error
			if vt.IsNDJSON {
				cells, parseErr = ParseNDJSONLine(raw, vt.Headers)
			} else {
				cells, parseErr = ParseCSVLine(raw, vt.Delimiter)
			}
			if parseErr != nil {
				return rows, fmt.Errorf("line %d: %w", line, parseErr)
			}
			rows = append(rows, VirtualRow{RowIndex: line - vt.firstDataLine, SourceLine: line, Cells: cells})
		}
		if err != nil {
			return rows, err
		}
		if len(lines) == 0 {
			return rows, io.ErrUnexpectedEOF
		}
	}
	return rows, nil
}

// Window returns up to count materialized rows starting at 0-based active position startRow.
func (vt *VirtualTable) Window(startRow, count int) ([]VirtualRow, error) {
	if vt == nil || count <= 0 {
		return nil, nil
	}
	startRow = max(0, startRow)
	count = min(count, vt.ActiveRows()-startRow)
	if count <= 0 {
		return nil, nil
	}
	if vt.winStart == startRow && vt.winCount == count && vt.winTotal == vt.rawTotalLines &&
		vt.winFilter == vt.filter && vt.winSortC == vt.sortCol && vt.winSortA == vt.sortAsc {
		return vt.winRows, vt.winErr
	}

	rows, err := vt.readRows(startRow, count)
	vt.winStart = startRow
	vt.winCount = count
	vt.winTotal = vt.rawTotalLines
	vt.winFilter = vt.filter
	vt.winSortC = vt.sortCol
	vt.winSortA = vt.sortAsc
	vt.winRows, vt.winErr = rows, err
	return rows, err
}

// RowAt fetches a single active row, reusing the viewport when it holds the complete row.
func (vt *VirtualTable) RowAt(activePos int) (VirtualRow, bool) {
	if vt == nil || activePos < 0 || activePos >= vt.ActiveRows() {
		return VirtualRow{}, false
	}
	if vt.winStart >= 0 && activePos >= vt.winStart && activePos < vt.winStart+len(vt.winRows) {
		return vt.winRows[activePos-vt.winStart], true
	}
	rows, err := vt.readRows(activePos, 1)
	if err != nil || len(rows) == 0 {
		return VirtualRow{}, false
	}
	return rows[0], true
}

// ExportSampleTable materializes a prefix of the active rows within the row and byte limits.
func (vt *VirtualTable) ExportSampleTable(maxRows int) (*Table, bool, error) {
	if vt == nil || len(vt.Headers) == 0 {
		return &Table{}, false, nil
	}
	if vt.filterErr != nil {
		return nil, false, vt.filterErr
	}
	if maxRows <= 0 {
		maxRows = MaxVirtualExportRows
	}
	active := vt.ActiveRows()
	rows, err := vt.readRows(0, min(active, maxRows))
	if err != nil && (!errors.Is(err, ErrTableByteLimit) || len(rows) == 0) {
		return nil, false, err
	}
	data := make([][]string, len(rows))
	for i, r := range rows {
		data[i] = r.Cells
	}
	return &Table{
		Headers:    vt.Headers,
		Rows:       data,
		Delimiter:  vt.Delimiter,
		LineEnding: "\n",
	}, len(rows) < active || vt.FilterPartial, nil
}
