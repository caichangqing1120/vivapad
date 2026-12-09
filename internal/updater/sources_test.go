package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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
		{"untrusted origin", "https://evil.example/caichangqing1120/vivapad/releases/download/v1.1.4/vivapad.zip", CNBReleaseDownloadPrefix},
		{"dotdot tag", "https://github.com/caichangqing1120/vivapad/releases/download/../vivapad.zip", CNBReleaseDownloadPrefix},
		{"encoded dotdot tag", "https://github.com/caichangqing1120/vivapad/releases/download/%2e%2e/vivapad.zip", CNBReleaseDownloadPrefix},
		{"encoded slash in filename", "https://github.com/caichangqing1120/vivapad/releases/download/v1.1.4/..%2fevil.zip", CNBReleaseDownloadPrefix},
		{"encoded backslash", "https://github.com/caichangqing1120/vivapad/releases/download/v1.1.4/sub%5cevil.zip", CNBReleaseDownloadPrefix},
		{"three segments", "https://github.com/caichangqing1120/vivapad/releases/download/v1.1.4/sub/vivapad.zip", CNBReleaseDownloadPrefix},
		{"one segment", "https://github.com/caichangqing1120/vivapad/releases/download/vivapad.zip", CNBReleaseDownloadPrefix},
		{"query string", ghURL + "?redirect=https://evil.example", CNBReleaseDownloadPrefix},
		{"fragment", ghURL + "#frag", CNBReleaseDownloadPrefix},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := RewriteReleaseDownloadURL(tc.rawURL, tc.target); err == nil {
				t.Fatalf("unexpectedly accepted %q -> %q", tc.rawURL, got)
			}
		})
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
