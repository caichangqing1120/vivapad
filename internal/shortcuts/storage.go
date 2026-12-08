package shortcuts

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
)

const storageVersion = 1

type storedBindings struct {
	Version  int              `json:"version"`
	Bindings map[string]Chord `json:"bindings"`
}

var legacyCommandIDs = map[string]string{
	"Read-Only in Notepad++": "Read-Only on Current Document",
}

func migrateLegacyBindings(bindings map[string]Chord) map[string]Chord {
	if len(bindings) == 0 {
		return bindings
	}
	var migrated map[string]Chord
	for oldID, newID := range legacyCommandIDs {
		binding, ok := bindings[oldID]
		if !ok {
			continue
		}
		if migrated == nil {
			migrated = maps.Clone(bindings)
		}
		delete(migrated, oldID)
		if _, exists := migrated[newID]; !exists {
			migrated[newID] = binding
		}
	}
	if migrated != nil {
		return migrated
	}
	return bindings
}

func Load(path string, catalog []Command) (*Registry, error) {
	registry := &Registry{path: path, commands: make(map[string]Command, len(catalog))}
	for _, command := range catalog {
		if command.Name == "" {
			command.Name = command.ID
		}
		registry.commands[command.ID] = command
	}
	var err error
	registry.keys, err = registry.index(nil)
	if err != nil || path == "" {
		return registry, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return registry, nil
	}
	if err != nil {
		return registry, err
	}
	var stored storedBindings
	if err := json.Unmarshal(data, &stored); err != nil {
		return registry, err
	}
	if stored.Version != storageVersion {
		return registry, fmt.Errorf("unsupported shortcuts version %d", stored.Version)
	}
	for id, binding := range stored.Bindings {
		if id == "" || !binding.Valid() {
			return registry, fmt.Errorf("invalid binding for %q", id)
		}
	}
	stored.Bindings = migrateLegacyBindings(stored.Bindings)
	keys, err := registry.index(stored.Bindings)
	if err == nil {
		registry.overrides, registry.keys = stored.Bindings, keys
	}
	return registry, err
}

func (registry *Registry) Set(id string, binding Chord) error {
	if _, ok := registry.commands[id]; !ok {
		return fmt.Errorf("unknown shortcut command %q", id)
	}
	if err := registry.Conflict(id, binding); err != nil {
		return err
	}
	candidate := make(map[string]Chord, len(registry.overrides)+1)
	maps.Copy(candidate, registry.overrides)
	candidate[id] = binding
	return registry.commit(candidate)
}

// ReplaceConflict assigns binding to id while clearing any non-fixed conflicting app commands.
func (registry *Registry) ReplaceConflict(id string, binding Chord) error {
	command, ok := registry.commands[id]
	if !ok {
		return fmt.Errorf("unknown shortcut command %q", id)
	}
	if command.Fixed {
		return fmt.Errorf("%s is handled by native text input", command.Name)
	}
	if !binding.Valid() {
		return fmt.Errorf("Unsupported shortcut")
	}
	if binding.Empty() {
		return registry.Set(id, binding)
	}
	if en, _, ok := ReservedBuiltinConflict(binding); ok {
		return &ConflictError{Command: en}
	}
	candidate := make(map[string]Chord, len(registry.overrides)+2)
	maps.Copy(candidate, registry.overrides)
	for _, key := range physicalVariants(binding) {
		if other := registry.Lookup(key); other != "" && other != id {
			if registry.isOptionalAlias(other, key) {
				continue
			}
			if registry.commands[other].Fixed {
				return fmt.Errorf("%s is handled by native text input", registry.commands[other].Name)
			}
			candidate[other] = Chord{}
		}
	}
	candidate[id] = binding
	return registry.commit(candidate)
}

func (registry *Registry) Reset(id string) error {
	command, ok := registry.commands[id]
	if !ok {
		return fmt.Errorf("unknown shortcut command %q", id)
	}
	if err := registry.Conflict(id, command.Default); err != nil {
		return err
	}
	for _, alias := range command.Aliases {
		if err := registry.Conflict(id, alias); err != nil {
			return err
		}
	}
	candidate := maps.Clone(registry.overrides)
	delete(candidate, id)
	return registry.commit(candidate)
}

func (registry *Registry) ResetAll() error { return registry.commit(nil) }

func (registry *Registry) commit(candidate map[string]Chord) error {
	keys, err := registry.index(candidate)
	if err != nil {
		return err
	}
	if registry.path != "" {
		if err := save(registry.path, candidate); err != nil {
			return err
		}
	}
	registry.overrides, registry.keys = candidate, keys
	return nil
}

func save(path string, bindings map[string]Chord) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".shortcuts-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(storedBindings{storageVersion, bindings}); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return replaceFile(file.Name(), path)
}

// Path is the configured durable storage destination.
func (registry *Registry) Path() string { return registry.path }

// Overrides returns an independent snapshot, including explicit unbindings.
func (registry *Registry) Overrides() map[string]Chord { return maps.Clone(registry.overrides) }

// ReplaceOverrides validates and commits an entire import at once, so exchanged
// bindings never pass through an invalid intermediate registry.
func (registry *Registry) ReplaceOverrides(bindings map[string]Chord) error {
	bindings = migrateLegacyBindings(bindings)
	for id, binding := range bindings {
		command, known := registry.commands[id]
		prior, stored := registry.overrides[id]
		// Keep an existing dormant override verbatim; importing a new unknown
		// command or changing its inactive binding is not permitted.
		if id == "" || (!known && (!stored || prior != binding)) || command.Fixed || !binding.Valid() {
			return fmt.Errorf("invalid override for %q", id)
		}
	}
	return registry.commit(maps.Clone(bindings))
}
