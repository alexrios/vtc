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

const (
	stillActive      = 259
	queryLimitedInfo = 0x1000
	startLimit       = 30 * time.Second
)

func TestMain(m *testing.M) {
	switch os.Getenv("VTC_TEST_ROLE") {
	case "parent":
		os.Exit(startSleeper())
	case "sleeper":
		time.Sleep(5 * time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func startSleeper() int {
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), "VTC_TEST_ROLE=sleeper")
	if err := child.Start(); err != nil {
		return 3
	}
	if err := os.WriteFile("child.pid", []byte(strconv.Itoa(child.Process.Pid)+"\n"), 0o644); err != nil {
		return 4
	}
	if os.Getenv("VTC_TEST_WAIT") != "" {
		_ = child.Wait()
	}
	return 0
}

func throughCmd(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32"))
	if sh, err := exec.LookPath("sh"); err == nil {
		t.Fatalf("%s is in the system folder, so the step would not run through cmd", sh)
	}
}

func treeStep(t *testing.T, dir string, wait bool) port.Invocation {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	step := port.Step{ID: "tree", Run: []string{`"` + bin + `"`}, Env: map[string]string{"VTC_TEST_ROLE": "parent"}}
	if wait {
		step.Env["VTC_TEST_WAIT"] = "1"
	}
	return port.Invocation{Step: step, Dir: dir, Log: filepath.Join(dir, "step.log"), TmpDir: filepath.Join(dir, "tmp")}
}

func readLog(t *testing.T, inv port.Invocation) string {
	t.Helper()
	data, err := os.ReadFile(inv.Log)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func written(path string) bool {
	raw, err := os.ReadFile(path)
	return err == nil && strings.HasSuffix(string(raw), "\n")
}

func childPID(t *testing.T, dir string) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	})
	return pid
}

func alive(pid int) bool {
	h, err := syscall.OpenProcess(queryLimitedInfo, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == stillActive
}

func waitDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for alive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("background process %d survived", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBackgroundProcessesDieWithTheirStep(t *testing.T) {
	throughCmd(t)
	inv := treeStep(t, t.TempDir(), false)
	if out := (local.Executor{Environ: os.Environ()}).Execute(t.Context(), inv); out.Status != schema.StatusPassed {
		t.Fatalf("outcome %+v\n%s", out, readLog(t, inv))
	}
	waitDead(t, childPID(t, inv.Dir))
}

func TestCancellationKillsTheWholeProcessTree(t *testing.T) {
	throughCmd(t)
	inv := treeStep(t, t.TempDir(), true)
	ctx, cancel := context.WithTimeout(t.Context(), startLimit)
	defer cancel()
	go func() {
		defer cancel()
		for ctx.Err() == nil && !written(filepath.Join(inv.Dir, "child.pid")) {
			time.Sleep(10 * time.Millisecond)
		}
	}()
	out := local.Executor{Environ: os.Environ()}.Execute(ctx, inv)
	if out.Status != schema.StatusCancelled || out.ExitCode != schema.NoExit {
		t.Fatalf("outcome %+v\n%s", out, readLog(t, inv))
	}
	waitDead(t, childPID(t, inv.Dir))
}

func TestTimeoutKillsTheWholeProcessTree(t *testing.T) {
	throughCmd(t)
	var inv port.Invocation
	var out port.Outcome
	for limit := time.Second; limit < startLimit; limit *= 4 {
		inv = treeStep(t, t.TempDir(), true)
		inv.Step.Timeout = limit
		out = local.Executor{Environ: os.Environ()}.Execute(t.Context(), inv)
		if written(filepath.Join(inv.Dir, "child.pid")) {
			break
		}
	}
	if out.Status != schema.StatusTimedOut || out.ExitCode != schema.NoExit {
		t.Fatalf("outcome %+v\n%s", out, readLog(t, inv))
	}
	waitDead(t, childPID(t, inv.Dir))
	if !strings.Contains(readLog(t, inv), "timed out") {
		t.Error("log does not say the step timed out")
	}
}

func TestAStepDiesWhenGateIsKilled(t *testing.T) {
	throughCmd(t)
	if dir := os.Getenv("VTC_TEST_KILLED"); dir != "" {
		inv := treeStep(t, dir, true)
		local.Executor{Environ: os.Environ()}.Execute(context.Background(), inv)
		return
	}
	dir := t.TempDir()
	helper := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAStepDiesWhenGateIsKilled$")
	helper.Env = append(os.Environ(), "VTC_TEST_KILLED="+dir)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = helper.Process.Kill() })
	for deadline := time.Now().Add(startLimit); !written(filepath.Join(dir, "child.pid")); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the helper vtc never started its step")
		}
	}
	pid := childPID(t, dir)
	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = helper.Wait()
	waitDead(t, pid)
}

func TestACommandKeepsItsOutputItsExitCodeAndItsCPUTime(t *testing.T) {
	throughCmd(t)
	inv := treeStep(t, t.TempDir(), false)
	inv.Step = port.Step{ID: "a", Run: []string{"echo first", "echo %FOO%& exit /b 4", "echo never"}, Env: map[string]string{"FOO": "from-cmd"}}
	out := local.Executor{Environ: os.Environ()}.Execute(t.Context(), inv)
	log := readLog(t, inv)
	if out.Status != schema.StatusFailed || out.ExitCode != 4 || !strings.Contains(log, "first") || !strings.Contains(log, "from-cmd") {
		t.Fatalf("outcome %+v\n%s", out, log)
	}
	if strings.Contains(log, "never") {
		t.Fatal("a command after the failure ran")
	}
	if out.UserCPU+out.SystemCPU <= 0 {
		t.Errorf("no CPU time: %+v", out)
	}
}
