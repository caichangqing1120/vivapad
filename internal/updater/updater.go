package updater

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/update"
)

const AppID = "dev.vivapad.app"

var ErrNotConfigured = errors.New("signed updates are not configured for this build")

type Engine struct {
	client         *update.Client
	http           *http.Client
	feedURL        string
	sources        []sourceRuntime
	knownPrefixes  []string
	attemptTimeout time.Duration
	dir            string
	current        string
	channel        string
	crossChannel   bool
	installed      func() (string, string, error)
	install        func(update.InstallOptions, func()) error
	managed        func() bool
	managedInfo    func() ManagedInfo
}

type Candidate struct {
	engine          *Engine
	version         string
	full            update.Asset
	delta           update.Asset
	patch           update.Patch
	downgrade       bool
	notesURL        string
	releasePageURL  string
	notesMarkdown   string
	resolvedSource  string
	downloadSources []sourceRuntime
}

func (candidate *Candidate) Version() string        { return candidate.version }
func (candidate *Candidate) FullSize() int64        { return candidate.full.Size }
func (candidate *Candidate) FullURL() string        { return candidate.full.URL }
func (candidate *Candidate) PatchFrom() string      { return candidate.patch.FromVersion }
func (candidate *Candidate) PatchSize() int64       { return candidate.patch.Size }
func (candidate *Candidate) PatchURL() string       { return candidate.patch.URL }
func (candidate *Candidate) IsDowngrade() bool      { return candidate.downgrade }
func (candidate *Candidate) ResolvedSource() string { return candidate.resolvedSource }

type Progress struct {
	Done, Total int64
	Applying    bool
	Full        bool
}

type Prepared struct {
	engine   *Engine
	options  update.InstallOptions
	delta    bool
	fellBack bool
	source   string
}

func (prepared *Prepared) IsDelta() bool  { return prepared.delta }
func (prepared *Prepared) FellBack() bool { return prepared.fellBack }
func (prepared *Prepared) Source() string { return prepared.source }

func (prepared *Prepared) Close() {
	if prepared != nil && prepared.options.Payload != "" {
		_ = os.RemoveAll(prepared.options.Payload)
		prepared.options.Payload = ""
	}
}

func New(configDir, current, channel, feedURL, publicKey string, httpClient *http.Client) (*Engine, error) {
	return NewForChannel(configDir, current, channel, channel, feedURL, publicKey, httpClient)
}

func NewForChannel(configDir, current, installedChannel, channel, feedURL, publicKey string, httpClient *http.Client) (*Engine, error) {
	if feedURL == "" {
		return nil, ErrNotConfigured
	}
	return NewForChannelWithSources(configDir, current, installedChannel, channel, publicKey, httpClient, SourceOptions{
		Endpoints: []SourceEndpoint{{
			FeedURL: feedURL,
			HTTP:    httpClient,
		}},
	})
}

func (engine *Engine) managedError() error {
	if engine.managedInfo != nil {
		if info := engine.managedInfo(); info.Managed {
			return formatManagedExternallyError(info, update.ErrManagedExternally)
		}
	}
	if engine.managed != nil && engine.managed() {
		return update.ErrManagedExternally
	}
	return nil
}

func formatManagedExternallyError(info ManagedInfo, base error) error {
	if info.Command != "" {
		return fmt.Errorf("Use your system package manager (%s) to update VivaPad: %w", info.Command, base)
	}
	return fmt.Errorf("Use your system package manager to update VivaPad: %w", base)
}

func (engine *Engine) Check(ctx context.Context) (*Candidate, error) {
	if err := engine.managedError(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sources := engine.activeSources()
	if len(sources) == 0 {
		return nil, ErrNotConfigured
	}
	attemptTimeout := engine.effectiveAttemptTimeout()
	var errs []error
	for idx, src := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		feed, err := src.client.Check(attemptCtx)
		cancel()
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			errs = append(errs, err)
			continue
		}
		if feed == nil {
			return nil, nil
		}
		candidate, candErr := engine.buildCandidateFromFeed(feed, src, orderedSourcesFromHit(sources, idx))
		if candErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			errs = append(errs, candErr)
			continue
		}
		engine.populateCandidateNotesFromSources(ctx, candidate, candidate.downloadSources)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return candidate, nil
	}
	return nil, joinSourceErrors("check", sources, errs)
}

