package logfilter

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const TimelineSampleStride int64 = 256 << 10 // 256 KiB sparse sampling stride for large logs

// TimelineBucket stores per-severity density counts and byte/time bounds for one histogram bar.
type TimelineBucket struct {
	StartOffset int64
	EndOffset   int64
	StartLine   int
	StartTime   time.Time
	EndTime     time.Time
	HasTime     bool
	Error       int
	Warn        int
	Info        int
	Debug       int
	Other       int
}

// Total returns total sampled lines inside the bucket.
func (b TimelineBucket) Total() int {
	return b.Error + b.Warn + b.Info + b.Debug + b.Other
}

// Timeline holds a sparse or dense density histogram for a log document.
type Timeline struct {
	Buckets    []TimelineBucket
	MaxCount   int
	MinTime    time.Time
	MaxTime    time.Time
	HasTime    bool
	Sampled    bool
	TotalBytes int64
	FormatName string
}

// DetectLogFormat identifies common server log formats (logback, nginx, syslog, k8s/zap JSON, ISO8601).
func DetectLogFormat(sample string) string {
	lines := strings.Split(sample, "\n")
	if len(lines) > 20 {
		lines = lines[:20]
	}
	var jsonCount, nginxCount, syslogCount, logbackCount, isoCount int
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}") {
			if strings.Contains(line, `"ts"`) || strings.Contains(line, `"time"`) || strings.Contains(line, `"timestamp"`) || strings.Contains(line, `"level"`) {
				jsonCount++
				continue
			}
		}
		if strings.Contains(line, "] \"") && (strings.Contains(line, "HTTP/1.") || strings.Contains(line, "HTTP/2")) {
			nginxCount++
			continue
		}
		if _, ok := parseNginxTimestamp(line); ok {
			nginxCount++
			continue
		}
		if _, ok := parseSyslogTimestamp(line); ok {
			syslogCount++
			continue
		}
		if len(line) >= 23 && line[10] == ' ' && line[19] == ',' {
			logbackCount++
			continue
		}
		if _, ok := ExtractTimestamp(line); ok {
			isoCount++
		}
	}
	switch {
	case jsonCount >= 1 && jsonCount >= isoCount:
		return "JSON (k8s/zap/logrus)"
	case nginxCount >= 1:
		return "Nginx Access"
	case logbackCount >= 1:
		return "Logback / Log4j"
	case syslogCount >= 1:
		return "Syslog"
	case isoCount >= 1:
		return "ISO-8601 Log"
	default:
		return "Plain Log"
	}
}

// ExtractTimestampExtended extends ExtractTimestamp with nginx access, syslog,
// comma-millisecond logback, and JSON structured log timestamps.
func ExtractTimestampExtended(line string) (time.Time, bool) {
	if ts, ok := ExtractTimestamp(line); ok {
		return ts, true
	}
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		if ts, ok := parseJSONLogTimestamp(trimmed); ok {
			return ts, true
		}
	}
	if ts, ok := parseNginxTimestamp(trimmed); ok {
		return ts, true
	}
	if ts, ok := parseSyslogTimestamp(trimmed); ok {
		return ts, true
	}
	return time.Time{}, false
}

func parseNginxTimestamp(line string) (time.Time, bool) {
	lb := strings.IndexByte(line, '[')
	if lb < 0 {
		return time.Time{}, false
	}
	rb := strings.IndexByte(line[lb+1:], ']')
	if rb < 18 || rb > 32 {
		return time.Time{}, false
	}
	raw := line[lb+1 : lb+1+rb]
	if ts, err := time.Parse("02/Jan/2006:15:04:05 -0700", raw); err == nil {
		return ts, true
	}
	if ts, err := time.Parse("02/Jan/2006:15:04:05", raw); err == nil {
		return ts.UTC(), true
	}
	return time.Time{}, false
}

func parseSyslogTimestamp(line string) (time.Time, bool) {
	if len(line) < 15 {
		return time.Time{}, false
	}
	prefix := line[:15]
	if ts, err := time.Parse(time.Stamp, prefix); err == nil {
		now := time.Now().UTC()
		return ts.AddDate(now.Year(), 0, 0), true
	}
	return time.Time{}, false
}

