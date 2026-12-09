package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/update"
)

const (
	maxNotesMarkdownBytes = 64 << 10
	notesFetchTimeout     = 3 * time.Second
)

var (
	reInlineCode    = regexp.MustCompile("`([^`]*)`")
	reMarkdownBold  = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reCodePathParen = regexp.MustCompile(`\s*[（(][^）)]*(?:/|\.go|\.cjs|\.yaml|\.json|\.rb|internal|cmd|tools)[^）)]*[）)]`)
)

// NewCandidateForTest builds an in-memory Candidate for UI and layout tests.
func NewCandidateForTest(version, patchFrom string, patchSize, fullSize int64, notesMarkdown, notesURL string) *Candidate {
	c := &Candidate{
		version:       version,
		notesURL:      notesURL,
		notesMarkdown: notesMarkdown,
	}
	c.full.Size = fullSize
	c.patch.FromVersion = patchFrom
	c.patch.Size = patchSize
	return c
}

// NewPreparedForTest builds a Prepared handle backed by payloadDir so UI state tests can verify Close cleanup.
func NewPreparedForTest(payloadDir string) *Prepared {
	return &Prepared{
		options: update.InstallOptions{Payload: payloadDir},
	}
}

// NotesURL returns an HTTPS release notes page URL when available.
func (candidate *Candidate) NotesURL() string {
	if candidate == nil {
		return ""
	}
	if candidate.releasePageURL != "" {
		return candidate.releasePageURL
	}
	return candidate.notesURL
}

// NotesMarkdown returns the raw release notes markdown fetched with the feed, if any.
func (candidate *Candidate) NotesMarkdown() string {
	if candidate == nil {
		return ""
	}
	return candidate.notesMarkdown
}

// SummaryBullets extracts concise, human-friendly release highlights in the requested UI language.
func (candidate *Candidate) SummaryBullets(chinese bool, maxItems int) []string {
	if candidate == nil {
		return nil
	}
	return SummarizeReleaseNotes(candidate.notesMarkdown, chinese, maxItems)
}

// SummarizeReleaseNotes distills bilingual or single-language release notes markdown
// into at most maxItems concise one-line overview bullets.
func SummarizeReleaseNotes(markdown string, chinese bool, maxItems int) []string {
	if maxItems <= 0 || strings.TrimSpace(markdown) == "" {
		return nil
	}
	section := selectLanguageSection(markdown, chinese)
	lines := strings.Split(strings.ReplaceAll(section, "\r\n", "\n"), "\n")
	out := make([]string, 0, maxItems)
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		bullet := ""
		switch {
		case strings.HasPrefix(trimmed, "- "):
			bullet = strings.TrimSpace(trimmed[2:])
		case strings.HasPrefix(trimmed, "* "):
			bullet = strings.TrimSpace(trimmed[2:])
		case strings.HasPrefix(trimmed, "• "):
			bullet = strings.TrimSpace(strings.TrimPrefix(trimmed, "• "))
		default:
			continue
		}
		cleaned := cleanReleaseBullet(bullet, chinese)
		if cleaned == "" {
			continue
		}
		out = append(out, cleaned)
		if len(out) >= maxItems {
			break
		}
	}
	return out
}

func selectLanguageSection(markdown string, chinese bool) string {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	zhStart, enStart := -1, -1
	for i, line := range lines {
		h := strings.TrimSpace(line)
		lower := strings.ToLower(h)
		if strings.HasPrefix(h, "## ") {
			title := strings.TrimSpace(h[3:])
			ltitle := strings.ToLower(title)
			if strings.Contains(title, "中文") || ltitle == "zh" || ltitle == "zh-cn" {
				zhStart = i + 1
			} else if strings.Contains(ltitle, "english") || ltitle == "en" {
				enStart = i + 1
			}
		} else if strings.HasPrefix(lower, "# ") {
			continue
		}
	}
	if chinese && zhStart >= 0 {
		end := len(lines)
		if enStart > zhStart {
			end = enStart - 1
		}
		return strings.Join(lines[zhStart:end], "\n")
	}
	if !chinese && enStart >= 0 {
		end := len(lines)
		if zhStart > enStart {
			end = zhStart - 1
		}
		return strings.Join(lines[enStart:end], "\n")
	}
	return markdown
}

