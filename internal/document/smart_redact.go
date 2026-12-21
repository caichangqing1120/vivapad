package document

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

// RedactRule identifies one sensitive-data category for local smart redaction.
type RedactRule string

const (
	RedactRuleBearerJWT             RedactRule = "bearer_jwt"
	RedactRuleCredentialAssignments RedactRule = "credential_assignments"
	RedactRuleIP                    RedactRule = "ip"
	RedactRuleEmail                 RedactRule = "email"
	RedactRulePhone                 RedactRule = "phone"
)

// AllRedactRules lists the supported categories in deterministic order.
var AllRedactRules = []RedactRule{
	RedactRuleBearerJWT,
	RedactRuleCredentialAssignments,
	RedactRuleIP,
	RedactRuleEmail,
	RedactRulePhone,
}

// RedactRules selects which categories are detected. It mirrors the persisted
// preferences shape without importing the preferences package.
type RedactRules struct {
	BearerJWT             bool
	CredentialAssignments bool
	IP                    bool
	Email                 bool
	Phone                 bool
}

// Any reports whether at least one detection rule is enabled.
func (r RedactRules) Any() bool {
	return r.BearerJWT || r.CredentialAssignments || r.IP || r.Email || r.Phone
}

// RedactMatch is one merged sensitive-data span in rune offsets.
type RedactMatch struct {
	Rule  RedactRule
	Rules []RedactRule
	Start int
	End   int
}

// RedactResult holds merged matches and deterministic per-category counts.
type RedactResult struct {
	Matches []RedactMatch
	Counts  map[RedactRule]int
}

// Total returns the number of merged redaction ranges.
func (r RedactResult) Total() int { return len(r.Matches) }

const (
	// MaxSmartRedactInputBytes bounds implicit whole-document scans.
	MaxSmartRedactInputBytes = 4 << 20
	// MaxSmartRedactMatches bounds pathological match counts deterministically.
	MaxSmartRedactMatches = 10000
)

var (
	ErrRedactInputTooLarge  = errors.New("redaction input exceeds 4 MiB safety limit")
	ErrRedactTooManyMatches = errors.New("redaction match count exceeds safety limit")
)

