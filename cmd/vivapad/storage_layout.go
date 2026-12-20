package main

import (
	"path/filepath"

	"vivapad/internal/privatejson"
	"vivapad/internal/sharepack"
)

// storageLayout returns the three-layer directories owned by this model.
// Models created through the legacy single-directory constructor (tests and
// embedders) fall back to a flat layout next to session.json, matching the
// pre-migration behaviour without writing machine-local files into a sync
// directory in the native app.
func (state *model) storageLayout() sharepack.Paths {
	if state == nil {
		return sharepack.Paths{}
	}
	layout := state.storage
	if layout.SettingsDir == "" && layout.StateDir == "" && layout.RuntimeDir == "" && state.sessionPath != "" {
		return sharepack.FlatPaths(filepath.Dir(state.sessionPath))
	}
	return layout
}

// prepareStorageLayout resolves the native app's settings, state, and runtime
// directories and performs the idempotent legacy migration. Migration errors
// are reported to the caller but never block startup.
func prepareStorageLayout() (sharepack.Paths, string, error) {
	base := defaultBaseConfigDir()
	if resolved := sharepack.ResolvePaths(base); resolved.LockDir() != "" {
		// Keep advisory lock files in the machine-local state directory so
		// portable settings written to a sync directory never carry them.
		privatejson.SetLockDir(resolved.LockDir())
	}
	layout, _, err := sharepack.PrepareLayout(base)
	return layout, layout.SessionFile(), err
}
