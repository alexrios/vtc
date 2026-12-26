package gitrepo_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/versatile-sh/vtc/internal/gitrepo"
)

const portableTree = "c61268c3a6b686e9767e58a5966b555f7f56e7c1"

func engines() map[string]gitrepo.Repo {
	return map[string]gitrepo.Repo{"git": {}, "native": {Now: time.Now, Environ: os.Environ()}}
}

func treeError(t *testing.T, repo gitrepo.Repo, dir string) string {
	t.Helper()
	g, ok := repo.Head(t.Context(), dir)
	if !ok {
		t.Fatalf("%s is not a repository", dir)
	}
	if (g.Tree == "") != (g.TreeError != "") {
		t.Fatalf("%s has the tree %q and the error %q", dir, g.Tree, g.TreeError)
	}
	return g.TreeError
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("this Windows account cannot make a symlink: %v", err)
		}
		t.Fatal(err)
	}
}

func TestAnEditedTreeHasTheSameHashOnEveryOperatingSystem(t *testing.T) {
	dir := committed(t, map[string]string{"README.md": "# fixture\n", "src/a.txt": "alpha\n", "src/deep/b.go": "package deep\n"})
	write(t, dir, map[string]string{"src/a.txt": "alpha\nbeta\n", "src/new.txt": "new\n"})
	if got := treeOf(t, dir); got != portableTree {
		t.Fatalf("tree %s, want %s on every operating system", got, portableTree)
	}
}

func TestASymlinkHashesWithTheSlashesGitRecords(t *testing.T) {
	dir := committed(t, map[string]string{"sub/target.txt": "t\n"}, "core.symlinks", "true")
	symlink(t, filepath.Join("sub", "target.txt"), filepath.Join(dir, "link"))
	git(t, dir, "add", "link")
	git(t, dir, "commit", "-q", "-m", "link")
	if got, want := treeOf(t, dir), git(t, dir, "rev-parse", "HEAD^{tree}"); got != want {
		t.Fatalf("tree %s, want the committed tree %s", got, want)
	}
}

func TestASymlinkCheckedOutAsAPlainFileIsRefused(t *testing.T) {
	for name, repo := range engines() {
		t.Run(name, func(t *testing.T) {
			dir := committed(t, map[string]string{"target.txt": "t\n"}, "core.symlinks", "true")
			link := filepath.Join(dir, "link")
			symlink(t, "target.txt", link)
			git(t, dir, "add", "link")
			git(t, dir, "commit", "-q", "-m", "link")
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			write(t, dir, map[string]string{"link": "target.txt"})
			if msg := treeError(t, repo, dir); msg != "" {
				t.Fatalf("tree error %q: with symlinks on, a symlink replaced by a plain file is a change git add records", msg)
			}
			git(t, dir, "config", "core.symlinks", "false")
			if msg := treeError(t, repo, dir); !strings.Contains(msg, "link is a symlink in git and a plain file on disk") {
				t.Fatalf("tree error %q: a symlink checked out as a plain file must be refused by name", msg)
			}
		})
	}
}

func TestPathsThatDifferOnlyByCaseOnOneFileAreRefused(t *testing.T) {
	for name, repo := range engines() {
		t.Run(name, func(t *testing.T) {
			dir := committed(t, map[string]string{"a.txt": "same\n"})
			linked := os.Link(filepath.Join(dir, "a.txt"), filepath.Join(dir, "A.txt")) == nil
			sha := git(t, dir, "rev-parse", "HEAD:a.txt")
			git(t, dir, "update-index", "--add", "--cacheinfo", "100644,"+sha+",A.txt")
			if linked {
				git(t, dir, "config", "core.ignorecase", "false")
				if msg := treeError(t, repo, dir); msg != "" {
					t.Fatalf("tree error %q: on a case-sensitive checkout two hard-linked names are two entries git hashes", msg)
				}
			}
			git(t, dir, "config", "core.ignorecase", "true")
			if msg := treeError(t, repo, dir); !strings.Contains(msg, "A.txt and a.txt differ only by case") {
				t.Fatalf("tree error %q: two index paths that are one file on disk must be refused", msg)
			}
		})
	}
}

func TestPathsThatDifferOnlyByCaseOnTwoFilesAreHashed(t *testing.T) {
	dir := committed(t, map[string]string{"a.txt": "lower\n"})
	write(t, dir, map[string]string{"A.txt": "upper\n"})
	if data, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(data) != "lower\n" {
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			t.Skip("this file system folds case")
		}
		t.Fatalf("a.txt reads %q, %v after A.txt was written", data, err)
	}
	git(t, dir, "add", "A.txt")
	git(t, dir, "commit", "-q", "-m", "upper")
	git(t, dir, "config", "core.ignorecase", "true")
	for name, repo := range engines() {
		if msg := treeError(t, repo, dir); msg != "" {
			t.Fatalf("%s: tree error %q: two real files must be hashed", name, msg)
		}
	}
}
