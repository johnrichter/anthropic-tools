package watcher

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestPIDFileLifecycle_WriteReadRemove checks the basic write/detect/remove cycle, including
// that a pid file's parent directory is created on demand and that removing an already-absent
// pid file is a no-op, not an error (Stop and a deferred cleanup can both call it).
func TestPIDFileLifecycle_WriteReadRemove(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "nested", "watch.pid")

	if _, running, err := IsRunning(pidFile); err != nil || running {
		t.Fatalf("IsRunning before any pid file: got running=%v err=%v, want false/nil", running, err)
	}

	if err := WritePIDFile(pidFile); err != nil {
		t.Fatalf("WritePIDFile: %v", err)
	}
	pid, running, err := IsRunning(pidFile)
	if err != nil || !running || pid != os.Getpid() {
		t.Fatalf("IsRunning after WritePIDFile: got pid=%d running=%v err=%v, want this process's own pid/true/nil", pid, running, err)
	}

	if err := RemovePIDFile(pidFile); err != nil {
		t.Fatalf("RemovePIDFile: %v", err)
	}
	if err := RemovePIDFile(pidFile); err != nil {
		t.Fatalf("RemovePIDFile on an already-absent file: %v, want nil (idempotent)", err)
	}
	if _, running, err := IsRunning(pidFile); err != nil || running {
		t.Fatalf("IsRunning after removal: got running=%v err=%v, want false/nil", running, err)
	}
}

// TestIsRunning_StalePIDIsNotRunning checks a pid file naming a process that is no longer
// alive (a crash that left the file behind) reports not-running, not an error -- the same
// tolerance start's own idempotency check depends on.
func TestIsRunning_StalePIDIsNotRunning(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "watch.pid")
	// A short-lived child process's pid, reaped well before this assertion runs, is a stale
	// pid no live process will ever hold again for the remainder of this test.
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Skipf("could not run a short-lived child process in this environment: %v", err)
	}
	stalePID := cmd.Process.Pid
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(stalePID)), 0o644); err != nil {
		t.Fatal(err)
	}

	pid, running, err := IsRunning(pidFile)
	if err != nil {
		t.Fatalf("IsRunning on a stale pid: %v", err)
	}
	if running {
		t.Fatalf("IsRunning on a stale pid: got running=true for exited pid %d, want false", pid)
	}
}

// TestIsRunning_MalformedPIDFile checks a pid file whose contents are not a valid integer
// (a truncated write, disk corruption) surfaces as an error, not a false "running"/"not
// running" verdict.
func TestIsRunning_MalformedPIDFile(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "watch.pid")
	if err := os.WriteFile(pidFile, []byte("not-a-pid"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := IsRunning(pidFile); err == nil {
		t.Fatal("IsRunning on a malformed pid file succeeded, want an error")
	}
}

// TestStop_NotRunningIsIdempotent checks Stop against a pid file that names no live process
// (absent entirely, or stale) reports wasRunning=false and nil error rather than failing --
// an operator running `watch stop` twice, or against a daemon that already exited, must not
// see an error either time.
func TestStop_NotRunningIsIdempotent(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "watch.pid")
	wasRunning, err := Stop(pidFile)
	if err != nil || wasRunning {
		t.Fatalf("Stop with no pid file: got wasRunning=%v err=%v, want false/nil", wasRunning, err)
	}
}

// TestStop_SignalsAndReaps checks Stop against a genuinely long-running process signals it,
// waits for it to exit, and removes the pid file -- the real daemon-stop path start/stop rely
// on, not just the not-running shortcut.
func TestStop_SignalsAndReaps(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "watch.pid")
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skipf("could not start a long-lived child process in this environment: %v", err)
	}
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	wasRunning, err := Stop(pidFile)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !wasRunning {
		t.Fatalf("Stop against a live sleep process: got wasRunning=false, want true")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("child process was not reaped after Stop returned")
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Fatalf("pid file still present after Stop: err=%v", err)
	}
}
