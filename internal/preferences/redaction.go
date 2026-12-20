package preferences

// RedactionRules selects which sensitive-data categories the local smart
// redactor detects. Every rule is opt-in; the feature itself is off by default.
type RedactionRules struct {
	BearerJWT             bool `json:"bearer_jwt"`
	CredentialAssignments bool `json:"credential_assignments"`
	IP                    bool `json:"ip"`
	Email                 bool `json:"email"`
	Phone                 bool `json:"phone"`
}

// Any reports whether at least one detection rule is enabled.
func (r RedactionRules) Any() bool {
	return r.BearerJWT || r.CredentialAssignments || r.IP || r.Email || r.Phone
}

// RedactionConfig is the persisted configuration for local smart redaction.
// Enabled defaults to false: when disabled VivaPad performs zero scanning and
// exposes no smart-redaction UI.
type RedactionConfig struct {
	Enabled bool           `json:"enabled"`
	Rules   RedactionRules `json:"rules"`
}

// DefaultRedaction returns the safe default: disabled, with conservative
// high-confidence rules preselected for when the user opts in.
func DefaultRedaction() RedactionConfig {
	return RedactionConfig{
		Enabled: false,
		Rules: RedactionRules{
			BearerJWT:             true,
			CredentialAssignments: true,
		},
	}
}
