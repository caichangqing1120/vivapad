package pipeline

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"vivapad/internal/document"
	"vivapad/internal/texttools"
)

// RedactOptions configures the pipeline's `redact` stage. The stage stays off
// unless smart redaction is explicitly enabled with at least one rule.
type RedactOptions struct {
	Enabled bool
	Rules   document.RedactRules
}

const MaxOutputBytes = 16 << 20

// Result holds the transformed output and execution metrics of a text pipeline.
type Result struct {
	Output      string
	InputLines  int
	OutputLines int
	Stages      int
	Elapsed     time.Duration
}

// Execute runs a pipe-separated sequence of pure-Go stream transformation stages
// (e.g. `grep ERROR | jq .msg | uniq -c | sort -rn`) over src.
func Execute(src, spec string) (Result, error) {
	return ExecuteContextWithRedact(context.Background(), src, spec, RedactOptions{})
}

// ExecuteWithRedact runs a pipeline with smart-redaction configuration for the
// `redact` stage.
func ExecuteWithRedact(src, spec string, opts RedactOptions) (Result, error) {
	return ExecuteContextWithRedact(context.Background(), src, spec, opts)
}

// ExecuteContext runs pipeline stages with context cancellation and bounded output safety.
func ExecuteContext(ctx context.Context, src, spec string) (Result, error) {
	return ExecuteContextWithRedact(ctx, src, spec, RedactOptions{})
}

// ExecuteContextWithRedact runs pipeline stages with context cancellation,
// bounded output safety, and optional smart-redaction configuration.
func ExecuteContextWithRedact(ctx context.Context, src, spec string, redact RedactOptions) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	started := time.Now()
	normalized := strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	trimmedHasTrailingNL := strings.HasSuffix(normalized, "\n")
	lines := splitStreamLines(normalized)
	inCount := len(lines)

	rawStages, err := splitPipeStages(spec)
	if err != nil {
		return Result{}, err
	}
	if len(rawStages) == 0 {
		if len(normalized) > MaxOutputBytes {
			return Result{}, fmt.Errorf("pipeline output exceeds %d MiB safety limit", MaxOutputBytes>>20)
		}
		return Result{
			Output:      normalized,
			InputLines:  inCount,
			OutputLines: inCount,
			Stages:      0,
			Elapsed:     time.Since(started),
		}, nil
	}

	cur := lines
	for idx, raw := range rawStages {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		args, err := splitStageArgs(raw)
		if err != nil {
			return Result{}, fmt.Errorf("stage %d: %w", idx+1, err)
		}
		if len(args) == 0 {
			continue
		}
		cur, err = runStageContext(ctx, cur, args, redact)
		if err != nil {
			return Result{}, fmt.Errorf("stage %d (%s): %w", idx+1, args[0], err)
		}
		totalBytes := 0
		for _, l := range cur {
			totalBytes += len(l) + 1
			if totalBytes > MaxOutputBytes {
				return Result{}, fmt.Errorf("stage %d (%s): output exceeds %d MiB safety limit", idx+1, args[0], MaxOutputBytes>>20)
			}
		}
	}

	out := strings.Join(cur, "\n")
	if trimmedHasTrailingNL && len(cur) > 0 && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return Result{
		Output:      out,
		InputLines:  inCount,
		OutputLines: len(cur),
		Stages:      len(rawStages),
		Elapsed:     time.Since(started),
	}, nil
}

func splitStreamLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return []string{""}
	}
	return strings.Split(s, "\n")
}