func parseJSONLogTimestamp(line string) (time.Time, bool) {
	var obj map[string]any
	if json.Unmarshal([]byte(line), &obj) != nil {
		return time.Time{}, false
	}
	for _, key := range []string{"ts", "time", "timestamp", "@timestamp", "datetime"} {
		v, ok := obj[key]
		if !ok {
			continue
		}
		switch tv := v.(type) {
		case string:
			if ts, ok := ExtractTimestamp(tv); ok {
				return ts, true
			}
		case float64:
			if tv > 1e12 {
				sec := int64(tv / 1000)
				nsec := int64((tv - float64(sec*1000)) * 1e6)
				return time.Unix(sec, nsec).UTC(), true
			}
			if tv > 1e9 {
				sec := int64(tv)
				nsec := int64((tv - float64(sec)) * 1e9)
				return time.Unix(sec, nsec).UTC(), true
			}
		}
	}
	return time.Time{}, false
}

// BuildTimelineString builds a full-scan severity/timestamp density histogram for in-memory text.
func BuildTimelineString(content string, bucketCount int) Timeline {
	if bucketCount <= 0 {
		bucketCount = 48
	}
	if len(content) == 0 {
		return Timeline{Buckets: make([]TimelineBucket, bucketCount)}
	}
	tl := Timeline{
		Buckets:    make([]TimelineBucket, bucketCount),
		TotalBytes: int64(len(content)),
		FormatName: DetectLogFormat(content[:min(len(content), 4096)]),
	}
	for i := range tl.Buckets {
		tl.Buckets[i].StartOffset = int64(i) * int64(len(content)) / int64(bucketCount)
		tl.Buckets[i].EndOffset = int64(i+1) * int64(len(content)) / int64(bucketCount)
	}
	pos := 0
	lineNum := 1
	for pos < len(content) {
		nl := strings.IndexByte(content[pos:], '\n')
		var line string
		next := len(content)
		if nl >= 0 {
			line = content[pos : pos+nl]
			next = pos + nl + 1
		} else {
			line = content[pos:]
		}
		bi := int(int64(pos) * int64(bucketCount) / max(1, int64(len(content))))
		if bi >= bucketCount {
			bi = bucketCount - 1
		}
		b := &tl.Buckets[bi]
		if b.StartLine == 0 {
			b.StartLine = lineNum
		}
		recordLineInBucket(b, &tl, line)
		pos = next
		lineNum++
	}
	for _, b := range tl.Buckets {
		if b.Total() > tl.MaxCount {
			tl.MaxCount = b.Total()
		}
	}
	return tl
}

// BuildTimelineReaderAt samples every 256 KiB (or bucket stride) across giant files so
// even multi-GB logs produce a density histogram in milliseconds.
func BuildTimelineReaderAt(r io.ReaderAt, size int64, bucketCount int) Timeline {
	if bucketCount <= 0 {
		bucketCount = 48
	}
	if size <= 0 {
		return Timeline{Buckets: make([]TimelineBucket, bucketCount)}
	}
	tl := Timeline{
		Buckets:    make([]TimelineBucket, bucketCount),
		Sampled:    size > int64(bucketCount)*TimelineSampleStride,
		TotalBytes: size,
	}
	var head [4096]byte
	if hn, _ := r.ReadAt(head[:min(int64(len(head)), size)], 0); hn > 0 {
		tl.FormatName = DetectLogFormat(string(head[:hn]))
	}
	const sampleWindow = 16 << 10
	buf := make([]byte, sampleWindow)
	for i := 0; i < bucketCount; i++ {
		start := int64(i) * size / int64(bucketCount)
		end := int64(i+1) * size / int64(bucketCount)
		b := &tl.Buckets[i]
		b.StartOffset = start
		b.EndOffset = end
		want := int(min(int64(sampleWindow), max(1, end-start)))
		n, err := r.ReadAt(buf[:want], start)
		if err != nil && !errors.Is(err, io.EOF) {
			continue
		}
		chunk := buf[:n]
		if start > 0 {
			if nl := bytes.IndexByte(chunk, '\n'); nl >= 0 && nl+1 < len(chunk) {
				chunk = chunk[nl+1:]
			}
		}
		for _, raw := range bytes.Split(chunk, []byte{'\n'}) {
			if len(raw) == 0 {
				continue
			}
			recordLineInBucket(b, &tl, string(bytes.TrimSuffix(raw, []byte{'\r'})))
		}
		if b.Total() > tl.MaxCount {
			tl.MaxCount = b.Total()
		}
	}
	return tl
}

