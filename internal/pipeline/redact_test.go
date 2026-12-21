package pipeline

import (
	"strings"
	"testing"

	"vivapad/internal/document"
)

func TestPipelineRedactStageRequiresEnableAndRules(t *testing.T) {
	src := "mail alice@example.com host 192.168.1.10\n"
	if _, err := Execute(src, "redact"); err == nil || !strings.Contains(err.Error(), "enabled") {
		t.Fatalf("default Execute redact error = %v, want disabled error", err)
	}
	disabled := RedactOptions{Enabled: false, Rules: document.RedactRules{Email: true}}
	if _, err := ExecuteWithRedact(src, "redact", disabled); err == nil || !strings.Contains(err.Error(), "enabled") {
		t.Fatalf("disabled redact error = %v, want enabled error", err)
	}
	noRules := RedactOptions{Enabled: true}
	if _, err := ExecuteWithRedact(src, "redact", noRules); err == nil || !strings.Contains(err.Error(), "at least one") {
		t.Fatalf("no-rule redact error = %v, want rule error", err)
	}
	enabled := RedactOptions{Enabled: true, Rules: document.RedactRules{Email: true, IP: true}}
	res, err := ExecuteWithRedact(src, "redact | grep █", enabled)
	if err != nil {
		t.Fatalf("enabled redact: %v", err)
	}
	if strings.Contains(res.Output, "alice@example.com") || strings.Contains(res.Output, "192.168.1.10") {
		t.Fatalf("redact stage leaked secrets: %q", res.Output)
	}
	if !strings.Contains(res.Output, "mail ") || !strings.Contains(res.Output, " host ") {
		t.Fatalf("redact stage changed non-sensitive text: %q", res.Output)
	}
}

func TestPipelineRedactQuotedCredentialFieldsFullOutput(t *testing.T) {
	src := `{"api_key":"demo-value"}` + "\n" + `api_key="demo\"tail"` + "\n"
	opts := RedactOptions{Enabled: true, Rules: document.RedactRules{CredentialAssignments: true}}
	res, err := ExecuteWithRedact(src, "redact", opts)
	if err != nil {
		t.Fatalf("redact pipeline: %v", err)
	}
	want := `{"api_key":` + strings.Repeat("█", len(`"demo-value"`)) + "}\n" +
		`api_key=` + strings.Repeat("█", len(`"demo\"tail"`)) + "\n"
	if res.Output != want {
		t.Fatalf("redacted pipeline output = %q, want %q", res.Output, want)
	}
	for _, leaked := range []string{"demo-value", "tail"} {
		if strings.Contains(res.Output, leaked) {
			t.Fatalf("redacted pipeline output leaked %q: %q", leaked, res.Output)
		}
	}
}

func TestStabilityPipelineRedactCandidateLimit(t *testing.T) {
	s := strings.Repeat("password=\"\" ", document.MaxSmartRedactMatches+1) + "password=last"
	_, err := ExecuteWithRedact(s, "redact", RedactOptions{Enabled: true, Rules: document.RedactRules{CredentialAssignments: true}})
	if err == nil {
		t.Fatal("pipeline produced partial redaction")
	}
}