func splitPipeStages(spec string) ([]string, error) {
	var stages []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(spec); i++ {
		b := spec[i]
		if quote != 0 {
			if b == '\\' && i+1 < len(spec) {
				cur.WriteByte(b)
				cur.WriteByte(spec[i+1])
				i++
				continue
			}
			if b == quote {
				quote = 0
			}
			cur.WriteByte(b)
			continue
		}
		if b == '"' || b == '\'' {
			quote = b
			cur.WriteByte(b)
			continue
		}
		if b == '|' {
			part := strings.TrimSpace(cur.String())
			if part != "" {
				stages = append(stages, part)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(b)
	}
	if quote != 0 {
		return nil, errors.New("unclosed quote in pipeline")
	}
	if part := strings.TrimSpace(cur.String()); part != "" {
		stages = append(stages, part)
	}
	return stages, nil
}

func splitStageArgs(stage string) ([]string, error) {
	var args []string
	var cur strings.Builder
	var quote byte
	inToken := false
	for i := 0; i < len(stage); i++ {
		b := stage[i]
		if quote != 0 {
			if b == '\\' && i+1 < len(stage) {
				next := stage[i+1]
				switch next {
				case 'n':
					cur.WriteByte('\n')
				case 't':
					cur.WriteByte('\t')
				case '"', '\'', '\\':
					cur.WriteByte(next)
				default:
					cur.WriteByte('\\')
					cur.WriteByte(next)
				}
				i++
				continue
			}
			if b == quote {
				quote = 0
				continue
			}
			cur.WriteByte(b)
			continue
		}
		if b == '"' || b == '\'' {
			quote = b
			inToken = true
			continue
		}
		if b == ' ' || b == '\t' {
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
			continue
		}
		inToken = true
		cur.WriteByte(b)
	}
	if quote != 0 {
		return nil, errors.New("unclosed quote")
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}

func runStageContext(ctx context.Context, lines []string, args []string, redact RedactOptions) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := strings.ToLower(args[0])
	rest := args[1:]

	switch cmd {
	case "grep", "filter":
		return stageGrep(ctx, lines, rest)
	case "jq", "json":
		return stageJQ(ctx, lines, rest)
	case "col", "fields", "cut":
		return stageColumns(lines, cmd, rest)
	case "extract":
		return stageExtract(ctx, lines, rest)
	case "replace", "sub":
		return stageReplace(ctx, lines, rest)
	case "sort":
		return stageSort(ctx, lines, rest)
	case "uniq", "dedup":
		return stageUniq(ctx, lines, rest)
	case "trim":
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = strings.TrimSpace(l)
		}
		return out, nil
	case "nonempty", "compact":
		var out []string
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				out = append(out, l)
			}
		}
		return out, nil
	case "upper":
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = strings.ToUpper(l)
		}
		return out, nil
	case "lower":
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = strings.ToLower(l)
		}
		return out, nil
	case "head", "top":
		n := 10
		if len(rest) > 0 {
			v, err := strconv.Atoi(strings.TrimPrefix(rest[0], "-n"))
			if err != nil || v < 0 {
				return nil, errors.New("head expects a non-negative count")
			}
			n = v
		}
		return lines[:min(n, len(lines))], nil
	case "tail":
		n := 10
		if len(rest) > 0 {
			v, err := strconv.Atoi(strings.TrimPrefix(rest[0], "-n"))
			if err != nil || v < 0 {
				return nil, errors.New("tail expects a non-negative count")
			}
			n = v
		}
		if n >= len(lines) {
			return lines, nil
		}
		return lines[len(lines)-n:], nil
	case "redact":
		return stageRedact(ctx, lines, redact)
	case "unescape":
		joined := strings.Join(lines, "\n")
		if formatted, err := texttools.UnescapeAndFormatJSON(joined, "  "); err == nil {
			return splitStreamLines(formatted), nil
		}
		if uni, ok := texttools.UnescapeUnicode(joined); ok {
			return splitStreamLines(uni), nil
		}
		return lines, nil
	case "pretty":
		joined := strings.Join(lines, "\n")
		formatted, err := texttools.RepairAndFormatJSON(joined, "  ")
		if err != nil {
			return nil, err
		}
		return splitStreamLines(formatted), nil
	default:
		return nil, fmt.Errorf("unknown stage %q (supported: grep, jq, col, cut, extract, replace, redact, sort, uniq, trim, nonempty, head, tail, upper, lower, unescape, pretty)", cmd)
	}
}

func stageRedact(ctx context.Context, lines []string, opts RedactOptions) ([]string, error) {
	if !opts.Enabled {
		return nil, errors.New("redact stage requires smart redaction to be enabled in Preferences")
	}
	if !opts.Rules.Any() {
		return nil, errors.New("redact stage requires at least one enabled redaction rule")
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		if i&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		masked, _, err := document.RedactString(line, opts.Rules)
		if err != nil {
			return nil, err
		}
		out[i] = masked
	}
	return out, nil
}