func recordLineInBucket(b *TimelineBucket, tl *Timeline, line string) {
	switch DetectLevel(line) {
	case LevelError:
		b.Error++
	case LevelWarn:
		b.Warn++
	case LevelInfo:
		b.Info++
	case LevelDebug:
		b.Debug++
	default:
		b.Other++
	}
	if ts, ok := ExtractTimestampExtended(line); ok {
		if !b.HasTime || ts.Before(b.StartTime) {
			b.StartTime = ts
		}
		if !b.HasTime || ts.After(b.EndTime) {
			b.EndTime = ts
		}
		b.HasTime = true
		if !tl.HasTime || ts.Before(tl.MinTime) {
			tl.MinTime = ts
		}
		if !tl.HasTime || ts.After(tl.MaxTime) {
			tl.MaxTime = ts
		}
		tl.HasTime = true
	}
}

// RuleSet is a named, shareable combination of include/exclude filters and highlight tokens.
type RuleSet struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Include     string   `json:"include,omitempty"`
	Exclude     string   `json:"exclude,omitempty"`
	Invert      bool     `json:"invert,omitempty"`
	Regex       bool     `json:"regex,omitempty"`
	MatchCase   bool     `json:"match_case,omitempty"`
	LevelMask   uint8    `json:"level_mask,omitempty"`
	Highlights  []string `json:"highlights,omitempty"`
}

// BuiltinRuleSets provides starter troubleshooting rule sets users can apply or share immediately.
func BuiltinRuleSets() []RuleSet {
	return []RuleSet{
		{
			Name:        "Errors & Panics",
			Description: "Focus on ERROR, FATAL, panic, exception, and HTTP 5xx lines.",
			Include:     `ERROR|FATAL|PANIC|Exception| 5\d\d `,
			Regex:       true,
			Highlights:  []string{"ERROR", "FATAL", "Exception"},
		},
		{
			Name:        "Hide Health Checks",
			Description: "Exclude noisy /health, /metrics, and heartbeat probes.",
			Exclude:     `/health|/ready|/metrics|heartbeat|kube-probe`,
			Regex:       true,
			Highlights:  []string{"WARN", "ERROR"},
		},
		{
			Name:        "Slow Requests",
			Description: "Spot timeouts, slow SQL, and high latency warnings.",
			Include:     `timeout|timed out|slow|deadline exceeded|WARN|ERROR`,
			Regex:       true,
			Highlights:  []string{"timeout", "slow", "ERROR"},
		},
	}
}

// LoadRuleSets reads saved custom rule sets from path.
func LoadRuleSets(path string) ([]RuleSet, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var sets []RuleSet
	if err := json.Unmarshal(raw, &sets); err != nil {
		return nil, err
	}
	return sets, nil
}

// SaveRuleSets writes rule sets atomically to path.
func SaveRuleSets(path string, sets []RuleSet) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(sets, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

// ExportRuleSetJSON serializes a single RuleSet for dropping directly in chat groups.
func ExportRuleSetJSON(rs RuleSet) ([]byte, error) {
	data, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// ImportRuleSetJSON parses either a single RuleSet JSON object or a JSON array of RuleSets.
func ImportRuleSetJSON(raw []byte) ([]RuleSet, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty rule set JSON")
	}
	if trimmed[0] == '[' {
		var many []RuleSet
		if err := json.Unmarshal(trimmed, &many); err != nil {
			return nil, err
		}
		return many, nil
	}
	var one RuleSet
	if err := json.Unmarshal(trimmed, &one); err != nil {
		return nil, err
	}
	if strings.TrimSpace(one.Name) == "" {
		return nil, errors.New("rule set missing name")
	}
	return []RuleSet{one}, nil
}
