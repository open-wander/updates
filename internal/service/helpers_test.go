package service

import (
	"os"
	"path/filepath"
	"testing"
)

// Non-canonical whitespace layouts: re-marshalling would change the bytes.
const wanderJSON = `{
  "product": "wander",
  "latest": "0.1.5",
  "release_notes_url": "https://github.com/open-wander/wander/releases/tag/wander-v0.1.5",
  "min_supported": "0.1.0",
  "advisories": []
}
`

const rambleJSON = `{"product":"ramble",   "latest":"0.6.2","release_notes_url":"https://github.com/open-wander/ramble/releases/tag/v0.6.2","advisories":[]}`

func writeProduct(t *testing.T, dir, product, content string) {
	t.Helper()
	p := filepath.Join(dir, "v1", product)
	if err := os.MkdirAll(p, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "latest.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func goodDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeProduct(t, dir, "wander", wanderJSON)
	writeProduct(t, dir, "ramble", rambleJSON)
	return dir
}

func loadedStore(t *testing.T, dir string) *Store {
	t.Helper()
	src, err := NewDirSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore(src, discardLogger())
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	return st
}