func stageGrep(ctx context.Context, lines []string, args []string) ([]string, error) {
	invert, ignoreCase := false, false
	stopFlags := false
	var patternParts []string
	for _, a := range args {
		if !stopFlags && a == "--" {
			stopFlags = true
			continue
		}
		if !stopFlags && strings.HasPrefix(a, "-") && len(a) > 1 && len(patternParts) == 0 {
			for _, f := range a[1:] {
				switch f {
				case 'v':
					invert = true
				case 'i':
					ignoreCase = true
				default:
					return nil, fmt.Errorf("unknown flag -%c (supported: -i, -v; use -- before patterns starting with -)", f)
				}
			}
			continue
		}
		patternParts = append(patternParts, a)
	}
	pat := strings.Join(patternParts, " ")
	if pat == "" {
		return nil, errors.New("grep expects a pattern")
	}
	expr := pat
	if ignoreCase && !strings.HasPrefix(expr, "(?i)") {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("invalid regex: %w", err)
	}
	var out []string
	for i, l := range lines {
		if i&255 == 0 {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
		}
		matched := re.MatchString(l)
		if invert {
			matched = !matched
		}
		if matched {
			out = append(out, l)
		}
	}
	return out, nil
}

func stageExtract(ctx context.Context, lines []string, args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, errors.New("extract expects a regex pattern")
	}
	re, err := regexp.Compile(strings.Join(args, " "))
	if err != nil {
		return nil, fmt.Errorf("invalid regex: %w", err)
	}
	var out []string
	totalBytes := 0
	for i, l := range lines {
		if i&255 == 0 {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
		}
		sub := re.FindStringSubmatch(l)
		if len(sub) == 0 {
			continue
		}
		item := sub[0]
		if len(sub) > 1 {
			item = sub[1]
		}
		totalBytes += len(item) + 1
		if totalBytes > MaxOutputBytes {
			return nil, fmt.Errorf("output exceeds %d MiB safety limit", MaxOutputBytes>>20)
		}
		out = append(out, item)
	}
	return out, nil
}

