package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/update"
)

func TestRewriteReleaseDownloadURLSecurity(t *testing.T) {
	const (
		ghURL  = "https://github.com/caichangqing1120/vivapad/releases/download/v1.1.4/vivapad-1.1.4-darwin-arm64.zip"
		cnbURL = "https://cnb.cool/caichangqing1120/vivapad/-/releases/download/v1.1.4/vivapad-1.1.4-darwin-arm64.zip"
	)

	gotCNB, err := RewriteReleaseDownloadURL(ghURL, CNBReleaseDownloadPrefix)
	if err != nil || gotCNB != cnbURL {
		t.Fatalf("GitHub -> CNB = %q, %v; want %q", gotCNB, err, cnbURL)
	}
	gotGH, err := RewriteReleaseDownloadURL(cnbURL, GitHubReleaseDownloadPrefix)
	if err != nil || gotGH != ghURL {
		t.Fatalf("CNB -> GitHub = %q, %v; want %q", gotGH, err, ghURL)
	}

	betaNotesGH := "https://github.com/caichangqing1120/vivapad/releases/download/beta-channel/release-notes.md"
	betaNotesCNB := "https://cnb.cool/caichangqing1120/vivapad/-/releases/download/beta-channel/release-notes.md"
	if got, err := RewriteReleaseDownloadURL(betaNotesGH, CNBReleaseDownloadPrefix); err != nil || got != betaNotesCNB {
		t.Fatalf("beta notes rewrite = %q, %v; want %q", got, err, betaNotesCNB)
	}

	rejected := []struct {
		name, rawURL, target string
	}{
		{"http source", "http://github.com/caichangqing1120/vivapad/releases/download/v1.1.4/vivapad.zip", CNBReleaseDownloadPrefix},
		{"http target", ghURL, "http://cnb.cool/caichangqing1120/vivapad/-/releases/download/"},
		{"empty target", ghURL, ""},
		{"whitespace target", ghURL, "   "},
		{"userinfo source", "https://user:pass@github.com/caichangqing1120/vivapad/releases/download/v1.1.4/vivapad.zip", CNBReleaseDownloadPrefix},
		{"untrusted origin", "https://evil.example/caichangqing1120/vivapad/releases/download/v1.1.4/vivapad.zip", CNBReleaseDownloadPrefix},
		{"dotdot tag", "https://github.com/caichangqing1120/vivapad/releases/download/../vivapad.zip", CNBReleaseDownloadPrefix},
		{"encoded dotdot tag", "https://github.com/caichangqing1120/vivapad/releases/download/%2e%2e/vivapad.zip", CNBReleaseDownloadPrefix},
		{"encoded slash in filename", "https://github.com/caichangqing1120/vivapad/releases/download/v1.1.4/..%2fevil.zip", CNBReleaseDownloadPrefix},
		{"encoded backslash", "https://github.com/caichangqing1120/vivapad/releases/download/v1.1.4/sub%5cevil.zip", CNBReleaseDownloadPrefix},
		{"three segments", "https://github.com/caichangqing1120/vivapad/releases/download/v1.1.4/sub/vivapad.zip", CNBReleaseDownloadPrefix},
		{"one segment", "https://github.com/caichangqing1120/vivapad/releases/download/vivapad.zip", CNBReleaseDownloadPrefix},
		{"query string", ghURL + "?redirect=https://evil.example", CNBReleaseDownloadPrefix},
		{"trailing lone question mark", ghURL + "?", CNBReleaseDownloadPrefix},
		{"fragment", ghURL + "#frag", CNBReleaseDownloadPrefix},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := RewriteReleaseDownloadURL(tc.rawURL, tc.target); err == nil {
				t.Fatalf("unexpectedly accepted %q -> %q", tc.rawURL, got)
			} else if (tc.target == "" || strings.TrimSpace(tc.target) == "") && !errors.Is(err, update.ErrInsecureURL) {
				t.Fatalf("empty targetPrefix error = %v, want ErrInsecureURL", err)
			}
		})
	}

	eng := &Engine{}
	for _, badRaw := range []string{
		"https://token@example.com/vivapad.zip",
		"https://user:pass@example.com/vivapad.zip",
		"https://example.com/vivapad.zip#frag",
		"http://example.com/vivapad.zip",
	} {
		if got, err := eng.rewriteURLForSource(badRaw, sourceRuntime{}); err == nil || !errors.Is(err, update.ErrInsecureURL) {
			t.Fatalf("rewriteURLForSource(%q, emptyPrefix) = %q, %v; want ErrInsecureURL", badRaw, got, err)
		}
	}
}

type mirrorFaultConfig struct {
	feedStatus  int
	feedHang    bool
	badSig      bool
	notesStatus int
	patchStatus int
	patchDrop   bool
	fullStatus  int
	fullDrop    bool
}

type mirrorServerStats struct {
	feedHits  atomic.Int32
	notesHits atomic.Int32
	patchHits atomic.Int32
	fullHits  atomic.Int32
}

type dualMirrorFixture struct {
	ghServer, cnbServer *httptest.Server
	ghStats, cnbStats   mirrorServerStats
	ghFault, cnbFault   mirrorFaultConfig
	publicKey           string
	fullBytes           []byte
	patchBytes          []byte
	notesMarkdown       string
	installRoot         string
}

