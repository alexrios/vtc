//go:build unix

package impact_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/versatile-sh/vtc/internal/split/gotest/impact"
)

func TestAMapThatCannotBeWrittenWholeKeepsTheEarlierOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "impact.json")
	if err := (impact.Map{GoVersion: "go1", Key: "first"}).Save(path); err != nil {
		t.Fatal(err)
	}
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Fatal(err)
	}
	limit := old
	limit.Cur = 16
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	err := impact.Map{GoVersion: "go1", Key: "second"}.Save(path)
	if restore := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); restore != nil {
		t.Fatal(restore)
	}
	if err == nil || !strings.Contains(err.Error(), "write the impact map") {
		t.Fatalf("error %v: a short write must be reported", err)
	}
	if m, ok, err := impact.Load(path); err != nil || !ok || m.Key != "first" {
		t.Fatalf("map %q, %v, %v after a short write, want the earlier one", m.Key, ok, err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatalf("folder holds %v, %v: want only the map", entries, err)
	}
}
