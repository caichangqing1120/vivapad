package fastsearch

import (
	"bytes"
	"io"
)

// LineReader maps standalone CR to LF in the caller's buffer without
// changing byte offsets. CRLF is left intact even across read boundaries,
// so literal, regex, PCRE and preview logic agree with the editor.
func LineReader(r io.ReaderAt, size int64) io.ReaderAt { return lineReader{r, size} }

type lineReader struct {
	source io.ReaderAt
	size   int64
}

func (r lineReader) ReadAt(dst []byte, off int64) (int, error) {
	n, err := r.source.ReadAt(dst, off)
	b := dst[:n]
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\r')
		if i < 0 {
			break
		}
		b = b[i:]
		var next byte
		if len(b) > 1 {
			next = b[1]
		} else if off+int64(n) < r.size {
			var one [1]byte
			if read, probeErr := r.source.ReadAt(one[:], off+int64(n)); read != 1 {
				if probeErr == nil {
					probeErr = io.ErrUnexpectedEOF
				}
				return n, probeErr
			}
			next = one[0]
		}
		if next != '\n' {
			b[0] = '\n'
		}
		b = b[1:]
	}
	return n, err
}
