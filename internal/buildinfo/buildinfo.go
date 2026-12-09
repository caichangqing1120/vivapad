package buildinfo

const (
	SourceGitHub = "github"
	SourceCNB    = "cnb"

	StableFeedURL    = "https://github.com/caichangqing1120/vivapad/releases/latest/download/latest.json"
	BetaFeedURL      = "https://github.com/caichangqing1120/vivapad/releases/download/beta-channel/latest.json"
	CNBStableFeedURL = "https://cnb.cool/caichangqing1120/vivapad/-/releases/latest/download/latest.json"
	CNBBetaFeedURL   = "https://cnb.cool/caichangqing1120/vivapad/-/releases/download/beta-channel/latest.json"

	GitHubReleaseDownloadPrefix = "https://github.com/caichangqing1120/vivapad/releases/download/"
	CNBReleaseDownloadPrefix    = "https://cnb.cool/caichangqing1120/vivapad/-/releases/download/"

	StablePublicKey = "gZyVDus6Vt+Uvr2wij0eOBDVY9K4aVh+YV5MrtKv8R0="
)

var (
	Version       = "0.1.0"
	Commit        = "unknown"
	Channel       = "development"
	FeedURL       = ""
	PublicKey     = ""
	BetaPublicKey = ""
)

// FeedEndpoint describes one signed update feed source and its release asset prefix.
type FeedEndpoint struct {
	Source                string
	FeedURL               string
	ReleaseDownloadPrefix string
}

// NormalizeUpdateSource returns SourceCNB for "cnb" and SourceGitHub otherwise.
func NormalizeUpdateSource(source string) string {
	if source == SourceCNB {
		return SourceCNB
	}
	return SourceGitHub
}

// UpdateSource returns a feed URL and comma-separated Ed25519 public keys,
// with the primary key first and optional backup keys after it.
func UpdateSource(channel string) (string, string) {
	if Channel != "beta" && Channel != "stable" {
		return "", ""
	}
	switch channel {
	case Channel:
		return FeedURL, PublicKey
	case "stable":
		return StableFeedURL, StablePublicKey
	case "beta":
		return BetaFeedURL, BetaPublicKey
	default:
		return "", ""
	}
}

// UpdateEndpoints returns the ordered [primary, fallback] feed endpoints for
// channel and preferredSource ("github" or "cnb", defaulting to "github"),
// along with the comma-separated Ed25519 public keys.
func UpdateEndpoints(channel, preferredSource string) ([]FeedEndpoint, string) {
	primaryFeed, keys := UpdateSource(channel)
	if primaryFeed == "" || keys == "" {
		return nil, ""
	}
	var cnbFeed string
	switch primaryFeed {
	case StableFeedURL:
		cnbFeed = CNBStableFeedURL
	case BetaFeedURL:
		cnbFeed = CNBBetaFeedURL
	default:
		return []FeedEndpoint{{Source: SourceGitHub, FeedURL: primaryFeed}}, keys
	}
	gh := FeedEndpoint{
		Source:                SourceGitHub,
		FeedURL:               primaryFeed,
		ReleaseDownloadPrefix: GitHubReleaseDownloadPrefix,
	}
	cnb := FeedEndpoint{
		Source:                SourceCNB,
		FeedURL:               cnbFeed,
		ReleaseDownloadPrefix: CNBReleaseDownloadPrefix,
	}
	if NormalizeUpdateSource(preferredSource) == SourceCNB {
		return []FeedEndpoint{cnb, gh}, keys
	}
	return []FeedEndpoint{gh, cnb}, keys
}
