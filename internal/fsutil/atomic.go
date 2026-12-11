// Package fsutil holds small file helpers shared across packages.
package fsutil

import (
	"io/fs"
	"os"
	"path/filepath"
)

// WriteAtomic writes b to path so a reader sees either the old content or all of the new (D132).
// Each call writes its own temp file in path's directory and renames it into place, so
// concurrent writers can't mix their bytes. A shared temp name let two watchers interleave
// their writes into one file and publish the mix.
func WriteAtomic(path string, b []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, perm)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
