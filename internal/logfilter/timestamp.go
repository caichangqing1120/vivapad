package logfilter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
)

// JSONField is one sorted key/value field extracted from a JSON log line.
type JSONField struct {
	Key   string
	Value string
}

var (
	reISO8601   = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d{1,9})?(?:Z|[+-]\d{2}:?\d{2})?`)
	reSlashDate = regexp.MustCompile(`\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}(?:[.,]\d{1,9})?`)
	reTimeOnly  = regexp.MustCompile(`\b\d{2}:\d{2}:\d{2}(?:[.,]\d{1,9})?\b`)
)

// ExtractTimestamp parses the first recognizable timestamp in a log line.
func ExtractTimestamp(line string) (time.Time, bool) {
	if m := reISO8601.FindString(line); m != "" {
		norm := strings.ReplaceAll(m, ",", ".")
		for _, layout := range []string{
			time.RFC3339Nano,
			"2006-01-02T15:04:05.999999999",
			"2006-01-02 15:04:05.999999999",
			"2006-01-02T15:04:05",
			"2006-01-02 15:04:05",
			"2006-01-02 15:04:05Z0700",
			"2006-01-02T15:04:05Z0700",
		} {
			if ts, err := time.Parse(layout, norm); err == nil {
				return ts, true
			}
		}
	}
	if m := reSlashDate.FindString(line); m != "" {
		norm := strings.ReplaceAll(m, ",", ".")
		for _, layout := range []string{"2006/01/02 15:04:05.999999999", "2006/01/02 15:04:05"} {
			if ts, err := time.Parse(layout, norm); err == nil {
				return ts, true
			}
		}
	}
	if m := reTimeOnly.FindString(line); m != "" {
		norm := strings.ReplaceAll(m, ",", ".")
		for _, layout := range []string{"15:04:05.999999999", "15:04:05"} {
			if ts, err := time.Parse(layout, norm); err == nil {
				return ts, true
			}
		}
	}
	return time.Time{}, false
}

// SelectionTimestampDelta returns the duration between timestamps on the first
// and last non-empty lines of a multi-line selection.
func SelectionTimestampDelta(selection string) (time.Duration, bool) {
	normalized := strings.ReplaceAll(selection, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) < 2 {
		return 0, false
	}
	firstLine, lastLine := "", ""
	firstIdx, lastIdx := -1, -1
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			firstLine = l
			firstIdx = i
			break
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			lastLine = lines[i]
			lastIdx = i
			break
		}
	}
	if firstIdx < 0 || lastIdx <= firstIdx {
		return 0, false
	}
	t1, ok1 := ExtractTimestamp(firstLine)
	t2, ok2 := ExtractTimestamp(lastLine)
	if !ok1 || !ok2 {
		return 0, false
	}
	return t2.Sub(t1), true
}

// FormatDelta formats a log time delta concisely (e.g. +1.428s, +350ms, +2m15s).
func FormatDelta(d time.Duration) string {
	sign := "+"
	if d < 0 {
		sign = "-"
		d = -d
	}
	if d < time.Second {
		return fmt.Sprintf("%s%dms", sign, d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%s%.3fs", sign, d.Seconds())
	}
	return sign + d.Round(time.Millisecond).String()
}

func parseJSONObject(line string) (map[string]any, string, bool) {
	trimmed := strings.TrimSpace(line)
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end <= start {
		return nil, "", false
	}
	candidate := trimmed[start : end+1]
	dec := json.NewDecoder(strings.NewReader(candidate))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil || len(obj) == 0 {
		return nil, "", false
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, "", false
	}
	return obj, candidate, true
}

// ExtractJSONObject returns the compact JSON object embedded in a log line, if any.
func ExtractJSONObject(line string) (string, bool) {
	_, candidate, ok := parseJSONObject(line)
	if !ok {
		return "", false
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(candidate)); err != nil {
		return "", false
	}
	return buf.String(), true
}

// ParseJSONLine extracts structured fields and pretty JSON if line contains a JSON object.
func ParseJSONLine(line string) ([]JSONField, string, bool) {
	obj, candidate, ok := parseJSONObject(line)
	if !ok {
		return nil, "", false
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fields := make([]JSONField, 0, len(keys))
	for _, k := range keys {
		val := fmt.Sprintf("%v", obj[k])
		fields = append(fields, JSONField{Key: k, Value: val})
	}
	pretty, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return fields, candidate, true
	}
	return fields, string(pretty), true
}