func newDualMirrorFixture(t *testing.T, withPatch bool, ghFault, cnbFault mirrorFaultConfig) *dualMirrorFixture {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	fix := &dualMirrorFixture{
		ghFault:       ghFault,
		cnbFault:      cnbFault,
		publicKey:     base64.StdEncoding.EncodeToString(pub),
		fullBytes:     bytes.Repeat([]byte("dual-source-signed-archive-payload-"), 4096),
		notesMarkdown: "## 中文\n- 支持 GitHub 与 CNB 双源自动回退\n\n## English\n- Added GitHub and CNB dual-source fallback\n",
		installRoot:   t.TempDir(),
	}
	if runtime.GOOS == "windows" {
		fix.fullBytes = portableZIP(t, "vivapad.exe", fix.fullBytes)
	}
	fix.patchBytes = patchFixture(t, "1.0.0", "1.1.0")
	if err := os.WriteFile(filepath.Join(fix.installRoot, "fixture"), []byte("base payload"), 0755); err != nil {
		t.Fatal(err)
	}

	format := update.FormatZIP
	ext := "zip"
	if runtime.GOOS == "linux" {
		format = update.FormatTarGz
		ext = "tar.gz"
	}
	fullFilename := fmt.Sprintf("vivapad-1.1.0-%s-%s.%s", runtime.GOOS, runtime.GOARCH, ext)
	patchFilename := fullFilename + ".1.0.0.patch"

	// The signed feed always embeds canonical GitHub URLs (just like production release.yml).
	canonicalBase := GitHubReleaseDownloadPrefix + "v1.1.0/"
	asset := update.Asset{
		OS:     runtime.GOOS,
		Arch:   runtime.GOARCH,
		Format: format,
		URL:    canonicalBase + fullFilename,
		Size:   int64(len(fix.fullBytes)),
		SHA256: digest(fix.fullBytes),
	}
	if withPatch {
		asset.Patches = []update.Patch{{
			FromVersion: "1.0.0",
			URL:         canonicalBase + patchFilename,
			Size:        int64(len(fix.patchBytes)),
			SHA256:      digest(fix.patchBytes),
		}}
	}
	assets := []update.Asset{asset}
	if runtime.GOOS == "windows" {
		installer := asset
		installer.Format, installer.Patches = update.FormatNSIS, nil
		assets = append([]update.Asset{installer}, assets...)
	}
	feedBody, err := json.Marshal(update.Feed{
		Schema:  update.SchemaVersion,
		App:     AppID,
		Channel: "stable",
		Latest: update.Release{
			Version:  "1.1.0",
			NotesURL: canonicalBase + "release-notes.md",
			Assets:   assets,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	validSig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, feedBody)))

	makeHandler := func(releasePrefix string, feedPath string, fault *mirrorFaultConfig, stats *mirrorServerStats) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case feedPath:
				stats.feedHits.Add(1)
				if fault.feedHang {
					<-r.Context().Done()
					return
				}
				if fault.feedStatus != 0 && fault.feedStatus != http.StatusOK {
					http.Error(w, "feed fault", fault.feedStatus)
					return
				}
				_, _ = w.Write(feedBody)
			case feedPath + ".sig":
				if fault.feedHang {
					<-r.Context().Done()
					return
				}
				if fault.feedStatus != 0 && fault.feedStatus != http.StatusOK {
					http.Error(w, "sig fault", fault.feedStatus)
					return
				}
				sig := bytes.Clone(validSig)
				if fault.badSig {
					sig[0] ^= 1
				}
				_, _ = w.Write(sig)
			case releasePrefix + "v1.1.0/release-notes.md":
				stats.notesHits.Add(1)
				if fault.notesStatus != 0 && fault.notesStatus != http.StatusOK {
					http.Error(w, "notes fault", fault.notesStatus)
					return
				}
				_, _ = w.Write([]byte(fix.notesMarkdown))
			case releasePrefix + "v1.1.0/" + patchFilename:
				stats.patchHits.Add(1)
				if fault.patchStatus != 0 && fault.patchStatus != http.StatusOK {
					http.Error(w, "patch fault", fault.patchStatus)
					return
				}
				if fault.patchDrop {
					w.Header().Set("Content-Length", fmt.Sprint(len(fix.patchBytes)))
					_, _ = w.Write(fix.patchBytes[:len(fix.patchBytes)/3])
					if fl, ok := w.(http.Flusher); ok {
						fl.Flush()
					}
					panic(http.ErrAbortHandler)
				}
				http.ServeContent(w, r, patchFilename, time.Time{}, bytes.NewReader(fix.patchBytes))
			case releasePrefix + "v1.1.0/" + fullFilename:
				stats.fullHits.Add(1)
				if fault.fullStatus != 0 && fault.fullStatus != http.StatusOK {
					http.Error(w, "full fault", fault.fullStatus)
					return
				}
				if fault.fullDrop {
					w.Header().Set("Content-Length", fmt.Sprint(len(fix.fullBytes)))
					_, _ = w.Write(fix.fullBytes[:len(fix.fullBytes)/4])
					if fl, ok := w.(http.Flusher); ok {
						fl.Flush()
					}
					panic(http.ErrAbortHandler)
				}
				http.ServeContent(w, r, fullFilename, time.Time{}, bytes.NewReader(fix.fullBytes))
			default:
				http.NotFound(w, r)
			}
		})
	}

	fix.ghServer = httptest.NewTLSServer(makeHandler("/releases/download/", "/releases/latest/download/latest.json", &fix.ghFault, &fix.ghStats))
	t.Cleanup(fix.ghServer.Close)
	fix.cnbServer = httptest.NewTLSServer(makeHandler("/-/releases/download/", "/-/releases/latest/download/latest.json", &fix.cnbFault, &fix.cnbStats))
	t.Cleanup(fix.cnbServer.Close)
	return fix
}