func stageReplace(ctx context.Context, lines []string, args []string) ([]string, error) {
	if len(args) < 1 {
		return nil, errors.New("replace expects <pattern> [replacement]")
	}
	pat := args[0]
	repl := ""
	if len(args) >= 2 {
		repl = strings.Join(args[1:], " ")
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, fmt.Errorf("invalid regex: %w", err)
	}
	out := make([]string, len(lines))
	totalBytes := 0
	var lineBuf strings.Builder
	hasContextAnchor := strings.Contains(pat, "^") || strings.Contains(pat, "$") ||
		strings.Contains(pat, `\A`) || strings.Contains(pat, `\z`) || strings.Contains(pat, `\Z`) ||
		strings.Contains(pat, `\b`) || strings.Contains(pat, `\B`)
	const maxAnchoredMatchesPerLine = 262144
	for i, l := range lines {
		if i&63 == 0 {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
		}
		if hasContextAnchor {
			matches := re.FindAllStringSubmatchIndex(l, maxAnchoredMatchesPerLine)
			if len(matches) == maxAnchoredMatchesPerLine {
				return nil, fmt.Errorf("regex replace exceeded %d matches on a single line", maxAnchoredMatchesPerLine)
			}
			if len(matches) == 0 {
				totalBytes += len(l) + 1
				if totalBytes > MaxOutputBytes {
					return nil, fmt.Errorf("output exceeds %d MiB safety limit", MaxOutputBytes>>20)
				}
				out[i] = l
				continue
			}
			lineBuf.Reset()
			last := 0
			for mi, m := range matches {
				if mi&1023 == 0 {
					if cerr := ctx.Err(); cerr != nil {
						return nil, cerr
					}
				}
				lineBuf.WriteString(l[last:m[0]])
				expanded := re.ExpandString(nil, repl, l, m)
				if totalBytes+lineBuf.Len()+len(expanded)+1 > MaxOutputBytes {
					return nil, fmt.Errorf("output exceeds %d MiB safety limit", MaxOutputBytes>>20)
				}
				lineBuf.Write(expanded)
				last = m[1]
			}
			lineBuf.WriteString(l[last:])
			built := lineBuf.String()
			totalBytes += len(built) + 1
			if totalBytes > MaxOutputBytes {
				return nil, fmt.Errorf("output exceeds %d MiB safety limit", MaxOutputBytes>>20)
			}
			out[i] = built
			continue
		}

		// Incremental match iteration avoids materializing millions of match indices
		// on long single-line inputs before enforcing MaxOutputBytes.
		first := re.FindStringSubmatchIndex(l)
		if first == nil {
			totalBytes += len(l) + 1
			if totalBytes > MaxOutputBytes {
				return nil, fmt.Errorf("output exceeds %d MiB safety limit", MaxOutputBytes>>20)
			}
			out[i] = l
			continue
		}
		lineBuf.Reset()
		last := 0
		pos := 0
		lastNonEmptyEnd := -1
		matchCount := 0
		for {
			var m []int
			if matchCount == 0 {
				m = first
			} else {
				if pos > len(l) {
					break
				}
				m = re.FindStringSubmatchIndex(l[pos:])
				if m == nil {
					break
				}
				for k := range m {
					if m[k] >= 0 {
						m[k] += pos
					}
				}
			}
			matchCount++
			if matchCount&1023 == 0 {
				if cerr := ctx.Err(); cerr != nil {
					return nil, cerr
				}
			}
			if m[0] == m[1] && m[0] == lastNonEmptyEnd {
				if m[1] >= len(l) {
					break
				}
				_, sz := utf8.DecodeRuneInString(l[m[1]:])
				pos = m[1] + max(1, sz)
				continue
			}
			segLen := m[0] - last
			expanded := re.ExpandString(nil, repl, l, m)
			if totalBytes+lineBuf.Len()+segLen+len(expanded)+1 > MaxOutputBytes {
				return nil, fmt.Errorf("output exceeds %d MiB safety limit", MaxOutputBytes>>20)
			}
			lineBuf.WriteString(l[last:m[0]])
			lineBuf.Write(expanded)
			last = m[1]
			if m[0] == m[1] {
				if m[1] >= len(l) {
					break
				}
				_, sz := utf8.DecodeRuneInString(l[m[1]:])
				pos = m[1] + max(1, sz)
			} else {
				lastNonEmptyEnd = m[1]
				pos = m[1]
			}
		}
		if totalBytes+lineBuf.Len()+(len(l)-last)+1 > MaxOutputBytes {
			return nil, fmt.Errorf("output exceeds %d MiB safety limit", MaxOutputBytes>>20)
		}
		lineBuf.WriteString(l[last:])
		built := lineBuf.String()
		totalBytes += len(built) + 1
		out[i] = built
	}
	return out, nil
}

