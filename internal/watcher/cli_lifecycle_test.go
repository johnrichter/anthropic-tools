package watcher

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// buildWatchBinary compiles cmd/watch once per test binary invocation and
// returns the built executable's path -- exercises the actual auto-start
// entry point (bare `watch`, spawning a detached `watch run` child) rather
// than only the in-process RunStart/RunLoop functions the rest of this
// package's tests call directly.
func buildWatchBinary(t *testing.T) string {
	t.Helper()
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	bin := filepath.Join(t.TempDir(), "watch")
	build := exec.Command("go", "build", "-o", bin, "./cmd/watch")
	build.Dir = repoRoot
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/watch: %v\n%s", err, out)
	}
	return bin
}

// runWatch invokes bin with args against an isolated pid-file/transcripts-root/store-path
// rooted under home, decoding the single clikit JSON record it emits on stdout and
// returning its "data" payload -- where start/stop/status/run all put their fields.
func runWatch(t *testing.T, bin string, home string, args ...string) map[string]any {
	t.Helper()
	base := []string{
		"--pid-file", filepath.Join(home, "watch.pid"),
		"--transcripts-root", filepath.Join(home, "transcripts"),
		"--store-path", filepath.Join(home, "cost.db"),
		"--poll-interval", "50ms",
	}
	cmd := exec.Command(bin, append(args, base...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	_ = cmd.Run() // a non-zero exit is a valid clikit result (e.g. status=not_running); decode regardless.
	var envelope struct {
		Status string         `json:"status"`
		Data   map[string]any `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil {
		t.Fatalf("decode clikit record from %v: %v\nstdout=%s\nstderr=%s", args, err, stdout.String(), stderr.String())
	}
	if envelope.Data == nil {
		return map[string]any{"__envelope_status": envelope.Status}
	}
	envelope.Data["__envelope_status"] = envelope.Status
	return envelope.Data
}

// TestCLI_AutoStartLifecycle drives the real compiled binary through the exact
// sequence a shell profile / session hook exercises: bare invocation (root
// command == start) spawns a detached daemon, a second bare invocation is a
// idempotent no-op against the already-running one, status reflects both
// states, and stop terminates it and clears the pid file.
func TestCLI_AutoStartLifecycle(t *testing.T) {
	bin := buildWatchBinary(t)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "transcripts"), 0o755); err != nil {
		t.Fatal(err)
	}

	statusBefore := runWatch(t, bin, home, "status")
	if statusBefore["status"] != "not_running" {
		t.Fatalf("status before start: got %v, want not_running", statusBefore["status"])
	}

	started := runWatch(t, bin, home) // bare invocation == start
	if started["status"] != "started" {
		t.Fatalf("bare invocation (auto-start): got %+v, want status=started", started)
	}
	pid, ok := started["pid"].(float64)
	if !ok || pid <= 0 {
		t.Fatalf("bare invocation: got pid %v, want a positive pid", started["pid"])
	}

	if _, err := os.Stat(filepath.Join(home, "watch.pid")); err != nil {
		t.Fatalf("expected pid file to exist after auto-start: %v", err)
	}

	statusRunning := runWatch(t, bin, home, "status")
	if statusRunning["status"] != "running" {
		t.Fatalf("status after start: got %+v, want status=running", statusRunning)
	}
	if statusRunning["pid"] != started["pid"] {
		t.Errorf("status pid %v does not match started pid %v", statusRunning["pid"], started["pid"])
	}

	// Idempotency: a second bare invocation while one is already running
	// must not spawn a second daemon or error, and must report the same pid.
	startedAgain := runWatch(t, bin, home)
	if startedAgain["status"] != "already_running" {
		t.Fatalf("second bare invocation: got %+v, want status=already_running", startedAgain)
	}
	if startedAgain["pid"] != started["pid"] {
		t.Errorf("second invocation reports pid %v, want the original daemon's pid %v", startedAgain["pid"], started["pid"])
	}

	stopped := runWatch(t, bin, home, "stop")
	if stopped["status"] != "stopped" {
		t.Fatalf("stop: got %+v, want status=stopped", stopped)
	}

	if _, err := os.Stat(filepath.Join(home, "watch.pid")); !os.IsNotExist(err) {
		t.Fatalf("expected pid file removed after stop, stat err=%v", err)
	}

	statusAfterStop := runWatch(t, bin, home, "status")
	if statusAfterStop["status"] != "not_running" {
		t.Fatalf("status after stop: got %+v, want status=not_running", statusAfterStop)
	}

	// A second stop, with nothing running, is a documented precondition_unmet (per stop's own
	// contract), not a silent no-op success and not an internal error.
	stopAgain := runWatch(t, bin, home, "stop")
	if stopAgain["__envelope_status"] != "precondition_unmet" {
		t.Fatalf("stopping an already-stopped daemon: got envelope status %v, want precondition_unmet: %+v", stopAgain["__envelope_status"], stopAgain)
	}
}

// TestCLI_RunOnceCollectsIntoStoreThroughTheBinary is a thinner end-to-end
// check that `watch run --once` -- the same path the daemon loop drives --
// actually ingests a transcript fixture into the store when invoked as a
// real subprocess, not just through the in-process RunOnce tests elsewhere
// in this package.
func TestCLI_RunOnceCollectsIntoStoreThroughTheBinary(t *testing.T) {
	bin := buildWatchBinary(t)
	home := t.TempDir()
	writeFixtureTree(t, filepath.Join(home, "transcripts"))

	result := runWatch(t, bin, home, "run", "--once")
	if result["events_ingested"] == nil {
		t.Fatalf("run --once: got %+v, missing events_ingested", result)
	}
	if got, ok := result["events_ingested"].(float64); !ok || got <= 0 {
		t.Fatalf("run --once: got events_ingested=%v, want > 0", result["events_ingested"])
	}
	if _, err := os.Stat(filepath.Join(home, "cost.db")); err != nil {
		t.Fatalf("expected cost store file to exist after run --once: %v", err)
	}
}
