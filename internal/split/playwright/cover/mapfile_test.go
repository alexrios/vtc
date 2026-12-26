package cover_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/versatile-sh/vtc/internal/split/playwright/cover"
)

func TestAMapThatCannotReplaceItsPathLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "e2e.json")
	if err := os.MkdirAll(filepath.Join(path, "taken"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := cover.Write(path, oldMap()); err == nil {
		t.Fatal("a map replaced a folder")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("folder holds %v, %v: want only the folder that was there", entries, err)
	}
}