func stageSort(ctx context.Context, lines []string, args []string) ([]string, error) {
	reverse, numeric := false, false
	for _, a := range args {
		if !strings.HasPrefix(a, "-") || len(a) < 2 {
			return nil, fmt.Errorf("unexpected argument %q (supported flags: -r, -n)", a)
		}
		for _, f := range a[1:] {
			switch f {
			case 'r':
				reverse = true
			case 'n':
				numeric = true
			default:
				return nil, fmt.Errorf("unknown flag -%c (supported: -r, -n)", f)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := slices.Clone(lines)
	var canceled error
	cmpCount := 0
	slices.SortStableFunc(out, func(a, b string) int {
		cmpCount++
		if cmpCount&1023 == 0 && canceled == nil {
			canceled = ctx.Err()
		}
		if canceled != nil {
			return 0
		}
		cmp := 0
		if numeric {
			na, oka := parseLeadingFloat(a)
			nb, okb := parseLeadingFloat(b)
			if oka && okb && na != nb {
				if na < nb {
					cmp = -1
				} else {
					cmp = 1
				}
			} else {
				cmp = strings.Compare(a, b)
			}
		} else {
			cmp = strings.Compare(a, b)
		}
		if reverse {
			return -cmp
		}
		return cmp
	})
	if canceled != nil {
		return nil, canceled
	}
	return out, nil
}

func parseLeadingFloat(s string) (float64, bool) {
	t := strings.TrimLeftFunc(s, unicode.IsSpace)
	end := 0
	for end < len(t) && ((t[end] >= '0' && t[end] <= '9') || t[end] == '.' || (end == 0 && (t[end] == '-' || t[end] == '+'))) {
		end++
	}
	if end == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(t[:end], 64)
	return v, err == nil
}

func stageUniq(ctx context.Context, lines []string, args []string) ([]string, error) {
	withCount := false
	for _, a := range args {
		switch a {
		case "-c", "--count":
			withCount = true
		default:
			return nil, fmt.Errorf("unknown flag %q (supported: -c, --count)", a)
		}
	}
	var order []string
	counts := make(map[string]int, len(lines))
	for i, l := range lines {
		if i&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if _, seen := counts[l]; !seen {
			order = append(order, l)
		}
		counts[l]++
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !withCount {
		return order, nil
	}
	slices.SortStableFunc(order, func(a, b string) int {
		if counts[a] != counts[b] {
			return counts[b] - counts[a]
		}
		return strings.Compare(a, b)
	})
	out := make([]string, len(order))
	for i, k := range order {
		out[i] = fmt.Sprintf("%6d  %s", counts[k], k)
	}
	return out, nil
}

func stageColumns(lines []string, cmd string, args []string) ([]string, error) {
	delim := ""
	specStr := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "-d"):
			if len(a) > 2 {
				delim = a[2:]
			} else if i+1 < len(args) {
				delim = args[i+1]
				i++
			}
		case strings.HasPrefix(a, "-f"):
			if len(a) > 2 {
				specStr = a[2:]
			} else if i+1 < len(args) {
				specStr = args[i+1]
				i++
			}
		default:
			if specStr == "" {
				specStr = a
			} else {
				specStr += "," + a
			}
		}
	}
	if specStr == "" {
		return nil, fmt.Errorf("%s expects 1-based column indices (e.g. 'col 1,3' or 'cut -d, -f2')", cmd)
	}
	var cols []int
	for _, part := range strings.Split(specStr, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		idx, err := strconv.Atoi(part)
		if err != nil || idx < 1 {
			return nil, fmt.Errorf("invalid 1-based column index %q", part)
		}
		cols = append(cols, idx-1)
	}
	if len(cols) == 0 {
		return nil, errors.New("no columns specified")
	}

	out := make([]string, 0, len(lines))
	for _, l := range lines {
		fields := splitColumnsLine(l, delim)
		var picked []string
		for _, c := range cols {
			if c < len(fields) {
				picked = append(picked, fields[c])
			} else {
				picked = append(picked, "")
			}
		}
		sep := "\t"
		if delim != "" {
			sep = delim
		}
		out = append(out, strings.Join(picked, sep))
	}
	return out, nil
}

func splitColumnsLine(line, delim string) []string {
	if delim == "," {
		r := csv.NewReader(strings.NewReader(line))
		if rec, err := r.Read(); err == nil {
			return rec
		}
	}
	if delim != "" {
		return strings.Split(line, delim)
	}
	if strings.Contains(line, "\t") {
		return strings.Split(line, "\t")
	}
	if strings.Contains(line, ",") && !strings.Contains(line, " ") {
		r := csv.NewReader(strings.NewReader(line))
		if rec, err := r.Read(); err == nil {
			return rec
		}
	}
	return strings.Fields(line)
}

func validateJQPath(expr string) error {
	expr = strings.TrimSpace(expr)
	if expr == "" || expr == "." || expr == "$" {
		return nil
	}
	expr = strings.TrimPrefix(expr, "$")
	expr = strings.TrimPrefix(expr, ".")
	if expr == "" {
		return nil
	}
	for _, seg := range strings.Split(expr, ".") {
		if seg == "" {
			return fmt.Errorf("jq: invalid empty segment in path %q", expr)
		}
		open := strings.IndexByte(seg, '[')
		closeIdx := strings.IndexByte(seg, ']')
		if open < 0 && closeIdx < 0 {
			continue
		}
		if open < 0 || !strings.HasSuffix(seg, "]") || strings.Count(seg, "[") != 1 || strings.Count(seg, "]") != 1 {
			return fmt.Errorf("jq: invalid bracket expression %q", seg)
		}
		inner := seg[open+1 : len(seg)-1]
		if inner != "" {
			if idx, err := strconv.Atoi(inner); err != nil || idx < 0 {
				return fmt.Errorf("jq: invalid array index %q", inner)
			}
		}
	}
	return nil
}

func stageJQ(ctx context.Context, lines []string, args []string) ([]string, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("jq: unexpected extra argument %q", args[1])
	}
	path := "."
	if len(args) > 0 {
		path = strings.TrimSpace(args[0])
	}
	if err := validateJQPath(path); err != nil {
		return nil, err
	}
	joined := strings.TrimSpace(strings.Join(lines, "\n"))
	if joined == "" {
		return nil, nil
	}

	// Single multi-line JSON document check first.
	var docVal any
	if json.Unmarshal([]byte(joined), &docVal) == nil {
		vals := evalJSONPath(docVal, path)
		return formatJQValues(vals), nil
	}

	// Otherwise evaluate line-by-line (JSONL or log lines with embedded JSON objects).
	var out []string
	totalBytes := 0
	for i, l := range lines {
		if i&63 == 0 {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
		}
		trimmed := strings.TrimSpace(l)
		if trimmed == "" {
			continue
		}
		var v any
		parsed := false
		if json.Unmarshal([]byte(trimmed), &v) == nil {
			parsed = true
		} else if start := strings.IndexByte(trimmed, '{'); start >= 0 {
			if end := strings.LastIndexByte(trimmed, '}'); end > start {
				if json.Unmarshal([]byte(trimmed[start:end+1]), &v) == nil {
					parsed = true
				}
			}
		}
		if !parsed {
			continue
		}
		for _, item := range formatJQValues(evalJSONPath(v, path)) {
			totalBytes += len(item) + 1
			if totalBytes > MaxOutputBytes {
				return nil, fmt.Errorf("output exceeds %d MiB safety limit", MaxOutputBytes>>20)
			}
			out = append(out, item)
		}
	}
	return out, nil
}

