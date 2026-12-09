package overlaylog

import (
	"errors"
	"os"
	"path/filepath"
)

// ReadHeader reads only the bounded journal header, never its edit payload.
// Scan results are advisory: Resume revalidates under the journal's OS lock.
func ReadHeader(path string) (Fingerprint, error) {
	f, err := os.Open(path)
	if err != nil {
		return Fingerprint{}, err
	}
	defer f.Close()
	return readHeader(f)
}

// Create refuses to overwrite an unhandled recovery journal.
func Create(path string, fp Fingerprint) (*Writer, error) {
	w, _, err := openWriter(path, fp, EveryRecord, 1, "create")
	return w, err
}

// Resume owns the log AND base locks before replaying. It preserves every
// complete frame, trims only a torn suffix, fsyncs, and appends to that same
// file. No replacement or unlink occurs, including on Windows. Failure leaves
// the old journal intact (except a safely trimmed, already invalid suffix).
func Resume(path string, fp Fingerprint) (*Writer, *Recovered, error) {
	return openWriter(path, fp, EveryRecord, 1, "resume")
}

// Discard requires explicit user intent. The header is checked again while
// holding both locks; it can remove a journal even if its base no longer exists.
func Discard(path string, fp Fingerprint) error {
	w, _, err := openWriter(path, fp, EveryRecord, 1, "discard")
	if err != nil {
		return err
	}
	defer w.Close()
	return w.Remove()
}

// AppendBatch has the same durable-on-return contract as Append's default
// EveryRecord policy, with one fsync covering all records already queued by the
// application. It does not wait for a timer or change Append's default policy.
func (w *Writer) AppendBatch(records []Record) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	policy := w.policy
	w.policy = OnClose
	defer func() { w.policy = policy }()
	for _, rec := range records {
		if err := w.append(rec); err != nil {
			return err
		}
	}
	if w.file == nil {
		return os.ErrClosed
	}
	w.failure = errors.Join(w.failure, w.flush())
	return w.failure
}

// Reset retires edits only AFTER save and Rebase have succeeded. Keep the OS
// locks while removing the closed data file; lazily create the new header at
// the next edit so a clean saved document has no recovery log on disk.
func (w *Writer) Reset(fp Fingerprint) error {
	header, err := encodeHeader(fp)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lock == nil || fp.Path != w.basePath {
		return os.ErrClosed
	}
	// A poisoned old journal must not prevent saving or starting a fresh log.
	_ = w.closeData()
	if err = os.Remove(w.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	w.failure = nil
	w.count = 0
	w.pending = 0
	w.size = int64(len(header))
	w.deferredHeader = header
	return nil
}

// AfterSave returns the writer for the adopted base. A path change must
// acquire the new journal before retiring the only recovery copy of the edits.
func (w *Writer) AfterSave(fp Fingerprint) (*Writer, error) {
	if fp.Path == w.basePath {
		return w, w.Reset(fp)
	}
	next, err := Create(LogPath(filepath.Dir(w.path), fp.Path), fp)
	if err != nil {
		return w, err
	}
	return next, w.Remove()
}

// CheckAvailable probes exclusion without replaying, trimming or deleting data.
// It is only a startup hint; Resume/Discard acquire the locks again on action.
func CheckAvailable(path string, fp Fingerprint) error {
	w, _, err := openWriter(path, fp, EveryRecord, 1, "discard")
	if err != nil {
		return err
	}
	return w.Close()
}