func (fix *dualMirrorFixture) newEngine(t *testing.T, primary string, attemptTimeout time.Duration) *Engine {
	t.Helper()
	ghEP := SourceEndpoint{
		Name:                  SourceGitHub,
		FeedURL:               fix.ghServer.URL + "/releases/latest/download/latest.json",
		ReleaseDownloadPrefix: fix.ghServer.URL + "/releases/download/",
		HTTP:                  fix.ghServer.Client(),
	}
	cnbEP := SourceEndpoint{
		Name:                  SourceCNB,
		FeedURL:               fix.cnbServer.URL + "/-/releases/latest/download/latest.json",
		ReleaseDownloadPrefix: fix.cnbServer.URL + "/-/releases/download/",
		HTTP:                  fix.cnbServer.Client(),
	}
	endpoints := []SourceEndpoint{ghEP, cnbEP}
	if primary == SourceCNB {
		endpoints = []SourceEndpoint{cnbEP, ghEP}
	}
	if attemptTimeout <= 0 {
		attemptTimeout = 2 * time.Second
	}
	engine, err := NewForChannelWithSources(t.TempDir(), "1.0.0", "stable", "stable", fix.publicKey, nil, SourceOptions{
		Endpoints:      endpoints,
		AttemptTimeout: attemptTimeout,
	})
	if err != nil {
		t.Fatal(err)
	}
	engine.managed = func() bool { return false }
	engine.managedInfo = nil
	engine.installed = func() (string, string, error) { return fix.installRoot, payloadKind(), nil }
	return engine
}

func TestDualSourceGitHubPrimarySuccess(t *testing.T) {
	fix := newDualMirrorFixture(t, true, mirrorFaultConfig{}, mirrorFaultConfig{})
	engine := fix.newEngine(t, SourceGitHub, 0)

	cand, err := engine.Check(t.Context())
	if err != nil || cand == nil {
		t.Fatalf("Check failed: %v, %v", cand, err)
	}
	if cand.ResolvedSource() != SourceGitHub || !strings.HasPrefix(cand.FullURL(), fix.ghServer.URL+"/releases/download/") {
		t.Fatalf("unexpected resolved source/url: source=%q url=%q", cand.ResolvedSource(), cand.FullURL())
	}
	if len(cand.SummaryBullets(true, 2)) == 0 {
		t.Fatalf("expected release notes markdown loaded from GitHub, got %q", cand.NotesMarkdown())
	}
	prep, err := engine.Prepare(t.Context(), cand, nil)
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	defer prep.Close()
	if !prep.IsDelta() || prep.FellBack() || prep.Source() != SourceGitHub {
		t.Fatalf("unexpected prepared state: delta=%v fellBack=%v source=%q", prep.IsDelta(), prep.FellBack(), prep.Source())
	}
	if fix.ghStats.feedHits.Load() != 1 || fix.ghStats.patchHits.Load() != 1 || fix.cnbStats.feedHits.Load() != 0 || fix.cnbStats.patchHits.Load() != 0 {
		t.Fatalf("CNB should not be touched when GitHub succeeds: gh=(%d,%d) cnb=(%d,%d)",
			fix.ghStats.feedHits.Load(), fix.ghStats.patchHits.Load(), fix.cnbStats.feedHits.Load(), fix.cnbStats.patchHits.Load())
	}
}

func TestDualSourceCNBPrimaryRewritesDeltaAndFullAssets(t *testing.T) {
	for _, withPatch := range []bool{true, false} {
		name := "full"
		if withPatch {
			name = "delta"
		}
		t.Run(name, func(t *testing.T) {
			fix := newDualMirrorFixture(t, withPatch, mirrorFaultConfig{}, mirrorFaultConfig{})
			engine := fix.newEngine(t, SourceCNB, 0)

			cand, err := engine.Check(t.Context())
			if err != nil || cand == nil {
				t.Fatalf("Check failed: %v, %v", cand, err)
			}
			if cand.ResolvedSource() != SourceCNB {
				t.Fatalf("ResolvedSource = %q, want cnb", cand.ResolvedSource())
			}
			if !strings.HasPrefix(cand.FullURL(), fix.cnbServer.URL+"/-/releases/download/v1.1.0/") {
				t.Fatalf("FullURL not rewritten to CNB: %q", cand.FullURL())
			}
			if withPatch && !strings.HasPrefix(cand.PatchURL(), fix.cnbServer.URL+"/-/releases/download/v1.1.0/") {
				t.Fatalf("PatchURL not rewritten to CNB: %q", cand.PatchURL())
			}
			if !strings.Contains(cand.NotesMarkdown(), "双源自动回退") {
				t.Fatalf("NotesMarkdown not fetched from CNB: %q", cand.NotesMarkdown())
			}

			prep, err := engine.Prepare(t.Context(), cand, nil)
			if err != nil {
				t.Fatalf("Prepare failed: %v", err)
			}
			defer prep.Close()
			if prep.IsDelta() != withPatch || prep.Source() != SourceCNB {
				t.Fatalf("prepared delta=%v source=%q, want delta=%v source=cnb", prep.IsDelta(), prep.Source(), withPatch)
			}
			if fix.ghStats.feedHits.Load() != 0 || fix.ghStats.patchHits.Load() != 0 || fix.ghStats.fullHits.Load() != 0 || fix.ghStats.notesHits.Load() != 0 {
				t.Fatalf("GitHub was unexpectedly contacted when CNB succeeded: feed=%d notes=%d patch=%d full=%d",
					fix.ghStats.feedHits.Load(), fix.ghStats.notesHits.Load(), fix.ghStats.patchHits.Load(), fix.ghStats.fullHits.Load())
			}
		})
	}
}