func evalJSONPath(root any, expr string) []any {
	expr = strings.TrimSpace(expr)
	if expr == "" || expr == "." {
		return []any{root}
	}
	expr = strings.TrimPrefix(expr, "$")
	expr = strings.TrimPrefix(expr, ".")
	if expr == "" {
		return []any{root}
	}
	segments := strings.Split(expr, ".")
	current := []any{root}
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		expandAll := false
		idxPick := -1
		if strings.HasSuffix(seg, "[]") {
			expandAll = true
			seg = strings.TrimSuffix(seg, "[]")
		} else if br := strings.IndexByte(seg, '['); br >= 0 && strings.HasSuffix(seg, "]") {
			if idx, err := strconv.Atoi(seg[br+1 : len(seg)-1]); err == nil && idx >= 0 {
				idxPick = idx
				seg = seg[:br]
			}
		}
		var next []any
		for _, item := range current {
			target := item
			if seg != "" {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				val, exists := m[seg]
				if !exists {
					continue
				}
				target = val
			}
			if expandAll {
				if arr, ok := target.([]any); ok {
					next = append(next, arr...)
				}
			} else if idxPick >= 0 {
				if arr, ok := target.([]any); ok && idxPick < len(arr) {
					next = append(next, arr[idxPick])
				}
			} else {
				next = append(next, target)
			}
		}
		current = next
		if len(current) == 0 {
			break
		}
	}
	return current
}

func formatJQValues(vals []any) []string {
	var out []string
	for _, v := range vals {
		switch tv := v.(type) {
		case nil:
			out = append(out, "null")
		case string:
			out = append(out, tv)
		case bool:
			out = append(out, strconv.FormatBool(tv))
		case float64:
			out = append(out, strconv.FormatFloat(tv, 'f', -1, 64))
		default:
			if b, err := json.Marshal(tv); err == nil {
				out = append(out, string(b))
			}
		}
	}
	return out
}