func cleanReleaseBullet(s string, chinese bool) string {
	s = reMarkdownBold.ReplaceAllString(s, "$1")
	s = reInlineCode.ReplaceAllString(s, "$1")
	s = reCodePathParen.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Keep concise summary clause before verbose colon/semicolon/comma detail when long.
	maxRunes := 68
	if chinese {
		maxRunes = 28
	}
	if utf8.RuneCountInString(s) > maxRunes {
		for _, sep := range []string{"：", "；", "，", "; ", ", ", " — ", " ("} {
			if idx := strings.Index(s, sep); idx > 0 {
				prefix := strings.TrimSpace(s[:idx])
				minKeep := 10
				if !chinese {
					minKeep = 22
				}
				if utf8.RuneCountInString(prefix) >= minKeep {
					s = prefix
					break
				}
			}
		}
	}
	s = strings.TrimRight(s, "。；;，, ")
	if utf8.RuneCountInString(s) > maxRunes {
		var b strings.Builder
		n := 0
		for _, r := range s {
			if n >= maxRunes-1 {
				break
			}
			b.WriteRune(r)
			n++
		}
		s = strings.TrimSpace(b.String()) + "…"
	}
	return s
}

func (engine *Engine) populateCandidateNotes(ctx context.Context, candidate *Candidate) {
	if candidate == nil {
		return
	}
	tag := engine.resolveCandidateReleaseTag(candidate)
	if page := releasePageForSourceTag(engine.feedURL, tag); page != "" {
		candidate.releasePageURL = page
	}
	if candidate.notesURL != "" {
		if strings.HasSuffix(strings.ToLower(candidate.notesURL), ".md") {
			if md, err := engine.fetchHTTPSString(ctx, candidate.notesURL, "", maxNotesMarkdownBytes); err == nil && strings.TrimSpace(md) != "" {
				candidate.notesMarkdown = md
				return
			}
		} else if candidate.releasePageURL == "" {
			candidate.releasePageURL = candidate.notesURL
		}
	}
	if owner, repo, isGitHub := parseGitHubFeedRepo(engine.feedURL); isGitHub && tag != "" {
		apiURL := "https://api.github.com/repos/" + owner + "/" + repo + "/releases/tags/" + url.PathEscape(tag)
		raw, err := engine.fetchHTTPSString(ctx, apiURL, "application/vnd.github+json", maxNotesMarkdownBytes)
		if err == nil && raw != "" {
			var payload struct {
				Body    string `json:"body"`
				HTMLURL string `json:"html_url"`
			}
			if json.Unmarshal([]byte(raw), &payload) == nil {
				if strings.TrimSpace(payload.Body) != "" {
					candidate.notesMarkdown = payload.Body
				}
				if parsedPage, err := url.Parse(payload.HTMLURL); err == nil && parsedPage.Scheme == "https" && parsedPage.Host != "" && parsedPage.User == nil {
					candidate.releasePageURL = payload.HTMLURL
				}
			}
		}
	}
}

func (engine *Engine) fetchHTTPSString(parent context.Context, rawURL, accept string, limit int64) (string, error) {
	var hc *http.Client
	if engine != nil {
		hc = engine.http
	}
	return fetchHTTPSStringWithClient(parent, hc, notesFetchTimeout, rawURL, accept, limit)
}

func parseGitHubFeedRepo(feedURL string) (owner, repo string, ok bool) {
	parsed, err := url.Parse(feedURL)
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, "github.com") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" || parts[2] != "releases" {
		return "", "", false
	}
	return parts[0], parts[1], true
}
