package buildinfo

import (
	"bytes"
	"crypto/ed25519"
	"os"
	"strings"
	"testing"

	"github.com/vivaui/viva/update"
)

func TestStableUpdateKeyAndIndependentChannels(t *testing.T) {
	if _, err := update.ParsePublicKey(StablePublicKey); err != nil {
		t.Fatalf("stable public key: %v", err)
	}
	if configured := os.Getenv("VIVAPAD_UPDATE_PUBLIC_KEY"); configured != "" {
		pinned, _ := update.ParsePublicKey(StablePublicKey)
		found := false
		for _, key := range checkedPublicKeys(t, configured) {
			found = found || bytes.Equal(key, pinned)
		}
		if !found {
			t.Fatal("stable build keys do not include the pinned stable signing key")
		}
	}
	if Channel == "development" {
		if url, key := UpdateSource("stable"); url != "" || key != "" {
			t.Fatal("development build unexpectedly enabled updates")
		}
		return
	}
	if Channel == "stable" {
		checkedPublicKeys(t, BetaPublicKey)
	}
	stableURL, stableKey := UpdateSource("stable")
	betaURL, betaKey := UpdateSource("beta")
	if stableURL == betaURL || stableKey == betaKey || stableURL == "" || betaURL == "" {
		t.Fatal("update channels share a feed or a signing key")
	}
	if FeedURL == StableFeedURL || FeedURL == BetaFeedURL {
		for _, ch := range []string{"stable", "beta"} {
			eps, keys := UpdateEndpoints(ch, SourceCNB)
			if len(eps) != 2 || eps[0].Source != SourceCNB || eps[1].Source != SourceGitHub || keys == "" {
				t.Fatalf("UpdateEndpoints(%q, %q) = %+v, keys=%q; want [cnb, github]", ch, SourceCNB, eps, keys)
			}
		}
	}
}

func checkedPublicKeys(t *testing.T, encoded string) []ed25519.PublicKey {
	t.Helper()
	var keys []ed25519.PublicKey
	for _, part := range strings.Split(encoded, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		key, err := update.ParsePublicKey(part)
		if err != nil {
			t.Fatalf("invalid update public key: %v", err)
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		t.Fatal("missing update public keys")
	}
	return keys
}

func TestUpdateSourcePreservesKeyLists(t *testing.T) {
	oldChannel, oldFeed, oldKey, oldBetaKey := Channel, FeedURL, PublicKey, BetaPublicKey
	t.Cleanup(func() {
		Channel, FeedURL, PublicKey, BetaPublicKey = oldChannel, oldFeed, oldKey, oldBetaKey
	})
	for _, channel := range []string{"stable", "beta"} {
		t.Run(channel, func(t *testing.T) {
			Channel, FeedURL = channel, "https://example.invalid/"+channel+"/latest.json"
			PublicKey, BetaPublicKey = "primary,backup", "beta-primary,beta-backup"
			if url, keys := UpdateSource(channel); url != FeedURL || keys != PublicKey {
				t.Fatalf("current source = %q, %q", url, keys)
			}
			if channel == "stable" {
				if url, keys := UpdateSource("beta"); url != BetaFeedURL || keys != BetaPublicKey {
					t.Fatalf("beta source = %q, %q", url, keys)
				}
			}
		})
	}
}

func TestUpdateEndpointsOrderingAndDevelopmentGuard(t *testing.T) {
	oldChannel, oldFeed, oldKey, oldBetaKey := Channel, FeedURL, PublicKey, BetaPublicKey
	t.Cleanup(func() {
		Channel, FeedURL, PublicKey, BetaPublicKey = oldChannel, oldFeed, oldKey, oldBetaKey
	})

	Channel = "development"
	if eps, keys := UpdateEndpoints("stable", SourceGitHub); len(eps) != 0 || keys != "" {
		t.Fatalf("development build returned endpoints: %+v, %q", eps, keys)
	}

	Channel, FeedURL = "stable", StableFeedURL
	PublicKey, BetaPublicKey = StablePublicKey, "beta-key"

	// Empty and "github" both default to [GitHub, CNB].
	for _, pref := range []string{"", SourceGitHub, "unknown"} {
		eps, keys := UpdateEndpoints("stable", pref)
		if keys != StablePublicKey || len(eps) != 2 {
			t.Fatalf("UpdateEndpoints(stable, %q) = %+v, %q", pref, eps, keys)
		}
		if eps[0].Source != SourceGitHub || eps[0].FeedURL != StableFeedURL || eps[0].ReleaseDownloadPrefix != GitHubReleaseDownloadPrefix {
			t.Fatalf("primary endpoint mismatch for %q: %+v", pref, eps[0])
		}
		if eps[1].Source != SourceCNB || eps[1].FeedURL != CNBStableFeedURL || eps[1].ReleaseDownloadPrefix != CNBReleaseDownloadPrefix {
			t.Fatalf("fallback endpoint mismatch for %q: %+v", pref, eps[1])
		}
	}

	// "cnb" prioritizes [CNB, GitHub] for both stable and beta channels.
	cnbStable, keys := UpdateEndpoints("stable", SourceCNB)
	if keys != StablePublicKey || len(cnbStable) != 2 || cnbStable[0].Source != SourceCNB || cnbStable[0].FeedURL != CNBStableFeedURL || cnbStable[1].Source != SourceGitHub || cnbStable[1].FeedURL != StableFeedURL {
		t.Fatalf("CNB stable endpoints = %+v, %q", cnbStable, keys)
	}
	cnbBeta, betaKeys := UpdateEndpoints("beta", SourceCNB)
	if betaKeys != "beta-key" || len(cnbBeta) != 2 || cnbBeta[0].Source != SourceCNB || cnbBeta[0].FeedURL != CNBBetaFeedURL || cnbBeta[1].Source != SourceGitHub || cnbBeta[1].FeedURL != BetaFeedURL {
		t.Fatalf("CNB beta endpoints = %+v, %q", cnbBeta, betaKeys)
	}

	// Custom test FeedURL keeps single endpoint without inventing a mirror URL.
	FeedURL = "https://example.invalid/custom/latest.json"
	custom, customKeys := UpdateEndpoints("stable", SourceCNB)
	if customKeys != StablePublicKey || len(custom) != 1 || custom[0].FeedURL != FeedURL {
		t.Fatalf("custom feed endpoints = %+v, %q", custom, customKeys)
	}
}