func TestDualSourceCheckFallbacksBothDirections(t *testing.T) {
	t.Run("github 502 falls back to cnb and downloads directly from cnb", func(t *testing.T) {
		fix := newDualMirrorFixture(t, true, mirrorFaultConfig{feedStatus: http.StatusBadGateway}, mirrorFaultConfig{})
		engine := fix.newEngine(t, SourceGitHub, 0)

		cand, err := engine.Check(t.Context())
		if err != nil || cand == nil || cand.ResolvedSource() != SourceCNB {
			t.Fatalf("expected fallback to CNB, got cand=%+v err=%v", cand, err)
		}
		prep, err := engine.Prepare(t.Context(), cand, nil)
		if err != nil {
			t.Fatalf("Prepare after Check fallback failed: %v", err)
		}
		defer prep.Close()
		if !prep.IsDelta() || prep.Source() != SourceCNB || fix.ghStats.patchHits.Load() != 0 {
			t.Fatalf("Prepare should prioritize CNB first after Check fallback: source=%q ghPatchHits=%d", prep.Source(), fix.ghStats.patchHits.Load())
		}
	})

	t.Run("github timeout falls back to cnb within attempt timeout", func(t *testing.T) {
		fix := newDualMirrorFixture(t, false, mirrorFaultConfig{feedHang: true}, mirrorFaultConfig{})
		engine := fix.newEngine(t, SourceGitHub, 120*time.Millisecond)

		start := time.Now()
		cand, err := engine.Check(t.Context())
		elapsed := time.Since(start)
		if err != nil || cand == nil || cand.ResolvedSource() != SourceCNB {
			t.Fatalf("expected timeout fallback to CNB, got cand=%+v err=%v", cand, err)
		}
		if elapsed > 3*time.Second {
			t.Fatalf("timeout fallback took too long: %s", elapsed)
		}
		prep, err := engine.Prepare(t.Context(), cand, nil)
		if err != nil {
			t.Fatalf("Prepare failed: %v", err)
		}
		defer prep.Close()
		if prep.Source() != SourceCNB {
			t.Fatalf("Prepare source = %q, want cnb", prep.Source())
		}
	})

	t.Run("cnb 404 falls back to github", func(t *testing.T) {
		fix := newDualMirrorFixture(t, true, mirrorFaultConfig{}, mirrorFaultConfig{feedStatus: http.StatusNotFound})
		engine := fix.newEngine(t, SourceCNB, 0)

		cand, err := engine.Check(t.Context())
		if err != nil || cand == nil || cand.ResolvedSource() != SourceGitHub {
			t.Fatalf("expected CNB 404 to fall back to GitHub, got cand=%+v err=%v", cand, err)
		}
		if fix.cnbStats.feedHits.Load() != 1 || fix.ghStats.feedHits.Load() != 1 {
			t.Fatalf("unexpected feed hit counts: cnb=%d gh=%d", fix.cnbStats.feedHits.Load(), fix.ghStats.feedHits.Load())
		}
		prep, err := engine.Prepare(t.Context(), cand, nil)
		if err != nil {
			t.Fatalf("Prepare failed: %v", err)
		}
		defer prep.Close()
		if prep.Source() != SourceGitHub || fix.cnbStats.patchHits.Load() != 0 {
			t.Fatalf("Prepare after CNB 404 fallback should download from GitHub first: source=%q cnbPatchHits=%d", prep.Source(), fix.cnbStats.patchHits.Load())
		}
	})
}

func TestDualSourcePrepareAndNotesFallbackWhenPrimaryDownloadFails(t *testing.T) {
	t.Run("github check succeeds then delta patch 500 falls back to cnb delta", func(t *testing.T) {
		fix := newDualMirrorFixture(t, true, mirrorFaultConfig{notesStatus: http.StatusNotFound, patchStatus: http.StatusInternalServerError}, mirrorFaultConfig{})
		engine := fix.newEngine(t, SourceGitHub, 0)

		cand, err := engine.Check(t.Context())
		if err != nil || cand == nil || cand.ResolvedSource() != SourceGitHub {
			t.Fatalf("Check = %+v, %v", cand, err)
		}
		if !strings.Contains(cand.NotesMarkdown(), "双源自动回退") || fix.cnbStats.notesHits.Load() != 1 {
			t.Fatalf("expected release-notes.md fallback to CNB: notes=%q cnbNotesHits=%d", cand.NotesMarkdown(), fix.cnbStats.notesHits.Load())
		}
		prep, err := engine.Prepare(t.Context(), cand, nil)
		if err != nil {
			t.Fatalf("Prepare delta fallback failed: %v", err)
		}
		defer prep.Close()
		if !prep.IsDelta() || prep.FellBack() || prep.Source() != SourceCNB {
			t.Fatalf("expected delta completed via CNB without full fallback: delta=%v fellBack=%v source=%q", prep.IsDelta(), prep.FellBack(), prep.Source())
		}
		if fix.ghStats.patchHits.Load() != 1 || fix.cnbStats.patchHits.Load() != 1 || fix.ghStats.fullHits.Load() != 0 || fix.cnbStats.fullHits.Load() != 0 {
			t.Fatalf("unexpected hit counts: ghPatch=%d cnbPatch=%d ghFull=%d cnbFull=%d",
				fix.ghStats.patchHits.Load(), fix.cnbStats.patchHits.Load(), fix.ghStats.fullHits.Load(), fix.cnbStats.fullHits.Load())
		}
	})

	t.Run("cnb check succeeds then full package stream drop falls back to github and resumes", func(t *testing.T) {
		fix := newDualMirrorFixture(t, false, mirrorFaultConfig{}, mirrorFaultConfig{fullDrop: true})
		engine := fix.newEngine(t, SourceCNB, 0)

		cand, err := engine.Check(t.Context())
		if err != nil || cand == nil || cand.ResolvedSource() != SourceCNB {
			t.Fatalf("Check = %+v, %v", cand, err)
		}
		prep, err := engine.Prepare(t.Context(), cand, nil)
		if err != nil {
			t.Fatalf("Prepare full stream-drop fallback failed: %v", err)
		}
		defer prep.Close()
		if prep.IsDelta() || prep.Source() != SourceGitHub {
			t.Fatalf("expected full package completed via GitHub fallback: delta=%v source=%q", prep.IsDelta(), prep.Source())
		}
		if fix.cnbStats.fullHits.Load() != 1 || fix.ghStats.fullHits.Load() != 1 {
			t.Fatalf("unexpected full hit counts: cnb=%d gh=%d", fix.cnbStats.fullHits.Load(), fix.ghStats.fullHits.Load())
		}
	})
}

