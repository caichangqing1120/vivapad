package csvtable

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Stats summarizes the visible values of a single CSV column.
type Stats struct {
	Count        int
	NonEmpty     int
	Distinct     int
	NumericCount int
	Sum          float64
	Avg          float64
	Min          float64
	Max          float64
	HasNumeric   bool
}

// Table represents a parsed CSV/TSV dataset with headers and rows.
type Table struct {
	Headers    []string
	Rows       [][]string
	Delimiter  rune
	LineEnding string
}

// DetectDelimiter infers whether comma, tab, or semicolon separates columns.
func DetectDelimiter(src string) rune {
	firstLine := src
	if idx := strings.IndexAny(src, "\r\n"); idx >= 0 {
		firstLine = src[:idx]
	}
	tabs := strings.Count(firstLine, "\t")
	commas := strings.Count(firstLine, ",")
	semis := strings.Count(firstLine, ";")
	if tabs > commas && tabs > semis {
		return '\t'
	}
	if semis > commas && semis > tabs {
		return ';'
	}
	return ','
}

// Parse parses src using delimiter (auto-detected when delimiter == 0).
func Parse(src string, delimiter rune) (*Table, error) {
	if delimiter == 0 {
		delimiter = DetectDelimiter(src)
	}
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return &Table{Delimiter: delimiter}, nil
	}
	reader := csv.NewReader(strings.NewReader(src))
	reader.Comma = delimiter
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true

	var records [][]string
	maxCols := 0
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(rec) > maxCols {
			maxCols = len(rec)
		}
		records = append(records, rec)
	}
	if len(records) == 0 {
		return &Table{Delimiter: delimiter}, nil
	}
	headers := make([]string, maxCols)
	for i := 0; i < maxCols; i++ {
		if i < len(records[0]) && strings.TrimSpace(records[0][i]) != "" {
			headers[i] = records[0][i]
		} else {
			headers[i] = fmt.Sprintf("Col %d", i+1)
		}
	}
	rows := make([][]string, 0, max(0, len(records)-1))
	for _, rec := range records[1:] {
		row := make([]string, maxCols)
		copy(row, rec)
		rows = append(rows, row)
	}
	eol := "\n"
	if strings.Contains(src, "\r\n") {
		eol = "\r\n"
	}
	return &Table{Headers: headers, Rows: rows, Delimiter: delimiter, LineEnding: eol}, nil
}

// FilterRows returns all row indices matching query (case-insensitive substring).
func (t *Table) FilterRows(query string) []int {
	if t == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]int, 0, len(t.Rows))
	for idx, row := range t.Rows {
		if q == "" {
			out = append(out, idx)
			continue
		}
		for _, cell := range row {
			if strings.Contains(strings.ToLower(cell), q) {
				out = append(out, idx)
				break
			}
		}
	}
	return out
}

// SortRows sorts indices in-place by col (numeric-aware when both values are numeric).
func (t *Table) SortRows(indices []int, col int, asc bool) {
	if t == nil || col < 0 || col >= len(t.Headers) || len(indices) < 2 {
		return
	}
	sort.SliceStable(indices, func(i, j int) bool {
		a, b := t.cell(indices[i], col), t.cell(indices[j], col)
		cmp := compareCell(a, b)
		if !asc {
			cmp = -cmp
		}
		return cmp < 0
	})
}

func compareCell(a, b string) int {
	fa, errA := strconv.ParseFloat(strings.TrimSpace(a), 64)
	fb, errB := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if errA == nil && errB == nil {
		switch {
		case fa < fb:
			return -1
		case fa > fb:
			return 1
		default:
			return 0
		}
	}
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		return strings.Compare(la, lb)
	}
	return strings.Compare(a, b)
}

func (t *Table) cell(rowIdx, col int) string {
	if rowIdx < 0 || rowIdx >= len(t.Rows) {
		return ""
	}
	row := t.Rows[rowIdx]
	if col < 0 || col >= len(row) {
		return ""
	}
	return row[col]
}

// Cell returns the string value at (rowIdx, col) or "" if out of bounds.
func (t *Table) Cell(rowIdx, col int) string {
	return t.cell(rowIdx, col)
}

