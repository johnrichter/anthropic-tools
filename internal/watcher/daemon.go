package watcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// stopPollInterval and stopTimeout bound how long Stop waits for a
// SIGTERM'd daemon to exit before giving up.
const (
	stopPollInterval = 100 * time.Millisecond
	stopTimeout      = 5 * time.Second
)

// WritePIDFile records this process's pid at pidFile, creating its parent
// directory if needed. start's spawned daemon calls this on entry; run
// calls it too when running in the foreground, so status/stop work the
// same way regardless of how the process was launched.
func WritePIDFile(pidFile string) error {
	if err := os.MkdirAll(filepath.Dir(pidFile), 0o755); err != nil {
		return fmt.Errorf("watcher: create pid file directory: %w", err)
	}
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		return fmt.Errorf("watcher: write pid file %s: %w", pidFile, err)
	}
	return nil
}

// RemovePIDFile deletes pidFile. A pid file already absent is not an error
// -- this is the cleanup half of the same lifecycle WritePIDFile starts,
// and it must be safe to run more than once (e.g. once from a deferred
// cleanup and once from an operator's own stop).
func RemovePIDFile(pidFile string) error {
	if err := os.Remove(pidFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("watcher: remove pid file %s: %w", pidFile, err)
	}
	return nil
}

// readPIDFile returns the pid recorded at pidFile, and false if no pid file
// exists there.
func readPIDFile(pidFile string) (pid int, found bool, err error) {
	raw, err := os.ReadFile(pidFile)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("watcher: read pid file %s: %w", pidFile, err)
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil {
		return 0, false, fmt.Errorf("watcher: pid file %s does not contain a pid: %w", pidFile, convErr)
	}
	return pid, true, nil
}

// processAlive reports whether pid names a live process, by probing it with
// the null signal -- the standard liveness check that never actually
// signals the process.
func processAlive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

// IsRunning reports whether the pid recorded at pidFile names a live
// process. A pid file recorded by a process that has since died (a stale
// pid file, e.g. after a crash) reports not-running rather than erroring --
// start treats that the same as no pid file at all and starts a fresh one.
func IsRunning(pidFile string) (pid int, running bool, err error) {
	pid, found, err := readPIDFile(pidFile)
	if err != nil || !found {
		return 0, false, err
	}
	return pid, processAlive(pid), nil
}

// Stop signals a running daemon to exit and waits up to stopTimeout for it
// to do so, removing pidFile once it has. wasRunning is false when no live
// daemon was found -- stopping an already-stopped watch is not an error,
// so a caller that only wants idempotent "make sure it's stopped" behavior
// can ignore it and just check err.
func Stop(pidFile string) (wasRunning bool, err error) {
	pid, running, err := IsRunning(pidFile)
	if err != nil {
		return false, err
	}
	if !running {
		return false, RemovePIDFile(pidFile) // clears a stale pid file left by a crashed process, if any.
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return true, fmt.Errorf("watcher: find running process %d: %w", pid, err)
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		return true, fmt.Errorf("watcher: signal process %d: %w", pid, err)
	}
	deadline := time.Now().Add(stopTimeout)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return true, RemovePIDFile(pidFile)
		}
		time.Sleep(stopPollInterval)
	}
	return true, fmt.Errorf("watcher: process %d did not exit within %s of SIGTERM", pid, stopTimeout)
}
