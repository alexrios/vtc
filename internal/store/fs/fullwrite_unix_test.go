//go:build unix

package fs_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/versatile-sh/vtc/internal/store/fs"
	"github.com/versatile-sh/vtc/schema"
)

func whileWritesAreCut(t *testing.T, write func() error) error {
	t.Helper()
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Fatal(err)
	}
	limit := old
	limit.Cur = 64
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	err := write()
	if restore := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); restore != nil {
		t.Fatal(restore)
	}
	return err
}

func onlyFile(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("folder holds %v, %v: want only %s", entries, err, filepath.Base(path))
	}
}

func TestAPassThatCannotBeWrittenWholeKeepsTheEarlierOne(t *testing.T) {
	passes := fs.Passes{Root: t.TempDir()}
	rec := schema.Pass{Gate: "check", Step: "test", Run: "first", Files: map[string]string{"a.go": "1"}}
	if err := passes.Save(rec); err != nil {
		t.Fatal(err)
	}
	rec.Run = strings.Repeat("second", 100)
	err := whileWritesAreCut(t, func() error { return passes.Save(rec) })
	if err == nil || !strings.Contains(err.Error(), "write the last pass of test") {
		t.Fatalf("error %v: a short write must be reported", err)
	}
	if got, ok := passes.Load("check", "test"); !ok || got.Run != "first" {
		t.Fatalf("pass %+v, %v after a short write, want the earlier one", got, ok)
	}
	onlyFile(t, filepath.Join(passes.Root, "check", "test.json"))
}

func TestTimesThatCannotBeWrittenWholeKeepTheEarlierOnes(t *testing.T) {
	times := fs.Times{Root: t.TempDir()}
	if _, err := times.Merge("test", "gotest", map[string]time.Duration{"m/a": time.Second}, nil); err != nil {
		t.Fatal(err)
	}
	err := whileWritesAreCut(t, func() error {
		_, err := times.Merge("test", "gotest", map[string]time.Duration{"m/b": time.Second}, nil)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "write times") {
		t.Fatalf("error %v: a short write must be reported", err)
	}
	if got, err := times.Load("test", "gotest"); err != nil || len(got) != 1 || got["m/a"] != time.Second {
		t.Fatalf("times %v, %v after a short write, want the earlier ones", got, err)
	}
	onlyFile(t, times.Path("test"))
}
