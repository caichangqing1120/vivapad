package document

import (
	"errors"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestSmartRedactDetectSensitiveRulesSamplesAndFalsePositives(t *testing.T) {
	input := strings.Join([]string{
		"Authorization: Bearer abcDEF123._-+/=",
		"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.signature123",
		"password = \"s3cr3t-value\"",
		"api_key: sk_live_1234567890",
		"host=192.168.1.25",
		"ipv6=2001:db8::1",
		"mail: alice@example.com",
		"tel: +86 13800138000",
		// False-positive candidates:
		"version 1.2.3",
		"bad ip 999.1.1.1",
		"plain tokenization text",
		"time 10:30:45",
		"user.name without domain",
	}, "\n")
	all := RedactRules{BearerJWT: true, CredentialAssignments: true, IP: true, Email: true, Phone: true}
	res, err := DetectSensitive(input, all)
	if err != nil {
		t.Fatalf("DetectSensitive: %v", err)
	}
	if res.Counts[RedactRuleBearerJWT] != 2 {
		t.Errorf("bearer_jwt count = %d, want 2", res.Counts[RedactRuleBearerJWT])
	}
	if res.Counts[RedactRuleCredentialAssignments] != 2 {
		t.Errorf("credential_assignments count = %d, want 2", res.Counts[RedactRuleCredentialAssignments])
	}
	if res.Counts[RedactRuleIP] != 2 {
		t.Errorf("ip count = %d, want 2", res.Counts[RedactRuleIP])
	}
	if res.Counts[RedactRuleEmail] != 1 {
		t.Errorf("email count = %d, want 1", res.Counts[RedactRuleEmail])
	}
	if res.Counts[RedactRulePhone] != 1 {
		t.Errorf("phone count = %d, want 1", res.Counts[RedactRulePhone])
	}
	masked, _, err := RedactString(input, all)
	if err != nil {
		t.Fatalf("RedactString: %v", err)
	}
	for _, secret := range []string{"abcDEF123", "eyJhbGciOiJIUzI1NiJ9", "s3cr3t-value", "sk_live_1234567890", "192.168.1.25", "2001:db8::1", "alice@example.com", "13800138000"} {
		if strings.Contains(masked, secret) {
			t.Errorf("redacted output still contains secret %q:\n%s", secret, masked)
		}
	}
	for _, keep := range []string{"version 1.2.3", "999.1.1.1", "tokenization", "10:30:45", "user.name without domain"} {
		if !strings.Contains(masked, keep) {
			t.Errorf("false-positive candidate %q was masked:\n%s", keep, masked)
		}
	}
}

func TestSmartRedactZeroScanWhenDisabledAndInputLimits(t *testing.T) {
	// Disabled rules perform zero scanning even for oversized inputs.
	oversized := strings.Repeat("x", MaxSmartRedactInputBytes+1)
	res, err := DetectSensitive(oversized, RedactRules{})
	if err != nil || res.Total() != 0 || len(res.Matches) != 0 {
		t.Fatalf("disabled detection scanned input: total=%d err=%v", res.Total(), err)
	}
	if _, err := DetectSensitive(oversized, RedactRules{Email: true}); !errors.Is(err, ErrRedactInputTooLarge) {
		t.Fatalf("oversized input error = %v, want ErrRedactInputTooLarge", err)
	}
	many := strings.Repeat("a@b.co ", MaxSmartRedactMatches+1)
	if _, err := DetectSensitive(many, RedactRules{Email: true}); !errors.Is(err, ErrRedactTooManyMatches) {
		t.Fatalf("too many matches error = %v, want ErrRedactTooManyMatches", err)
	}
}

func TestSmartRedactUnicodeCJKRuneRangesAndOverlapMerging(t *testing.T) {
	input := "猫🐱 user@example.com 尾"
	res, err := DetectSensitive(input, RedactRules{Email: true})
	if err != nil || len(res.Matches) != 1 {
		t.Fatalf("Unicode detection = %+v, %v", res, err)
	}
	m := res.Matches[0]
	runes := []rune(input)
	if got := string(runes[m.Start:m.End]); got != "user@example.com" {
		t.Fatalf("rune range [%d,%d) = %q, want email", m.Start, m.End, got)
	}
	masked, _, err := RedactString(input, RedactRules{Email: true})
	if err != nil || masked != "猫🐱 "+strings.Repeat("█", len("user@example.com"))+" 尾" {
		t.Fatalf("Unicode masked = %q, %v", masked, err)
	}

	// Overlapping IP inside an email merges into a single range but counts both rules deterministically.
	overlap := "192.168.1.1@example.com"
	merged, err := DetectSensitive(overlap, RedactRules{IP: true, Email: true})
	if err != nil || len(merged.Matches) != 1 {
		t.Fatalf("overlap merged = %+v, %v", merged, err)
	}
	if merged.Total() != 1 || merged.Counts[RedactRuleIP] != 1 || merged.Counts[RedactRuleEmail] != 1 {
		t.Fatalf("overlap counts = %+v total=%d", merged.Counts, merged.Total())
	}
	if len(merged.Matches[0].Rules) != 2 {
		t.Fatalf("overlap rules = %v, want both categories", merged.Matches[0].Rules)
	}
	maskedOverlap, _, err := MaskMatches(overlap, merged.Matches, '#')
	if err != nil || maskedOverlap != strings.Repeat("#", len(overlap)) {
		t.Fatalf("MaskMatches legacy mask = %q, %v", maskedOverlap, err)
	}

	// MaskTextRanges validates ordering and bounds.
	if _, _, err := MaskTextRanges("abc", []text.Range{{Start: 2, End: 1}}, '█'); err == nil {
		t.Fatal("invalid reversed range accepted")
	}
	if _, _, err := MaskTextRanges("abc", []text.Range{{Start: 0, End: 2}, {Start: 1, End: 3}}, '█'); err == nil {
		t.Fatal("overlapping ranges accepted")
	}
	if got, changed, err := MaskTextRanges("a\r\nb", []text.Range{{Start: 0, End: 4}}, '#'); err != nil || !changed || got != "#\r\n#" {
		t.Fatalf("newline-preserving mask = %q changed=%v err=%v", got, changed, err)
	}
}

func TestSmartRedactQuotedCredentialFieldsAndEscapedQuotesFullOutput(t *testing.T) {
	rules := RedactRules{CredentialAssignments: true}
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "JSON double-quoted field name",
			input: `{"api_key":"demo-value"}`,
			want:  `{"api_key":` + strings.Repeat("█", len(`"demo-value"`)) + `}`,
		},
		{
			name:  "JSON single-quoted field name",
			input: `{'api_key':'demo-value'}`,
			want:  `{'api_key':` + strings.Repeat("█", len(`'demo-value'`)) + `}`,
		},
		{
			name:  "JSON quoted field name with spaces",
			input: `{ "api_key" : "demo-value" }`,
			want:  `{ "api_key" : ` + strings.Repeat("█", len(`"demo-value"`)) + ` }`,
		},
		{
			name:  "double-quoted value with escaped quote",
			input: `api_key="demo\"tail"`,
			want:  `api_key=` + strings.Repeat("█", len(`"demo\"tail"`)),
		},
		{
			name:  "single-quoted value with escaped quote",
			input: `password='demo\'tail'`,
			want:  `password=` + strings.Repeat("█", len(`'demo\'tail'`)),
		},
		{
			name:  "plain assignment",
			input: `api_key=demo-value`,
			want:  `api_key=` + strings.Repeat("█", len(`demo-value`)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, res, err := RedactString(tc.input, rules)
			if err != nil {
				t.Fatalf("RedactString: %v", err)
			}
			if res.Total() != 1 || res.Counts[RedactRuleCredentialAssignments] != 1 {
				t.Fatalf("result = %+v, want 1 credential match", res)
			}
			if got != tc.want {
				t.Fatalf("redacted output = %q, want %q", got, tc.want)
			}
			for _, leaked := range []string{"demo-value", "tail"} {
				if strings.Contains(got, leaked) {
					t.Fatalf("redacted output still contains %q: %q", leaked, got)
				}
			}
		})
	}
}

func TestStabilityRedactionCandidateLimit(t *testing.T) {
	for _, input := range []string{strings.Repeat("password=\"\"\n", MaxSmartRedactMatches+1) + "password=last", strings.Repeat("10:20:30 info\n", MaxSmartRedactMatches+1) + "2001:db8::2"} {
		out, _, err := RedactString(input, RedactRules{CredentialAssignments: true, IP: true})
		if !errors.Is(err, ErrRedactTooManyMatches) || out != "" {
			t.Errorf("scan returned partial result, len=%d error=%v", len(out), err)
		}
	}
}