func TestDualSourceFailsOnlyWhenBothSourcesFail(t *testing.T) {
	t.Run("both sources fail Check", func(t *testing.T) {
		fix := newDualMirrorFixture(t, true,
			mirrorFaultConfig{feedStatus: http.StatusBadGateway},
			mirrorFaultConfig{feedStatus: http.StatusNotFound},
		)
		engine := fix.newEngine(t, SourceGitHub, 0)

		cand, err := engine.Check(t.Context())
		if err == nil || cand != nil {
			t.Fatalf("expected Check error when both sources fail, got cand=%+v err=%v", cand, err)
		}
		if fix.ghStats.feedHits.Load() != 1 || fix.cnbStats.feedHits.Load() != 1 {
			t.Fatalf("both sources must be tried before failing: gh=%d cnb=%d", fix.ghStats.feedHits.Load(), fix.cnbStats.feedHits.Load())
		}
	})

	t.Run("both sources fail Prepare delta and full", func(t *testing.T) {
		fix := newDualMirrorFixture(t, true,
			mirrorFaultConfig{patchDrop: true, fullStatus: http.StatusBadGateway},
			mirrorFaultConfig{patchStatus: http.StatusNotFound, fullStatus: http.StatusServiceUnavailable},
		)
		engine := fix.newEngine(t, SourceGitHub, 0)

		cand, err := engine.Check(t.Context())
		if err != nil || cand == nil {
			t.Fatalf("Check failed: %v", err)
		}
		prep, err := engine.Prepare(t.Context(), cand, nil)
		if err == nil || prep != nil {
			t.Fatalf("expected Prepare error when both sources fail, got prep=%+v err=%v", prep, err)
		}
		if fix.ghStats.patchHits.Load() != 1 || fix.cnbStats.patchHits.Load() != 1 || fix.ghStats.fullHits.Load() != 1 || fix.cnbStats.fullHits.Load() != 1 {
			t.Fatalf("expected both sources attempted for delta and full: ghPatch=%d cnbPatch=%d ghFull=%d cnbFull=%d",
				fix.ghStats.patchHits.Load(), fix.cnbStats.patchHits.Load(), fix.ghStats.fullHits.Load(), fix.cnbStats.fullHits.Load())
		}
	})
}

