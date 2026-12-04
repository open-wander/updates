package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path"
)

// writeIfChanged writes data to v1/<product>/latest.json under root and
// reports whether the file changed. Identical content leaves the file alone,
// so its mtime and the git history stay untouched. The write goes to a temp
// file in the same directory and is renamed into place, so a reader never sees
// a partial file.
func writeIfChanged(root, product string, data []byte) (changed bool, err error) {
	if err := os.MkdirAll(root, 0o755); err != nil { // #nosec G301 -- the output root is public repository content
		return false, err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return false, err
	}
	defer r.Close()

	dir := path.Join("v1", product)
	file := path.Join(dir, "latest.json")

	old, err := r.ReadFile(file)
	switch {
	case err == nil:
		if bytes.Equal(old, data) {
			return false, nil
		}
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	}

	if err := r.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- product files are public
		return false, err
	}
	tmp, tmpName, err := createTemp(r, dir)
	if err != nil {
		return false, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = r.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return false, err
	}
	if err := tmp.Sync(); err != nil {
		return false, err
	}
	// Files are public and served to other users; the temp file starts 0600.
	if err := tmp.Chmod(0o644); err != nil { // #nosec G302 -- product files are public
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	if err := r.Rename(tmpName, file); err != nil {
		return false, err
	}
	ok = true
	return true, nil
}

// createTemp makes an exclusive temp file inside dir. os.Root has no
// CreateTemp, and the file must sit next to its target for the rename to be
// atomic.
func createTemp(r *os.Root, dir string) (*os.File, string, error) {
	for range 10 {
		name := path.Join(dir, ".latest-"+rand.Text()+".tmp")
		f, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return f, name, err
	}
	return nil, "", errors.New("could not create a temporary file")
}
