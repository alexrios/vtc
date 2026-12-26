package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAFileThatCannotReplaceItsPathLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "summary.md")
	if err := os.MkdirAll(filepath.Join(path, "taken"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(path, []byte("# summary\n")); err == nil {
		t.Fatal("a file replaced a folder")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("folder holds %v, %v: want only the folder that was there", entries, err)
	}
}