func TestDualSourceCancelNeverTriggersFallback(t *testing.T) {
	t.Run("cancel during Check", func(t *testing.T) {
		fix := newDualMirrorFixture(t, true, mirrorFaultConfig{feedHang: true}, mirrorFaultConfig{})
		engine := fix.newEngine(t, SourceGitHub, 5*time.Second)

		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			time.Sleep(40 * time.Millisecond)
			cancel()
		}()
		cand, err := engine.Check(ctx)
		if !errors.Is(err, context.Canceled) || cand != nil {
			t.Fatalf("expected context.Canceled, got cand=%+v err=%v", cand, err)
		}
		if fix.cnbStats.feedHits.Load() != 0 {
			t.Fatalf("canceled Check must not fall back to CNB: cnbHits=%d", fix.cnbStats.feedHits.Load())
		}
	})

	t.Run("cancel during Prepare download", func(t *testing.T) {
		fix := newDualMirrorFixture(t, false, mirrorFaultConfig{}, mirrorFaultConfig{})
		engine := fix.newEngine(t, SourceGitHub, 0)

		cand, err := engine.Check(t.Context())
		if err != nil || cand == nil {
			t.Fatalf("Check failed: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		prep, err := engine.Prepare(ctx, cand, func(p Progress) {
			if p.Done > 0 {
				cancel()
			}
		})
		if !errors.Is(err, context.Canceled) || prep != nil {
			t.Fatalf("expected context.Canceled, got prep=%+v err=%v", prep, err)
		}
		if fix.cnbStats.fullHits.Load() != 0 {
			t.Fatalf("canceled Prepare must not fall back to CNB: cnbFullHits=%d", fix.cnbStats.fullHits.Load())
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func memoryHTTPResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func TestBetaPreviewTagExtractionAndCNBNoGitHubAPITimeout(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pubEncoded := base64.StdEncoding.EncodeToString(pub)
	format := update.FormatZIP
	ext := "zip"
	if runtime.GOOS == "linux" {
		format = update.FormatTarGz
		ext = "tar.gz"
	}

	makeSignedFeed := func(channel, version, tag, notesURL string) ([]byte, []byte) {
		filename := fmt.Sprintf("vivapad-%s-%s-%s.%s", version, runtime.GOOS, runtime.GOARCH, ext)
		asset := update.Asset{
			OS:     runtime.GOOS,
			Arch:   runtime.GOARCH,
			Format: format,
			URL:    GitHubReleaseDownloadPrefix + tag + "/" + filename,
			Size:   64,
			SHA256: digest(bytes.Repeat([]byte("a"), 64)),
		}
		assets := []update.Asset{asset}
		if runtime.GOOS == "windows" {
			installer := asset
			installer.Format = update.FormatNSIS
			assets = append([]update.Asset{installer}, assets...)
		}
		raw, mErr := json.Marshal(update.Feed{
			Schema:  update.SchemaVersion,
			App:     AppID,
			Channel: channel,
			Latest: update.Release{
				Version:  version,
				NotesURL: notesURL,
				Assets:   assets,
			},
		})
		if mErr != nil {
			t.Fatal(mErr)
		}
		sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw)))
		return raw, sig
	}

	t.Run("full notes follow the mirror that supplied the beta highlights", func(t *testing.T) {
		const tag = "preview-20261212-4c634e7"
		const notes = "## 中文\n- 修复自动保存\n\n## English\n- Fix autosave\n"
		for _, sources := range [][2]string{{CNBReleaseDownloadPrefix, GitHubReleaseDownloadPrefix}, {GitHubReleaseDownloadPrefix, CNBReleaseDownloadPrefix}} {
			primary, fallback := sources[0], sources[1]
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() == fallback+tag+"/release-notes.md" {
					return memoryHTTPResponse(req, http.StatusOK, notes), nil
				}
				return memoryHTTPResponse(req, http.StatusNotFound, "missing"), nil
			})}
			candidate := &Candidate{notesURL: GitHubReleaseDownloadPrefix + tag + "/release-notes.md"}
			engine := &Engine{}
			engine.populateCandidateNotesFromSources(t.Context(), candidate, []sourceRuntime{
				{feedURL: primary + "beta-channel/latest.json", releaseDownloadPrefix: primary, http: client},
				{feedURL: fallback + "beta-channel/latest.json", releaseDownloadPrefix: fallback, http: client},
			})
			want := releasePageForSourceTag(fallback+"beta-channel/latest.json", tag)
			if candidate.NotesMarkdown() != notes || candidate.NotesURL() != want {
				t.Errorf("fallback notes from %s: body=%q page=%q, want %q", fallback, candidate.NotesMarkdown(), candidate.NotesURL(), want)
			}
		}
	})

	t.Run("beta preview resolves real preview tag for releasePageURL and GitHub API fallback", func(t *testing.T) {
		const previewTag = "preview-20261209-8e96258"
		notesURL := GitHubReleaseDownloadPrefix + previewTag + "/release-notes.md"
		feedJSON, feedSig := makeSignedFeed("beta", "0.1.0-beta.5", previewTag, notesURL)

		var apiPath string
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Host + req.URL.Path {
			case "cnb.cool/caichangqing1120/vivapad/-/releases/download/beta-channel/latest.json":
				return memoryHTTPResponse(req, http.StatusNotFound, "no beta on cnb"), nil
			case "github.com/caichangqing1120/vivapad/releases/download/beta-channel/latest.json":
				return memoryHTTPResponse(req, http.StatusOK, string(feedJSON)), nil
			case "github.com/caichangqing1120/vivapad/releases/download/beta-channel/latest.json.sig":
				return memoryHTTPResponse(req, http.StatusOK, string(feedSig)), nil
			case "github.com/caichangqing1120/vivapad/releases/download/" + previewTag + "/release-notes.md",
				"cnb.cool/caichangqing1120/vivapad/-/releases/download/" + previewTag + "/release-notes.md":
				return memoryHTTPResponse(req, http.StatusNotFound, "missing md"), nil
			default:
				if req.URL.Host == "api.github.com" {
					apiPath = req.URL.Path
					return memoryHTTPResponse(req, http.StatusOK, fmt.Sprintf(
						`{"body":"## 中文\n- 预览版真实 Tag 发行说明\n","html_url":"https://github.com/caichangqing1120/vivapad/releases/tag/%s"}`,
						previewTag,
					)), nil
				}
				return memoryHTTPResponse(req, http.StatusNotFound, "not found"), nil
			}
		})}

		engine, err := NewForChannelWithSources(t.TempDir(), "0.1.0-beta.4", "beta", "beta", pubEncoded, client, SourceOptions{
			Endpoints: []SourceEndpoint{
				{
					Name:                  SourceCNB,
					FeedURL:               "https://cnb.cool/caichangqing1120/vivapad/-/releases/download/beta-channel/latest.json",
					ReleaseDownloadPrefix: CNBReleaseDownloadPrefix,
				},
				{
					Name:                  SourceGitHub,
					FeedURL:               "https://github.com/caichangqing1120/vivapad/releases/download/beta-channel/latest.json",
					ReleaseDownloadPrefix: GitHubReleaseDownloadPrefix,
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		engine.managed = func() bool { return false }
		engine.managedInfo = nil

		cand, err := engine.Check(t.Context())
		if err != nil || cand == nil {
			t.Fatalf("Check = %+v, %v", cand, err)
		}
		wantPage := "https://github.com/caichangqing1120/vivapad/releases/tag/" + previewTag
		if cand.NotesURL() != wantPage {
			t.Fatalf("Beta NotesURL = %q, want %q (never 0.1.0-beta.5 404 tag)", cand.NotesURL(), wantPage)
		}
		wantAPI := "/repos/caichangqing1120/vivapad/releases/tags/" + previewTag
		if apiPath != wantAPI {
			t.Fatalf("GitHub API path = %q, want %q", apiPath, wantAPI)
		}
		if !strings.Contains(cand.NotesMarkdown(), "预览版真实 Tag") {
			t.Fatalf("expected fallback notes body from GitHub API, got %q", cand.NotesMarkdown())
		}
	})

	t.Run("CNB hit without markdown never triggers GitHub API fallback timeout", func(t *testing.T) {
		feedNoNotes, sigNoNotes := makeSignedFeed("stable", "1.1.5", "v1.1.5", "")
		var ghHits, apiHits atomic.Int32
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Host {
			case "cnb.cool":
				switch req.URL.Path {
				case "/caichangqing1120/vivapad/-/releases/latest/download/latest.json":
					return memoryHTTPResponse(req, http.StatusOK, string(feedNoNotes)), nil
				case "/caichangqing1120/vivapad/-/releases/latest/download/latest.json.sig":
					return memoryHTTPResponse(req, http.StatusOK, string(sigNoNotes)), nil
				default:
					return memoryHTTPResponse(req, http.StatusNotFound, "missing"), nil
				}
			case "github.com":
				ghHits.Add(1)
				<-req.Context().Done()
				return nil, req.Context().Err()
			case "api.github.com":
				apiHits.Add(1)
				<-req.Context().Done()
				return nil, req.Context().Err()
			default:
				return memoryHTTPResponse(req, http.StatusNotFound, "unknown"), nil
			}
		})}

		engine, err := NewForChannelWithSources(t.TempDir(), "1.1.4", "stable", "stable", pubEncoded, client, SourceOptions{
			AttemptTimeout: 150 * time.Millisecond,
			Endpoints: []SourceEndpoint{
				{
					Name:                  SourceCNB,
					FeedURL:               "https://cnb.cool/caichangqing1120/vivapad/-/releases/latest/download/latest.json",
					ReleaseDownloadPrefix: CNBReleaseDownloadPrefix,
				},
				{
					Name:                  SourceGitHub,
					FeedURL:               "https://github.com/caichangqing1120/vivapad/releases/latest/download/latest.json",
					ReleaseDownloadPrefix: GitHubReleaseDownloadPrefix,
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		engine.managed = func() bool { return false }
		engine.managedInfo = nil

		cand, err := engine.Check(t.Context())
		if err != nil || cand == nil {
			t.Fatalf("CNB Check = %+v, %v", cand, err)
		}
		if ghHits.Load() != 0 || apiHits.Load() != 0 {
			t.Fatalf("CNB hit without .md unexpectedly contacted GitHub: ghHits=%d apiHits=%d", ghHits.Load(), apiHits.Load())
		}
		if cand.NotesURL() != "https://cnb.cool/caichangqing1120/vivapad/-/releases/tag/v1.1.5" {
			t.Fatalf("CNB NotesURL = %q", cand.NotesURL())
		}

		// Even when notes_url points to release-notes.md and CNB 404s while GitHub times out,
		// api.github.com must NOT be called afterwards.
		feedWithMD, sigWithMD := makeSignedFeed("stable", "1.1.5", "v1.1.5", GitHubReleaseDownloadPrefix+"v1.1.5/release-notes.md")
		feedNoNotes, sigNoNotes = feedWithMD, sigWithMD
		ghHits.Store(0)
		apiHits.Store(0)
		cand2, err := engine.Check(t.Context())
		if err != nil || cand2 == nil {
			t.Fatalf("CNB Check with missing .md = %+v, %v", cand2, err)
		}
		if apiHits.Load() != 0 {
			t.Fatalf("CNB primary hit must never fall back to api.github.com: apiHits=%d", apiHits.Load())
		}
	})
}

func TestMultiSourceErrorAndAllErrorsIs(t *testing.T) {
	t.Run("mixed signature and timeout errors do not report all-signature", func(t *testing.T) {
		fix := newDualMirrorFixture(t, false,
			mirrorFaultConfig{feedHang: true},
			mirrorFaultConfig{badSig: true},
		)
		engine := fix.newEngine(t, SourceCNB, 80*time.Millisecond)
		cand, err := engine.Check(t.Context())
		if err == nil || cand != nil {
			t.Fatalf("expected dual failure, got cand=%+v err=%v", cand, err)
		}
		if !errors.Is(err, update.ErrSignature) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("MultiSourceError must unwrap both source errors: %v", err)
		}
		if AllErrorsIs(err, update.ErrSignature) {
			t.Fatalf("mixed signature + timeout error must NOT satisfy AllErrorsIs(ErrSignature): %v", err)
		}
		if !strings.Contains(err.Error(), "cnb") || !strings.Contains(err.Error(), "github") {
			t.Fatalf("mixed error string lost per-source attribution: %q", err.Error())
		}
	})

	t.Run("both sources failing signature reports all-signature", func(t *testing.T) {
		fix := newDualMirrorFixture(t, false,
			mirrorFaultConfig{badSig: true},
			mirrorFaultConfig{badSig: true},
		)
		engine := fix.newEngine(t, SourceCNB, 0)
		_, err := engine.Check(t.Context())
		if err == nil || !AllErrorsIs(err, update.ErrSignature) {
			t.Fatalf("expected AllErrorsIs(ErrSignature) == true when both mirrors fail signature, got %v", err)
		}
	})

	if !AllErrorsIs(fmt.Errorf("wrapped: %w", update.ErrSignature), update.ErrSignature) {
		t.Fatal("single wrapped ErrSignature should satisfy AllErrorsIs")
	}
	if AllErrorsIs(nil, update.ErrSignature) {
		t.Fatal("nil error must not satisfy AllErrorsIs")
	}
}

func TestNotesFetchBlocksHTTPDowngradeRedirectBeforeWireRequest(t *testing.T) {
	var plaintextHits atomic.Int32
	plainServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plaintextHits.Add(1)
		_, _ = w.Write([]byte("## 中文\n- 明文劫持内容\n"))
	}))
	t.Cleanup(plainServer.Close)

	var loopHits atomic.Int32
	var tlsServer *httptest.Server
	tlsServer = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/downgrade.md":
			http.Redirect(w, r, plainServer.URL+"/pwned.md", http.StatusFound)
		case "/loop.md":
			loopHits.Add(1)
			http.Redirect(w, r, tlsServer.URL+"/loop.md", http.StatusFound)
		case "/valid-hop.md":
			http.Redirect(w, r, tlsServer.URL+"/final.md", http.StatusFound)
		case "/final.md":
			_, _ = w.Write([]byte("## English\n- Secure HTTPS redirect succeeded\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tlsServer.Close)

	// 1. HTTPS -> HTTP 302 downgrade must be aborted in CheckRedirect BEFORE any plaintext request is sent.
	got, err := fetchHTTPSStringWithClient(t.Context(), tlsServer.Client(), 2*time.Second, tlsServer.URL+"/downgrade.md", "", maxNotesMarkdownBytes)
	if err == nil || !errors.Is(err, update.ErrInsecureURL) || got != "" {
		t.Fatalf("expected ErrInsecureURL on HTTPS->HTTP redirect, got %q, %v", got, err)
	}
	if plaintextHits.Load() != 0 {
		t.Fatalf("plaintext HTTP redirect target was contacted %d times before rejection!", plaintextHits.Load())
	}

	// Also verify Engine.fetchHTTPSString (notes.go path) enforces the exact same pre-flight redirect block.
	eng := &Engine{http: tlsServer.Client()}
	if got2, err2 := eng.fetchHTTPSString(t.Context(), tlsServer.URL+"/downgrade.md", "", maxNotesMarkdownBytes); err2 == nil || !errors.Is(err2, update.ErrInsecureURL) || got2 != "" || plaintextHits.Load() != 0 {
		t.Fatalf("Engine.fetchHTTPSString allowed or contacted plaintext redirect: got=%q err=%v hits=%d", got2, err2, plaintextHits.Load())
	}

	// 2. HTTPS -> HTTPS redirect within limit succeeds.
	okNotes, err := fetchHTTPSStringWithClient(t.Context(), tlsServer.Client(), 2*time.Second, tlsServer.URL+"/valid-hop.md", "", maxNotesMarkdownBytes)
	if err != nil || !strings.Contains(okNotes, "Secure HTTPS redirect succeeded") {
		t.Fatalf("valid HTTPS->HTTPS redirect failed: %q, %v", okNotes, err)
	}

	// 3. Excessive HTTPS redirects (> 10) are bounded.
	if _, err := fetchHTTPSStringWithClient(t.Context(), tlsServer.Client(), 2*time.Second, tlsServer.URL+"/loop.md", "", maxNotesMarkdownBytes); err == nil || !errors.Is(err, update.ErrInsecureURL) {
		t.Fatalf("expected redirect loop error wrapping ErrInsecureURL, got %v", err)
	}
	if loopHits.Load() != maxHTTPSRedirects {
		t.Fatalf("redirect loop hits = %d, want %d", loopHits.Load(), maxHTTPSRedirects)
	}
}

func TestDefaultStreamingHTTPClientReusesSharedTransport(t *testing.T) {
	pub, _ := rotationTestKey(7)
	pubEncoded := base64.StdEncoding.EncodeToString(pub)

	eng1, err := NewForChannelWithSource(t.TempDir(), "1.1.4", "stable", "stable", pubEncoded, []SourceEndpoint{{
		Name:                  SourceGitHub,
		FeedURL:               "https://github.com/caichangqing1120/vivapad/releases/latest/download/latest.json",
		ReleaseDownloadPrefix: GitHubReleaseDownloadPrefix,
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	eng2, err := NewForChannelWithSource(t.TempDir(), "1.1.4", "stable", "beta", pubEncoded, []SourceEndpoint{{
		Name:                  SourceCNB,
		FeedURL:               "https://cnb.cool/caichangqing1120/vivapad/-/releases/download/beta-channel/latest.json",
		ReleaseDownloadPrefix: CNBReleaseDownloadPrefix,
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if eng1.http == nil || eng1.http != eng2.http || eng1.http.Transport == nil || eng1.http.Transport != eng2.http.Transport {
		t.Fatalf("expected shared streaming *http.Client/*http.Transport across Engine rebuilds: eng1=%p/%p eng2=%p/%p",
			eng1.http, eng1.http.Transport, eng2.http, eng2.http.Transport)
	}
	if eng1.http.CheckRedirect == nil {
		t.Fatal("shared streaming *http.Client is missing CheckRedirect")
	}
}
