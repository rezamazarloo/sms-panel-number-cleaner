// Package tempfile creates request files that go away even on process exit.
package tempfile

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
)

// New arranges deletion before the caller can write any user data.
func New(dir, prefix string) (*os.File, error) {
	if runtime.GOOS == "windows" {
		// Windows cannot unlink a file opened by os.CreateTemp.
		const fileFlagDeleteOnClose = 0x04000000
		path := filepath.Join(dir, prefix+rand.Text())
		return os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|fileFlagDeleteOnClose, 0600)
	}

	f, err := os.CreateTemp(dir, prefix)
	if err != nil {
		return nil, err
	}
	// Only the open descriptor remains. The kernel releases the storage
	// when it closes, even if the process is killed before defers run.
	if err := os.Remove(f.Name()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
