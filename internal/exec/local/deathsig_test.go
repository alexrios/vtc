//go:build unix

package local_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/versatile-sh/vtc/internal/exec/local"
	"github.com/versatile-sh/vtc/port"
	"github.com/versatile-sh/vtc/schema"
)

func pidIn(path string) (int, bool) {
	raw, err := os.ReadFile(path)
	if err != nil || !strings.HasSuffix(string(raw), "\n") {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	return pid, err == nil
}

func running(pid int) bool {
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	state := strings.TrimSpace(string(out))
	return err == nil && state != "" && state[0] != 'Z'
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); running(pid); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d of the step survived", pid)
		}
	}
}

func orphanStep(dir string) port.Invocation {
	return port.Invocation{Step: port.Step{ID: "orphan", Run: []string{"echo $$ > child.pid; exec sleep 300"}}, Dir: dir, Log: filepath.Join(dir, "orphan.log"), TmpDir: filepath.Join(dir, "tmp")}
}

func TestAStepDiesWhenGateIsKilled(t *testing.T) {
	killGate(t, "^TestAStepDiesWhenGateIsKilled$", true)
}

func TestAStepDiesWhenItsKilledGateIsNotReaped(t *testing.T) {
	killGate(t, "^TestAStepDiesWhenItsKilledGateIsNotReaped$", false)
}

func killGate(t *testing.T, name string, reap bool) {
	t.Helper()
	if dir := os.Getenv("VTC_TEST_KILLED"); dir != "" {
		local.Executor{Environ: os.Environ()}.Execute(context.Background(), orphanStep(dir))
		return
	}
	dir := t.TempDir()
	helper := exec.CommandContext(t.Context(), os.Args[0], "-test.run="+name)
	helper.Env = append(os.Environ(), "VTC_TEST_KILLED="+dir)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = helper.Process.Kill()
		_ = helper.Wait()
	})
	pid, ok := 0, false
	for deadline := time.Now().Add(10 * time.Second); !ok; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the helper vtc never started its step")
		}
		pid, ok = pidIn(filepath.Join(dir, "child.pid"))
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if reap {
		_ = helper.Wait()
	}
	waitGone(t, pid)
}

func TestAStoppedStepLeavesNoProcess(t *testing.T) {
	for _, gentle := range []bool{false, true} {
		dir := t.TempDir()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		go func() {
			defer cancel()
			for ctx.Err() == nil {
				if _, ok := pidIn(filepath.Join(dir, "child.pid")); ok {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		inv := orphanStep(dir)
		inv.Gentle = gentle
		out := local.Executor{Environ: os.Environ()}.Execute(ctx, inv)
		if out.Status != schema.StatusCancelled || out.ExitCode != schema.NoExit {
			t.Fatalf("gentle %t: outcome %+v", gentle, out)
		}
		if log, err := os.ReadFile(inv.Log); err != nil || strings.Contains(string(log), "kill the process group") {
			t.Fatalf("gentle %t: log %q, %v", gentle, log, err)
		}
		pid, ok := pidIn(filepath.Join(dir, "child.pid"))
		if !ok {
			t.Fatalf("gentle %t: the step never started", gentle)
		}
		waitGone(t, pid)
	}
}
