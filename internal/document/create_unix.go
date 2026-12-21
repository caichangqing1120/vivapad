//go:build !windows

package document

import "os"

// link publishes the fully synced sibling without replacing a racing creator.
// The atomic writer removes the temporary name after publication.
func publishNewFile(temp, path string) error {
	return os.Link(temp, path)
}