// SetCell updates the value at (rowIdx, col) in memory, expanding the row slice if needed.
func (t *Table) SetCell(rowIdx, col int, value string) bool {
	if t == nil || rowIdx < 0 || rowIdx >= len(t.Rows) || col < 0 || col >= len(t.Headers) {
		return false
	}
	if len(t.Rows[rowIdx]) < len(t.Headers) {
		grown := make([]string, len(t.Headers))
		copy(grown, t.Rows[rowIdx])
		t.Rows[rowIdx] = grown
	}
	if t.Rows[rowIdx][col] == value {
		return false
	}
	t.Rows[rowIdx][col] = value
	return true
}

// Serialize encodes headers and rows back to RFC-4180 CSV/TSV preserving the table delimiter and line endings.
func (t *Table) Serialize() (string, error) {
	if t == nil || len(t.Headers) == 0 {
		return "", nil
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	delim := t.Delimiter
	if delim == 0 {
		delim = ','
	}
	w.Comma = delim
	if t.LineEnding == "\r\n" {
		w.UseCRLF = true
	}
	if err := w.Write(t.Headers); err != nil {
		return "", err
	}
	for _, row := range t.Rows {
		norm := make([]string, len(t.Headers))
		copy(norm, row)
		if err := w.Write(norm); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return b.String(), nil
}

// ColumnStats computes aggregate metrics across the provided row indices for col.
func (t *Table) ColumnStats(indices []int, col int) Stats {
	if t == nil || col < 0 || col >= len(t.Headers) {
		return Stats{}
	}
	seen := make(map[string]struct{}, len(indices))
	var st Stats
	st.Count = len(indices)
	for _, r := range indices {
		val := strings.TrimSpace(t.cell(r, col))
		if val == "" {
			continue
		}
		st.NonEmpty++
		seen[val] = struct{}{}
		if num, err := strconv.ParseFloat(val, 64); err == nil {
			if !st.HasNumeric {
				st.Min, st.Max = num, num
				st.HasNumeric = true
			} else {
				if num < st.Min {
					st.Min = num
				}
				if num > st.Max {
					st.Max = num
				}
			}
			st.NumericCount++
			st.Sum += num
		}
	}
	st.Distinct = len(seen)
	if st.NumericCount > 0 {
		st.Avg = st.Sum / float64(st.NumericCount)
	}
	return st
}

// ExportJSON formats the filtered rows as an indented JSON array of objects.
func (t *Table) ExportJSON(indices []int) (string, error) {
	if t == nil || len(t.Headers) == 0 {
		return "[]\n", nil
	}
	// Account for indentation, escaped keys and values before growing the
	// complete JSON array. Repeated header names can dominate the output size.
	headerCost := 0
	for _, h := range t.Headers {
		headerCost += jsonStringBytes(h) + len("    : ,\n")
		if headerCost > MaxExportBytes {
			return "", ErrTableByteLimit
		}
	}
	size := len("[\n]\n")
	for _, r := range indices {
		size += headerCost + len("  {\n  },\n")
		if size > MaxExportBytes {
			return "", ErrTableByteLimit
		}
		for c := range t.Headers {
			size += jsonStringBytes(t.cell(r, c))
			if size > MaxExportBytes {
				return "", ErrTableByteLimit
			}
		}
	}

	items := make([]map[string]string, 0, len(indices))
	for _, r := range indices {
		obj := make(map[string]string, len(t.Headers))
		for c, h := range t.Headers {
			obj[h] = t.cell(r, c)
		}
		items = append(items, obj)
	}
	raw, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw) + "\n", nil
}

func jsonStringBytes(s string) int {
	size := 2
	for len(s) > 0 {
		r, width := utf8.DecodeRuneInString(s)
		switch {
		case r == '"' || r == '\\' || r == '\b' || r == '\f' || r == '\n' || r == '\r' || r == '\t':
			size += 2
		case r < ' ' || r == '<' || r == '>' || r == '&' || r == '\u2028' || r == '\u2029' || r == utf8.RuneError && width == 1:
			size += 6
		default:
			size += width
		}
		s = s[width:]
	}
	return size
}

// ExportMarkdown formats the filtered rows as a GitHub-flavored Markdown table.
func (t *Table) ExportMarkdown(indices []int) (string, error) {
	if t == nil || len(t.Headers) == 0 {
		return "", nil
	}
	const separator = " --- |"
	base := len("|\n")
	if len(t.Headers) > (MaxExportBytes-base)/len(separator) {
		return "", ErrTableByteLimit
	}
	var b strings.Builder
	writeRow := func(row []string) error {
		if b.Len()+base > MaxExportBytes {
			return ErrTableByteLimit
		}
		b.WriteByte('|')
		for c := range t.Headers {
			val := ""
			if c < len(row) {
				val = row[c]
			}
			if b.Len()+len(val)+strings.Count(val, "|")+len("  |\n") > MaxExportBytes {
				return ErrTableByteLimit
			}
			esc := strings.ReplaceAll(val, "|", `\|`)
			esc = strings.ReplaceAll(esc, "\n", " ")
			b.WriteByte(' ')
			b.WriteString(esc)
			b.WriteString(" |")
		}
		b.WriteByte('\n')
		return nil
	}
	if err := writeRow(t.Headers); err != nil {
		return "", err
	}
	if b.Len()+base+len(t.Headers)*len(separator) > MaxExportBytes {
		return "", ErrTableByteLimit
	}
	b.WriteByte('|')
	for range t.Headers {
		b.WriteString(separator)
	}
	b.WriteByte('\n')
	for _, r := range indices {
		var row []string
		if r >= 0 && r < len(t.Rows) {
			row = t.Rows[r]
		}
		if err := writeRow(row); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

// ExportSQL formats the filtered rows as SQL INSERT statements.
func (t *Table) ExportSQL(tableName string, indices []int) (string, error) {
	if t == nil || len(t.Headers) == 0 || len(indices) == 0 {
		return "", nil
	}
	safeTable := sanitizeSQLIdent(tableName)
	if safeTable == "" {
		safeTable = "data_table"
	}
	var prefix strings.Builder
	fmt.Fprintf(&prefix, "INSERT INTO %s (", safeTable)
	for i, h := range t.Headers {
		ident := sanitizeSQLIdent(h)
		if ident == "" {
			ident = fmt.Sprintf("col_%d", i+1)
		}
		if prefix.Len()+len(ident)+len(", ) VALUES (;\n") > MaxExportBytes {
			return "", ErrTableByteLimit
		}
		if i > 0 {
			prefix.WriteString(", ")
		}
		prefix.WriteString(ident)
	}
	prefix.WriteString(") VALUES (")
	const tail = ");\n"
	var b strings.Builder
	for _, r := range indices {
		if b.Len()+prefix.Len()+len(tail) > MaxExportBytes {
			return "", ErrTableByteLimit
		}
		b.WriteString(prefix.String())
		for c := range t.Headers {
			cell := t.cell(r, c)
			val := cell
			quoted := false
			size := len(cell)
			if cell == "" {
				val = "NULL"
				size = len(val)
			} else if trimmed := strings.TrimSpace(cell); isSQLNumber(trimmed) {
				val = trimmed
				size = len(val)
			} else {
				quoted = true
				size += strings.Count(cell, "'") + 2
			}
			if c > 0 {
				size += len(", ")
			}
			if b.Len()+size+len(tail) > MaxExportBytes {
				return "", ErrTableByteLimit
			}
			if c > 0 {
				b.WriteString(", ")
			}
			if quoted {
				b.WriteByte('\'')
				b.WriteString(strings.ReplaceAll(val, "'", "''"))
				b.WriteByte('\'')
			} else {
				b.WriteString(val)
			}
		}
		b.WriteString(tail)
	}
	return b.String(), nil
}

func isSQLNumber(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func sanitizeSQLIdent(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '-' {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// ExportDelimited serializes the selected row indices (or all rows if nil) into CSV/TSV.
func (t *Table) ExportDelimited(indices []int, delim rune) (string, error) {
	if t == nil {
		return "", nil
	}
	if delim == 0 {
		delim = t.Delimiter
	}
	if delim == 0 {
		delim = ','
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.Comma = delim
	w.UseCRLF = t.LineEnding == "\r\n"
	if err := w.Write(t.Headers); err != nil {
		return "", err
	}
	if indices == nil {
		for _, row := range t.Rows {
			if err := w.Write(row); err != nil {
				return "", err
			}
			w.Flush()
			if b.Len() > MaxExportBytes {
				return "", ErrTableByteLimit
			}
		}
	} else {
		for _, idx := range indices {
			if idx < 0 || idx >= len(t.Rows) {
				continue
			}
			if err := w.Write(t.Rows[idx]); err != nil {
				return "", err
			}
			w.Flush()
			if b.Len() > MaxExportBytes {
				return "", ErrTableByteLimit
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return b.String(), nil
}
