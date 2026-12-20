package largefile

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
)

const baselineSampleBytes = 64 << 10

// baselineSample is a bounded content sample of a base file: its size and the
// SHA-256 of the first and last 64 KiB. It reads at most 128 KiB regardless of
// the file size. Bytes between the two samples are not covered, so a rewrite of
// only the middle that keeps size and timestamps cannot be detected here; the
// timestamp and change-stamp checks remain the first line of defense.
type baselineSample struct {
	size       int64
	head, tail [sha256.Size]byte
}

func sampleReader(r io.ReaderAt, size int64) (baselineSample, error) {
	sample := baselineSample{size: size}
	buffer := make([]byte, min(size, baselineSampleBytes))
	if _, err := r.ReadAt(buffer, 0); err != nil && !(len(buffer) == 0 && err == io.EOF) {
		return baselineSample{}, err
	}
	sample.head = sha256.Sum256(buffer)
	if _, err := r.ReadAt(buffer, size-int64(len(buffer))); err != nil && !(len(buffer) == 0 && err == io.EOF) {
		return baselineSample{}, err
	}
	sample.tail = sha256.Sum256(buffer)
	return sample, nil
}

// sampleBaseHandle samples the handle the overlay reads through, which is the
// content the user's edits are based on.
func sampleBaseHandle(base *File) (baselineSample, error) {
	if !base.begin() {
		return baselineSample{}, os.ErrClosed
	}
	defer base.work.Done()
	info, err := base.handle.Stat()
	if err != nil {
		return baselineSample{}, err
	}
	return sampleReader(base.handle, info.Size())
}

// verifyBaseContent compares the content now at the base path with the baseline
// taken when the overlay was created. It opens the path again instead of using
// the held handle: an in-place external rewrite is visible through both, but a
// replacement file is only visible through the path.
// verifyContentSample compares the path's current bounded content sample with
// a baseline recorded earlier. It is used when the platform change stamp is
// degraded (for example FAT32/exFAT/SMB without a change time) so an external
// rewrite that preserves size and timestamps is still rejected.
func verifyContentSample(path string, baseline baselineSample, baselineErr error) error {
	if baselineErr != nil {
		return fmt.Errorf("%w: content sample unavailable: %v", ErrChanged, baselineErr)
	}
	current, err := openShared(path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	defer current.Close()
	info, err := current.Stat()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	if info.Size() != baseline.size {
		return ErrChanged
	}
	sample, err := sampleReader(current, info.Size())
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	if sample != baseline {
		return ErrChanged
	}
	return nil
}

func (o *Overlay) verifyBaseContent() error {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.verifyBaseContentLocked()
}

// verifyBaseContentLocked requires o.mu to be held (read or write) by the caller.
func (o *Overlay) verifyBaseContentLocked() error {
	baseline, baselineErr, base := o.baseline, o.baselineErr, o.base
	if base == nil {
		return nil
	}
	if baselineErr != nil {
		return fmt.Errorf("%w: base content sample unavailable: %v", ErrChanged, baselineErr)
	}
	current, err := openShared(base.path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	defer current.Close()
	info, err := current.Stat()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	if info.Size() != baseline.size {
		return ErrChanged
	}
	sample, err := sampleReader(current, info.Size())
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChanged, err)
	}
	if sample != baseline {
		return ErrChanged
	}
	return nil
}
