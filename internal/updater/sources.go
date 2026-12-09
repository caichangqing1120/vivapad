package updater

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/update"
)

const (
	SourceGitHub = "github"
	SourceCNB    = "cnb"

	GitHubReleaseDownloadPrefix = "https://github.com/caichangqing1120/vivapad/releases/download/"
	CNBReleaseDownloadPrefix    = "https://cnb.cool/caichangqing1120/vivapad/-/releases/download/"

	DefaultFeedAttemptTimeout = 12 * time.Second
)

// NormalizeSource returns SourceCNB for "cnb" and SourceGitHub otherwise.
func NormalizeSource(source string) string {
	if source == SourceCNB {
		return SourceCNB
	}
	return SourceGitHub
}

// SourceEndpoint configures one signed update feed mirror and its release asset prefix.
type SourceEndpoint struct {
	Name                  string
	FeedURL               string
	ReleaseDownloadPrefix string
	HTTP                  *http.Client
}

// SourceOptions configures multi-source automatic failover for an Engine.
type SourceOptions struct {
	Endpoints      []SourceEndpoint
	AttemptTimeout time.Duration
}

type sourceRuntime struct {
	name                  string
	feedURL               string
	releaseDownloadPrefix string
	http                  *http.Client
	client                *update.Client
}

func parsePublicKeyList(publicKey string) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	for _, encoded := range strings.Split(publicKey, ",") {
		encoded = strings.TrimSpace(encoded)
		if encoded == "" {
			continue
		}
		key, err := update.ParsePublicKey(encoded)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil, ErrNotConfigured
	}
	return keys, nil
}

