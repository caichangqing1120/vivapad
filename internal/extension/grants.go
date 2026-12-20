package extension

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"sync"

	"vivapad/internal/privatejson"
)

// maxGrantsSize bounds the on-disk grants file as a regular-file read.
const maxGrantsSize = 4 << 20

type grantKey struct {
	ExtID        string `json:"ext_id"`
	CommandID    string `json:"command_id"`
	ManifestHash string `json:"manifest_hash"`
	BinaryHash   string `json:"binary_hash"`
}

type GrantRecord struct {
	ExtID        string   `json:"ext_id"`
	CommandID    string   `json:"command_id"`
	ManifestHash string   `json:"manifest_hash"`
	BinaryHash   string   `json:"binary_hash"`
	Permissions  []string `json:"permissions,omitempty"`
}

type GrantStore struct {
	mu     sync.Mutex
	path   string
	once   map[grantKey]bool
	always map[grantKey]GrantRecord
}

func LoadGrants(path string) (*GrantStore, error) {
	s := &GrantStore{
		path:   path,
		once:   make(map[grantKey]bool),
		always: make(map[grantKey]GrantRecord),
	}
	if path == "" {
		return s, nil
	}
	records, err := readGrantRecords(path)
	if err != nil {
		return s, err
	}
	s.always = records
	return s, nil
}

// readGrantRecords reads the grants file, rejecting non-regular files. Callers
// performing a read-modify-write must hold the cross-process lock for path.
func readGrantRecords(path string) (map[grantKey]GrantRecord, error) {
	records := make(map[grantKey]GrantRecord)
	raw, err := privatejson.ReadRegularFile(path, maxGrantsSize)
	if errors.Is(err, os.ErrNotExist) {
		return records, nil
	}
	if err != nil {
		return nil, err
	}
	var stored []GrantRecord
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, err
	}
	for _, rec := range stored {
		records[grantKey{
			ExtID:        rec.ExtID,
			CommandID:    rec.CommandID,
			ManifestHash: rec.ManifestHash,
			BinaryHash:   rec.BinaryHash,
		}] = rec
	}
	return records, nil
}

func encodeGrantRecords(records map[grantKey]GrantRecord) ([]byte, error) {
	list := make([]GrantRecord, 0, len(records))
	for _, rec := range records {
		list = append(list, rec)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.ExtID != b.ExtID {
			return a.ExtID < b.ExtID
		}
		if a.CommandID != b.CommandID {
			return a.CommandID < b.CommandID
		}
		if a.ManifestHash != b.ManifestHash {
			return a.ManifestHash < b.ManifestHash
		}
		return a.BinaryHash < b.BinaryHash
	})
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func makeGrantKey(ext LoadedExtension, cmdID string) grantKey {
	return grantKey{
		ExtID:        ext.Manifest.ID,
		CommandID:    cmdID,
		ManifestHash: ext.ManifestHash,
		BinaryHash:   ext.BinaryHash,
	}
}

// Check reports whether ext/cmdID is currently authorized (and consumes any one-time grant).
func (s *GrantStore) Check(ext LoadedExtension, cmdID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := makeGrantKey(ext, cmdID)
	if s.always[key].ExtID != "" {
		return true
	}
	if s.once[key] {
		return true
	}
	return false
}

// ConsumeOnce clears a one-time grant after execution completes.
func (s *GrantStore) ConsumeOnce(ext LoadedExtension, cmdID string) {
	s.mu.Lock()
	delete(s.once, makeGrantKey(ext, cmdID))
	s.mu.Unlock()
}

func (s *GrantStore) GrantOnce(ext LoadedExtension, cmdID string) {
	s.mu.Lock()
	s.once[makeGrantKey(ext, cmdID)] = true
	s.mu.Unlock()
}

func (s *GrantStore) GrantAlways(ext LoadedExtension, cmd CommandSpec) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := makeGrantKey(ext, cmd.ID)
	record := GrantRecord{
		ExtID:        ext.Manifest.ID,
		CommandID:    cmd.ID,
		ManifestHash: ext.ManifestHash,
		BinaryHash:   ext.BinaryHash,
		Permissions:  append([]string(nil), cmd.Permissions...),
	}
	return s.updateLocked(func(current map[grantKey]GrantRecord) {
		current[key] = record
	})
}

func (s *GrantStore) HasPersistentGrant(extID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.always {
		if k.ExtID == extID {
			return true
		}
	}
	return false
}

func (s *GrantStore) RevokeExtension(extID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.updateLocked(func(current map[grantKey]GrantRecord) {
		for k := range current {
			if k.ExtID == extID {
				delete(current, k)
			}
		}
	}); err != nil {
		return err
	}
	for k := range s.once {
		if k.ExtID == extID {
			delete(s.once, k)
		}
	}
	return nil
}

func (s *GrantStore) ResetAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.updateLocked(func(current map[grantKey]GrantRecord) {
		clear(current)
	}); err != nil {
		return err
	}
	clear(s.once)
	return nil
}

// updateLocked applies mutate to the latest on-disk grants under the
// cross-process lock, then publishes the merged set. Records written by other
// windows are preserved and this store refreshes its view from the result.
// The caller must hold s.mu.
func (s *GrantStore) updateLocked(mutate func(map[grantKey]GrantRecord)) error {
	if s.path == "" {
		mutate(s.always)
		return nil
	}
	var merged map[grantKey]GrantRecord
	err := privatejson.WithLock(s.path, func() error {
		current, err := readGrantRecords(s.path)
		if err != nil {
			return err
		}
		mutate(current)
		data, err := encodeGrantRecords(current)
		if err != nil {
			return err
		}
		if err := privatejson.WriteAtomicLocked(s.path, data); err != nil {
			return err
		}
		merged = current
		return nil
	})
	if err != nil {
		return err
	}
	s.always = merged
	return nil
}