var (
	redactJWTRe    = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{2,}\.[A-Za-z0-9_-]{2,}\.[A-Za-z0-9_-]{2,}\b`)
	redactBearerRe = regexp.MustCompile(`(?i)\bBearer[ \t]+([A-Za-z0-9\-._~+/]+=*)`)
	// Field names may be wrapped in quotes (JSON-like payloads) and quoted
	// values may contain backslash-escaped quotes, so the value alternatives
	// consume escapes instead of stopping at the first inner quote.
	redactCredRe     = regexp.MustCompile(`(?i)\b(?:pass(?:word)?|passwd|pwd|secret|token|api[_-]?key|apikey|access[_-]?key|secret[_-]?key|private[_-]?key|auth[_-]?key|client[_-]?secret|credentials?)\b["']?[ \t]*[:=][ \t]*("(?:[^"\\\r\n]|\\.)*"|'(?:[^'\\\r\n]|\\.)*'|[^\s,;]+)`)
	redactIPv4Re     = regexp.MustCompile(`\d+(?:\.\d+){3}`)
	redactIPv6Re     = regexp.MustCompile(`(?i)(?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}`)
	redactEmailRe    = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	redactPhoneCNRe  = regexp.MustCompile(`(?:\+?86[- ]?)?1[3-9]\d{9}`)
	redactPhoneUSRe  = regexp.MustCompile(`(?:\(\d{3}\)[ ]?|\b\d{3}[-.])\d{3}[-.]\d{4}\b`)
	redactPhoneIntRe = regexp.MustCompile(`\+\d{1,3}[\s.\-]?(?:\(\d{1,4}\)[\s.\-]?)?\d{2,4}[\s.\-]?\d{3,4}(?:[\s.\-]?\d{2,4})?`)
)

type byteMatch struct {
	rule       RedactRule
	start, end int
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
func isAlphaNum(b byte) bool {
	return isDigit(b) || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func boundaryWord(s string, start, end int) bool {
	if start > 0 && (isAlphaNum(s[start-1]) || s[start-1] == '_') {
		return false
	}
	if end < len(s) && (isAlphaNum(s[end]) || s[end] == '_') {
		return false
	}
	return true
}

func boundaryNotNumberOrDot(s string, start, end int) bool {
	if start > 0 && (isDigit(s[start-1]) || s[start-1] == '.') {
		return false
	}
	if end < len(s) && (isDigit(s[end]) || s[end] == '.') {
		return false
	}
	return true
}

func appendByteMatch(matches *[]byteMatch, m byteMatch) error {
	if len(*matches) >= MaxSmartRedactMatches {
		return ErrRedactTooManyMatches
	}
	*matches = append(*matches, m)
	return nil
}

func collectRuleMatches(input string, rules RedactRules) ([]byteMatch, error) {
	var matches []byteMatch
	addRegex := func(re *regexp.Regexp, rule RedactRule, group int, accept func(int, int) bool) error {
		// Rejected candidates (such as timestamps resembling IPv6) still
		// consume the regexp limit. Never report success for a partial scan.
		candidates := re.FindAllStringSubmatchIndex(input, MaxSmartRedactMatches+1)
		if len(candidates) > MaxSmartRedactMatches {
			return ErrRedactTooManyMatches
		}
		for _, idx := range candidates {
			start, end := idx[0], idx[1]
			if group > 0 && len(idx) > group*2+1 && idx[group*2] >= 0 {
				start, end = idx[group*2], idx[group*2+1]
			}
			if start >= end {
				continue
			}
			if accept != nil && !accept(start, end) {
				continue
			}
			if err := appendByteMatch(&matches, byteMatch{rule: rule, start: start, end: end}); err != nil {
				return err
			}
		}
		return nil
	}

	if rules.BearerJWT {
		if err := addRegex(redactBearerRe, RedactRuleBearerJWT, 1, nil); err != nil {
			return nil, err
		}
		if err := addRegex(redactJWTRe, RedactRuleBearerJWT, 0, nil); err != nil {
			return nil, err
		}
	}
	if rules.CredentialAssignments {
		if err := addRegex(redactCredRe, RedactRuleCredentialAssignments, 1, func(start, end int) bool {
			value := strings.Trim(input[start:end], `"'`)
			return value != ""
		}); err != nil {
			return nil, err
		}
	}
	if rules.IP {
		if err := addRegex(redactIPv4Re, RedactRuleIP, 0, func(start, end int) bool {
			if !boundaryNotNumberOrDot(input, start, end) {
				return false
			}
			parts := strings.Split(input[start:end], ".")
			if len(parts) != 4 {
				return false
			}
			for _, part := range parts {
				if len(part) == 0 || len(part) > 3 {
					return false
				}
				value := 0
				for i := 0; i < len(part); i++ {
					value = value*10 + int(part[i]-'0')
				}
				if value > 255 {
					return false
				}
			}
			return true
		}); err != nil {
			return nil, err
		}
		if err := addRegex(redactIPv6Re, RedactRuleIP, 0, func(start, end int) bool {
			candidate := input[start:end]
			if !strings.Contains(candidate, ":") || strings.Count(candidate, ":") < 2 {
				return false
			}
			if start > 0 && (isAlphaNum(input[start-1]) || input[start-1] == ':') {
				return false
			}
			if end < len(input) && (isAlphaNum(input[end]) || input[end] == ':') {
				return false
			}
			return net.ParseIP(candidate) != nil
		}); err != nil {
			return nil, err
		}
	}
	if rules.Email {
		if err := addRegex(redactEmailRe, RedactRuleEmail, 0, func(start, end int) bool {
			if start > 0 && (isAlphaNum(input[start-1]) || input[start-1] == '.' || input[start-1] == '_' || input[start-1] == '-') {
				return false
			}
			if end < len(input) && (isAlphaNum(input[end]) || input[end] == '-' || input[end] == '.') {
				return false
			}
			return true
		}); err != nil {
			return nil, err
		}
	}
	if rules.Phone {
		acceptPhone := func(start, end int) bool {
			if start > 0 && (isDigit(input[start-1]) || input[start-1] == '+') {
				return false
			}
			if end < len(input) && (isDigit(input[end]) || input[end] == '.') {
				return false
			}
			digits := 0
			for i := start; i < end; i++ {
				if isDigit(input[i]) {
					digits++
				}
			}
			return digits >= 7 && digits <= 15
		}
		if err := addRegex(redactPhoneIntRe, RedactRulePhone, 0, acceptPhone); err != nil {
			return nil, err
		}
		if err := addRegex(redactPhoneCNRe, RedactRulePhone, 0, acceptPhone); err != nil {
			return nil, err
		}
		if err := addRegex(redactPhoneUSRe, RedactRulePhone, 0, acceptPhone); err != nil {
			return nil, err
		}
	}
	return matches, nil
}

// DetectSensitive scans input for sensitive data according to rules. It is the
// pure detection layer: no document state is touched, disabled rules perform
// zero scanning, and matches are returned in sorted, merged rune ranges.
func DetectSensitive(input string, rules RedactRules) (RedactResult, error) {
	result := RedactResult{Counts: make(map[RedactRule]int)}
	if !rules.Any() || input == "" {
		return result, nil
	}
	if len(input) > MaxSmartRedactInputBytes {
		return result, ErrRedactInputTooLarge
	}
	raw, err := collectRuleMatches(input, rules)
	if err != nil {
		return result, err
	}
	if len(raw) == 0 {
		return result, nil
	}

	// Convert only the byte offsets we need to rune offsets in one pass.
	offsets := make([]int, 0, len(raw)*2)
	for _, m := range raw {
		offsets = append(offsets, m.start, m.end)
	}
	sort.Ints(offsets)
	runeOffsets := make(map[int]int, len(offsets))
	runeCount, bytePos, oi := 0, 0, 0
	for oi < len(offsets) {
		target := offsets[oi]
		for bytePos < target {
			_, size := utf8.DecodeRuneInString(input[bytePos:])
			if size <= 0 {
				size = 1
			}
			bytePos += size
			runeCount++
		}
		runeOffsets[target] = runeCount
		for oi < len(offsets) && offsets[oi] == target {
			oi++
		}
	}
	converted := make([]RedactMatch, 0, len(raw))
	for _, m := range raw {
		start, end := runeOffsets[m.start], runeOffsets[m.end]
		if start >= end {
			continue
		}
		converted = append(converted, RedactMatch{Rule: m.rule, Rules: []RedactRule{m.rule}, Start: start, End: end})
	}
	ruleRank := make(map[RedactRule]int, len(AllRedactRules))
	for i, rule := range AllRedactRules {
		ruleRank[rule] = i
	}
	sort.SliceStable(converted, func(i, j int) bool {
		a, b := converted[i], converted[j]
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End != b.End {
			return a.End < b.End
		}
		return ruleRank[a.Rule] < ruleRank[b.Rule]
	})

	for _, m := range converted {
		if n := len(result.Matches); n > 0 {
			last := &result.Matches[n-1]
			if m.Start < last.End {
				if m.End > last.End {
					last.End = m.End
				}
				merged := false
				for _, existing := range last.Rules {
					if existing == m.Rule {
						merged = true
						break
					}
				}
				if !merged {
					last.Rules = append(last.Rules, m.Rule)
					sort.Slice(last.Rules, func(i, j int) bool { return ruleRank[last.Rules[i]] < ruleRank[last.Rules[j]] })
				}
				last.Rule = last.Rules[0]
				continue
			}
		}
		result.Matches = append(result.Matches, m)
	}
	for _, m := range result.Matches {
		for _, rule := range m.Rules {
			result.Counts[rule]++
		}
	}
	return result, nil
}

// MaskMatches masks the given rune ranges from DetectSensitive inside input.
func MaskMatches(input string, matches []RedactMatch, mask rune) (string, bool, error) {
	ranges := make([]text.Range, 0, len(matches))
	for _, m := range matches {
		ranges = append(ranges, text.Range{Start: m.Start, End: m.End})
	}
	return MaskTextRanges(input, ranges, mask)
}

// RedactString detects and masks sensitive data in input with the block mask.
func RedactString(input string, rules RedactRules) (string, RedactResult, error) {
	result, err := DetectSensitive(input, rules)
	if err != nil {
		return "", result, err
	}
	if len(result.Matches) == 0 {
		return input, result, nil
	}
	masked, _, err := MaskMatches(input, result.Matches, '█')
	if err != nil {
		return "", result, fmt.Errorf("mask sensitive data: %w", err)
	}
	return masked, result, nil
}