func defaultStreamingHTTPClient() *http.Client {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok || base == nil {
		return &http.Client{}
	}
	tr := base.Clone()
	tr.DialContext = (&net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	tr.TLSHandshakeTimeout = 10 * time.Second
	tr.ResponseHeaderTimeout = 15 * time.Second
	return &http.Client{Transport: tr}
}

// NewForChannelWithSource constructs an Engine configured with ordered [primary, fallback] endpoints.
func NewForChannelWithSource(configDir, current, installedChannel, channel, publicKey string, endpoints []SourceEndpoint, httpClient *http.Client) (*Engine, error) {
	return NewForChannelWithSources(configDir, current, installedChannel, channel, publicKey, httpClient, SourceOptions{
		Endpoints: endpoints,
	})
}

// NewForChannelWithSources constructs an Engine with ordered endpoints and optional per-attempt timeout.
func NewForChannelWithSources(configDir, current, installedChannel, channel, publicKey string, httpClient *http.Client, opts SourceOptions) (*Engine, error) {
	if configDir == "" || channel == "" || publicKey == "" || len(opts.Endpoints) == 0 {
		return nil, ErrNotConfigured
	}
	if channel != "stable" && channel != "beta" {
		return nil, ErrNotConfigured
	}
	keys, err := parsePublicKeyList(publicKey)
	if err != nil {
		return nil, err
	}
	crossChannel := installedChannel != channel
	compareVersion := current
	if crossChannel {
		compareVersion = "0.0.0"
	}

	fallbackHTTP := httpClient
	if fallbackHTTP == nil {
		fallbackHTTP = defaultStreamingHTTPClient()
	}

	sources := make([]sourceRuntime, 0, len(opts.Endpoints))
	knownPrefixes := []string{GitHubReleaseDownloadPrefix, CNBReleaseDownloadPrefix}
	for _, ep := range opts.Endpoints {
		if strings.TrimSpace(ep.FeedURL) == "" {
			return nil, ErrNotConfigured
		}
		epHTTP := ep.HTTP
		if epHTTP == nil {
			epHTTP = fallbackHTTP
		}
		prefix := ep.ReleaseDownloadPrefix
		if prefix == "" {
			prefix = inferReleaseDownloadPrefix(ep.FeedURL)
		} else {
			norm := normalizeHTTPSPrefix(prefix)
			if norm == "" {
				return nil, update.ErrInsecureURL
			}
			prefix = norm
		}
		if prefix != "" && !slices.Contains(knownPrefixes, prefix) {
			knownPrefixes = append(knownPrefixes, prefix)
		}
		name := ep.Name
		if name == "" {
			name = inferSourceName(ep.FeedURL)
		}
		client, err := update.New(update.Config{
			FeedURL:    ep.FeedURL,
			PublicKeys: keys,
			App:        AppID,
			Channel:    channel,
			Current:    compareVersion,
			HTTP:       epHTTP,
		})
		if err != nil {
			return nil, err
		}
		sources = append(sources, sourceRuntime{
			name:                  name,
			feedURL:               ep.FeedURL,
			releaseDownloadPrefix: prefix,
			http:                  epHTTP,
			client:                client,
		})
	}
	slices.SortFunc(knownPrefixes, func(a, b string) int {
		return cmp.Compare(len(b), len(a))
	})

	attemptTimeout := opts.AttemptTimeout
	if attemptTimeout <= 0 {
		attemptTimeout = DefaultFeedAttemptTimeout
	}

	return &Engine{
		client:         sources[0].client,
		http:           sources[0].http,
		feedURL:        sources[0].feedURL,
		sources:        sources,
		knownPrefixes:  knownPrefixes,
		attemptTimeout: attemptTimeout,
		current:        current,
		channel:        channel,
		crossChannel:   crossChannel,
		dir:            filepath.Join(configDir, "updates"),
		installed:      installedPayload,
		install:        update.Install,
		managed:        managedByPackageManager,
		managedInfo:    detectPackageManager,
	}, nil
}

// SetAttemptTimeout overrides the per-source feed check timeout (primarily for tests).
func (engine *Engine) SetAttemptTimeout(timeout time.Duration) {
	if engine != nil && timeout > 0 {
		engine.attemptTimeout = timeout
	}
}

// SourceNames returns the ordered source names configured on this Engine.
func (engine *Engine) SourceNames() []string {
	if engine == nil {
		return nil
	}
	active := engine.activeSources()
	names := make([]string, len(active))
	for i, src := range active {
		names[i] = src.name
	}
	return names
}

func (engine *Engine) effectiveAttemptTimeout() time.Duration {
	if engine != nil && engine.attemptTimeout > 0 {
		return engine.attemptTimeout
	}
	return DefaultFeedAttemptTimeout
}

func (engine *Engine) activeSources() []sourceRuntime {
	if len(engine.sources) > 0 {
		return engine.sources
	}
	if engine.client != nil {
		return []sourceRuntime{{
			name:                  inferSourceName(engine.feedURL),
			feedURL:               engine.feedURL,
			releaseDownloadPrefix: inferReleaseDownloadPrefix(engine.feedURL),
			http:                  engine.http,
			client:                engine.client,
		}}
	}
	return nil
}

func inferSourceName(feedURL string) string {
	parsed, err := url.Parse(feedURL)
	if err == nil && strings.EqualFold(parsed.Host, "cnb.cool") {
		return SourceCNB
	}
	return SourceGitHub
}

func inferReleaseDownloadPrefix(feedURL string) string {
	parsed, err := url.Parse(feedURL)
	if err != nil || parsed.Scheme != "https" {
		return ""
	}
	if owner, repo, ok := parseGitHubFeedRepo(feedURL); ok {
		return "https://github.com/" + owner + "/" + repo + "/releases/download/"
	}
	if owner, repo, ok := parseCNBFeedRepo(feedURL); ok {
		return "https://cnb.cool/" + owner + "/" + repo + "/-/releases/download/"
	}
	return ""
}

func parseCNBFeedRepo(feedURL string) (owner, repo string, ok bool) {
	parsed, err := url.Parse(feedURL)
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, "cnb.cool") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 4 || parts[0] == "" || parts[1] == "" || parts[2] != "-" || parts[3] != "releases" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func normalizeHTTPSPrefix(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return ""
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	parsed, err := url.Parse(prefix)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return ""
	}
	return prefix
}

func isSafeReleaseSegment(segment string, isFilename bool) bool {
	if segment == "" || segment == "." || segment == ".." {
		return false
	}
	if !checkSegmentChars(segment, isFilename) {
		return false
	}
	unescaped, err := url.PathUnescape(segment)
	if err != nil || unescaped == "" || unescaped == "." || unescaped == ".." {
		return false
	}
	return checkSegmentChars(unescaped, isFilename)
}

