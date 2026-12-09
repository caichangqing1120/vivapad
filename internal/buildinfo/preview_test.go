//go:build vivapad_preview

package buildinfo

import (
	"encoding/base64"
	"os"
	"testing"
)

func TestPreviewIdentity(t *testing.T) {
	if Version != "0.1.0-beta.5" || Channel != "beta" {
		t.Fatalf("preview identity = %q (%q), want 0.1.0-beta.5 (beta)", Version, Channel)
	}
	if FeedURL != "https://github.com/caichangqing1120/vivapad/releases/download/beta-channel/latest.json" {
		t.Fatalf("preview feed = %q", FeedURL)
	}
	key, err := base64.StdEncoding.DecodeString(PublicKey)
	if err != nil || len(key) != 32 {
		t.Fatalf("preview public key is not Ed25519: %v, %d bytes", err, len(key))
	}
	if configured := os.Getenv("VIVAPAD_BETA_UPDATE_PUBLIC_KEY"); configured != "" && PublicKey != configured {
		t.Fatal("preview binary public key differs from the beta signing key")
	}
	for _, ch := range []string{"beta", "stable"} {
		eps, keys := UpdateEndpoints(ch, SourceCNB)
		if len(eps) != 2 || eps[0].Source != SourceCNB || eps[1].Source != SourceGitHub || keys == "" {
			t.Fatalf("preview UpdateEndpoints(%q, %q) = %+v, keys=%q; want [cnb, github]", ch, SourceCNB, eps, keys)
		}
	}
}