func (engine *Engine) buildCandidateFromFeed(feed *update.Feed, hitSource sourceRuntime, ordered []sourceRuntime) (*Candidate, error) {
	asset, err := feed.Asset(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	order, err := update.Compare(feed.Latest.Version, engine.current)
	if err != nil {
		return nil, err
	}
	candidate := &Candidate{
		engine:          engine,
		version:         feed.Latest.Version,
		full:            asset,
		downgrade:       order < 0,
		notesURL:        feed.Latest.NotesURL,
		resolvedSource:  hitSource.name,
		downloadSources: ordered,
	}
	if !supportsPayload(asset.Format) && !(runtime.GOOS == "windows" && asset.Format == update.FormatNSIS) {
		return nil, update.ErrNoAsset
	}
	for _, delta := range feed.Latest.Assets {
		if delta.OS != runtime.GOOS || delta.Arch != runtime.GOARCH || !supportsPayload(delta.Format) {
			continue
		}
		if runtime.GOOS == "windows" {
			candidate.full = delta
		}
		if patch, ok := delta.PatchFrom(engine.current); !engine.crossChannel && ok && (candidate.patch.Size == 0 || patch.Size < candidate.patch.Size) {
			candidate.delta, candidate.patch = delta, patch
		}
	}
	rewrittenFull, err := engine.rewriteAssetForSource(candidate.full, hitSource)
	if err != nil {
		return nil, err
	}
	candidate.full = rewrittenFull
	if candidate.patch.FromVersion != "" {
		rewrittenDelta, err := engine.rewriteAssetForSource(candidate.delta, hitSource)
		if err != nil {
			return nil, err
		}
		rewrittenPatch, err := engine.rewritePatchForSource(candidate.patch, hitSource)
		if err != nil {
			return nil, err
		}
		candidate.delta = rewrittenDelta
		candidate.patch = rewrittenPatch
	}
	return candidate, nil
}

func supportsPayload(format string) bool {
	if runtime.GOOS == "linux" {
		return format == update.FormatTarGz
	}
	return format == update.FormatZIP
}

func (engine *Engine) Prepare(ctx context.Context, candidate *Candidate, progress func(Progress)) (*Prepared, error) {
	if candidate == nil || candidate.engine != engine {
		return nil, errors.New("check for a signed update before downloading")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(engine.dir, 0700); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(engine.dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("update storage is not a regular directory")
	}
	if err := os.Chmod(engine.dir, 0700); err != nil {
		return nil, err
	}
	prepared := &Prepared{engine: engine, options: update.InstallOptions{Version: candidate.version, Asset: candidate.full}}
	if runtime.GOOS == "darwin" {
		prepared.options.App = AppID
	} else if runtime.GOOS == "linux" {
		prepared.options.App = "vivapad"
	}
	report := func(value Progress) {
		if progress != nil {
			progress(value)
		}
	}
	downloadSources := candidate.downloadSources
	if len(downloadSources) == 0 {
		downloadSources = engine.activeSources()
	}
	if len(downloadSources) == 0 {
		return nil, ErrNotConfigured
	}
	fullSources := downloadSources
	if candidate.patch.FromVersion != "" {
		for idx, src := range downloadSources {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			deltaAsset, err1 := engine.rewriteAssetForSource(candidate.delta, src)
			patchItem, err2 := engine.rewritePatchForSource(candidate.patch, src)
			if err1 != nil || err2 != nil {
				continue
			}
			path, err := src.client.DownloadPatch(ctx, deltaAsset, patchItem, engine.dir, func(done, total int64) {
				report(Progress{Done: done, Total: total})
			})
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if err != nil {
				continue
			}
			fullSources = orderedSourcesFromHit(downloadSources, idx)
			report(Progress{Done: patchItem.Size, Total: patchItem.Size, Applying: true})
			prepared.options.Payload, err = engine.applyPatch(ctx, path, candidate.version)
			if err == nil {
				prepared.options.Asset = deltaAsset
				prepared.delta = true
				prepared.source = src.name
				return prepared, nil
			}
			// Patch bytes were already SHA-256 verified against the signed feed;
			// if applying against the local installation failed, move directly to full package.
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		prepared.fellBack = true
	}
	report(Progress{Total: candidate.full.Size, Full: true})
	var path string
	var fullErrs []error
	for _, src := range fullSources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fullAsset, err := engine.rewriteAssetForSource(candidate.full, src)
		if err != nil {
			fullErrs = append(fullErrs, err)
			continue
		}
		downloaded, err := src.client.Download(ctx, fullAsset, engine.dir, func(done, total int64) {
			report(Progress{Done: done, Total: total, Full: true})
		})
		if err == nil {
			path = downloaded
			prepared.options.Asset = fullAsset
			prepared.source = src.name
			fullErrs = nil
			break
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		fullErrs = append(fullErrs, err)
	}
	if path == "" {
		return nil, joinSourceErrors("download", fullSources, fullErrs)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" && candidate.full.Format == update.FormatZIP {
		var err error
		prepared.options.Payload, err = stageWindowsZIP(ctx, path, engine.dir)
		if err != nil {
			return nil, err
		}
	} else {
		prepared.options.Artifact = path
	}
	return prepared, nil
}

func (engine *Engine) Install(prepared *Prepared, quit func()) error {
	if prepared == nil || prepared.engine != engine || quit == nil || (prepared.options.Payload == "" && prepared.options.Artifact == "") {
		return errors.New("prepare a signed update and approve closing before installing")
	}
	options := prepared.options
	if runtime.GOOS == "darwin" {
		options.Version = installVersion(engine.channel, options.Version)
	}
	err := engine.install(options, quit)
	if errors.Is(err, update.ErrManagedExternally) {
		var info ManagedInfo
		if engine.managedInfo != nil {
			info = engine.managedInfo()
		}
		return formatManagedExternallyError(info, err)
	}
	return err
}

func installVersion(channel, version string) string {
	if channel == "beta" {
		if numeric, suffix, ok := strings.Cut(version, "-"); ok && strings.HasPrefix(suffix, "beta.") {
			return numeric
		}
	}
	return version
}

func payloadKind() string {
	switch runtime.GOOS {
	case "darwin":
		return "app"
	case "windows":
		return "dir"
	default:
		return "file"
	}
}

func installedPayload() (string, string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	kind := payloadKind()
	if runtime.GOOS != "windows" {
		executable, err = filepath.EvalSymlinks(executable)
		if err != nil {
			return "", "", err
		}
	}
	root := filepath.Dir(executable)
	if kind == "app" {
		contents := filepath.Dir(root)
		if filepath.Base(root) != "MacOS" || filepath.Base(contents) != "Contents" || !strings.HasSuffix(filepath.Dir(contents), ".app") {
			return "", "", update.ErrNotWritable
		}
		root = filepath.Dir(contents)
	}
	return root, kind, nil
}

func (engine *Engine) applyPatch(ctx context.Context, path, version string) (string, error) {
	type result struct {
		path string
		err  error
	}
	finished := make(chan result)
	go func() {
		staging, err := engine.stagePatch(ctx, path, version)
		select {
		case finished <- result{staging, err}:
		case <-ctx.Done():
			if staging != "" {
				_ = os.RemoveAll(staging)
			}
		}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case outcome := <-finished:
		if err := ctx.Err(); err != nil {
			if outcome.path != "" {
				_ = os.RemoveAll(outcome.path)
			}
			return "", err
		}
		return outcome.path, outcome.err
	}
}

func (engine *Engine) stagePatch(ctx context.Context, path, version string) (string, error) {
	patch, err := update.ReadPatch(path)
	if err != nil {
		return "", err
	}
	defer patch.Close()
	manifest := patch.Manifest()
	root, kind, err := engine.installed()
	if err != nil {
		return "", err
	}
	if manifest.App != AppID || manifest.FromVersion != engine.current || manifest.ToVersion != version || manifest.OS != runtime.GOOS || manifest.Arch != runtime.GOARCH || manifest.Payload != kind {
		return "", fmt.Errorf("%w: patch does not match this installation", update.ErrManifest)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(engine.dir, "staging-")
	if err != nil {
		return "", err
	}
	// ApplyPatch is a convenience wrapper that can only stage in the system temp directory.
	if err := patch.Apply(root, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	return staging, nil
}