func checkSegmentChars(s string, isFilename bool) bool {
	if strings.Contains(s, "..") || strings.ContainsAny(s, "/\\?#\x00") {
		return false
	}
	if isFilename && strings.ContainsAny(s, ":*\"<>|") {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// RewriteReleaseDownloadURL maps an HTTPS release asset URL matching any known
// release download prefix (<prefix>/<tag>/<filename>) onto targetPrefix,
// validating <tag> and <filename> against path traversal and non-HTTPS schemes.
func RewriteReleaseDownloadURL(rawURL, targetPrefix string, extraKnownPrefixes ...string) (string, error) {
	parsedRaw, err := url.Parse(rawURL)
	if err != nil || parsedRaw.Scheme != "https" || parsedRaw.Host == "" || parsedRaw.User != nil || parsedRaw.RawQuery != "" || parsedRaw.Fragment != "" {
		return "", fmt.Errorf("%w: invalid release asset URL %q", update.ErrInsecureURL, rawURL)
	}
	if targetPrefix == "" {
		return rawURL, nil
	}
	normTarget := normalizeHTTPSPrefix(targetPrefix)
	if normTarget == "" {
		return "", fmt.Errorf("%w: invalid target release prefix %q", update.ErrInsecureURL, targetPrefix)
	}

	prefixes := make([]string, 0, 3+len(extraKnownPrefixes))
	addPrefix := func(p string) {
		if norm := normalizeHTTPSPrefix(p); norm != "" && !slices.Contains(prefixes, norm) {
			prefixes = append(prefixes, norm)
		}
	}
	addPrefix(normTarget)
	addPrefix(GitHubReleaseDownloadPrefix)
	addPrefix(CNBReleaseDownloadPrefix)
	for _, extra := range extraKnownPrefixes {
		addPrefix(extra)
	}
	slices.SortFunc(prefixes, func(a, b string) int {
		return cmp.Compare(len(b), len(a))
	})

	matchedPrefix := ""
	for _, p := range prefixes {
		if strings.HasPrefix(rawURL, p) {
			matchedPrefix = p
			break
		}
	}
	if matchedPrefix == "" {
		return "", fmt.Errorf("%w: asset URL %q does not match any trusted release prefix", update.ErrManifest, rawURL)
	}
	remainder := strings.TrimPrefix(rawURL, matchedPrefix)
	parts := strings.Split(remainder, "/")
	if len(parts) != 2 {
		return "", fmt.Errorf("%w: asset URL %q must match <tag>/<filename>", update.ErrManifest, rawURL)
	}
	tag, filename := parts[0], parts[1]
	if !isSafeReleaseSegment(tag, false) || !isSafeReleaseSegment(filename, true) {
		return "", fmt.Errorf("%w: unsafe release tag or filename in %q", update.ErrManifest, rawURL)
	}
	rewritten := normTarget + tag + "/" + filename
	parsedOut, err := url.Parse(rewritten)
	if err != nil || parsedOut.Scheme != "https" || parsedOut.Host == "" {
		return "", fmt.Errorf("%w: invalid rewritten URL %q", update.ErrInsecureURL, rewritten)
	}
	return rewritten, nil
}

func (engine *Engine) rewriteURLForSource(rawURL string, src sourceRuntime) (string, error) {
	if src.releaseDownloadPrefix == "" {
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			return "", fmt.Errorf("%w: %q", update.ErrInsecureURL, rawURL)
		}
		return rawURL, nil
	}
	return RewriteReleaseDownloadURL(rawURL, src.releaseDownloadPrefix, engine.knownPrefixes...)
}

func (engine *Engine) rewriteAssetForSource(asset update.Asset, src sourceRuntime) (update.Asset, error) {
	rewrittenURL, err := engine.rewriteURLForSource(asset.URL, src)
	if err != nil {
		return update.Asset{}, err
	}
	asset.URL = rewrittenURL
	if len(asset.Patches) > 0 {
		patches := make([]update.Patch, len(asset.Patches))
		for i, p := range asset.Patches {
			pURL, pErr := engine.rewriteURLForSource(p.URL, src)
			if pErr != nil {
				return update.Asset{}, pErr
			}
			p.URL = pURL
			patches[i] = p
		}
		asset.Patches = patches
	}
	return asset, nil
}

func (engine *Engine) rewritePatchForSource(patch update.Patch, src sourceRuntime) (update.Patch, error) {
	rewrittenURL, err := engine.rewriteURLForSource(patch.URL, src)
	if err != nil {
		return update.Patch{}, err
	}
	patch.URL = rewrittenURL
	return patch, nil
}

func orderedSourcesFromHit(sources []sourceRuntime, hitIndex int) []sourceRuntime {
	if len(sources) <= 1 || hitIndex <= 0 || hitIndex >= len(sources) {
		return slices.Clone(sources)
	}
	ordered := make([]sourceRuntime, 0, len(sources))
	ordered = append(ordered, sources[hitIndex])
	for i, src := range sources {
		if i != hitIndex {
			ordered = append(ordered, src)
		}
	}
	return ordered
}

func joinSourceErrors(stage string, sources []sourceRuntime, errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}
	if len(errs) == 2 && len(sources) >= 2 {
		return fmt.Errorf("update %s failed on %s (%w) and %s (%w)", stage, sources[0].name, errs[0], sources[1].name, errs[1])
	}
	var parts []string
	var validErrs []any
	for i, err := range errs {
		name := "source"
		if i < len(sources) && sources[i].name != "" {
			name = sources[i].name
		}
		parts = append(parts, name+" (%w)")
		validErrs = append(validErrs, err)
	}
	return fmt.Errorf("update "+stage+" failed on "+strings.Join(parts, ", "), validErrs...)
}

func releaseTagForVersion(version string) string {
	tag := version
	if !strings.HasPrefix(tag, "v") && !strings.Contains(tag, "-beta.") {
		tag = "v" + tag
	}
	return tag
}

func releasePageForSource(feedURL, version string) string {
	if version == "" {
		return ""
	}
	tag := releaseTagForVersion(version)
	if owner, repo, ok := parseGitHubFeedRepo(feedURL); ok {
		return "https://github.com/" + owner + "/" + repo + "/releases/tag/" + tag
	}
	if owner, repo, ok := parseCNBFeedRepo(feedURL); ok {
		return "https://cnb.cool/" + owner + "/" + repo + "/-/releases/tag/" + tag
	}
	return ""
}

func (engine *Engine) populateCandidateNotesFromSources(ctx context.Context, candidate *Candidate, ordered []sourceRuntime) {
	if candidate == nil {
		return
	}
	if len(ordered) == 0 {
		engine.populateCandidateNotes(ctx, candidate)
		return
	}
	if page := releasePageForSource(ordered[0].feedURL, candidate.version); page != "" {
		candidate.releasePageURL = page
	}
	timeout := min(notesFetchTimeout, engine.effectiveAttemptTimeout())
	if candidate.notesURL != "" {
		if strings.HasSuffix(strings.ToLower(candidate.notesURL), ".md") {
			for _, src := range ordered {
				if ctx.Err() != nil {
					return
				}
				targetURL, err := engine.rewriteURLForSource(candidate.notesURL, src)
				if err != nil {
					continue
				}
				md, err := fetchHTTPSStringWithClient(ctx, src.http, timeout, targetURL, "", maxNotesMarkdownBytes)
				if err == nil && strings.TrimSpace(md) != "" {
					candidate.notesMarkdown = md
					if page := releasePageForSource(src.feedURL, candidate.version); page != "" && candidate.releasePageURL == "" {
						candidate.releasePageURL = page
					}
					return
				}
			}
		} else if candidate.releasePageURL == "" {
			candidate.releasePageURL = candidate.notesURL
		}
	}
	if ctx.Err() != nil {
		return
	}
	// Fallback to GitHub Releases API if any configured source is a GitHub feed.
	for _, src := range ordered {
		if owner, repo, ok := parseGitHubFeedRepo(src.feedURL); ok && candidate.version != "" {
			tag := releaseTagForVersion(candidate.version)
			apiURL := "https://api.github.com/repos/" + owner + "/" + repo + "/releases/tags/" + url.PathEscape(tag)
			raw, err := fetchHTTPSStringWithClient(ctx, src.http, timeout, apiURL, "application/vnd.github+json", maxNotesMarkdownBytes)
			if err == nil && raw != "" {
				var payload struct {
					Body    string `json:"body"`
					HTMLURL string `json:"html_url"`
				}
				if json.Unmarshal([]byte(raw), &payload) == nil {
					if strings.TrimSpace(payload.Body) != "" {
						candidate.notesMarkdown = payload.Body
					}
					if strings.HasPrefix(payload.HTMLURL, "https://") && candidate.releasePageURL == "" {
						candidate.releasePageURL = payload.HTMLURL
					}
				}
			}
			return
		}
	}
}

func fetchHTTPSStringWithClient(parent context.Context, hc *http.Client, timeout time.Duration, rawURL, accept string, limit int64) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", io.ErrUnexpectedEOF
	}
	if timeout <= 0 {
		timeout = notesFetchTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "vivapad-updater/1")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", io.ErrUnexpectedEOF
	}
	if resp.Request != nil && resp.Request.URL != nil && resp.Request.URL.Scheme != "https" {
		return "", io.ErrUnexpectedEOF
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", err
	}
	return string(data), nil
}
