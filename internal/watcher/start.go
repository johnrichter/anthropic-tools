package watcher

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
)

// startupTimeout bounds how long start waits for a freshly spawned daemon
// to write its own pid file before reporting failure.
const startupTimeout = 3 * time.Second

func newStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Start the watch daemon if one is not already running",
		Long: `Idempotent: if a live watch daemon is already running (per --pid-file),
this reports it and does nothing further. Otherwise it spawns 'watch run'
detached from this invocation's own session and terminal, waits for the new
process to record its pid, and returns.`,
		Example: `  watch start
  watch start --transcripts-root /custom/projects --store-path /custom/cost.db`,
		Args: cobra.NoArgs,
		RunE: runStart,
	}
}

// runStart also serves as the root command's own RunE -- 'watch' with no
// subcommand behaves exactly like 'watch start', the auto-starting entry
// point a shell profile or session hook invokes without first checking
// whether an instance is already up.
func runStart(cmd *cobra.Command, _ []string) error {
	const subsystem = "start"
	cfg, err := loadConfig(cmd)
	if err != nil {
		return fail(cmd, subsystem, err)
	}

	if pid, running, err := IsRunning(cfg.PIDFile); err != nil {
		return fail(cmd, subsystem, err)
	} else if running {
		return finishSuccess(cmd, map[string]any{"status": "already_running", "pid": pid, "pid_file": cfg.PIDFile})
	}

	exe, err := os.Executable()
	if err != nil {
		return fail(cmd, subsystem, fmt.Errorf("watcher: resolve own executable: %w", err))
	}
	child := exec.Command(exe, "run",
		"--transcripts-root", cfg.TranscriptsRoot,
		"--store-path", cfg.StorePath,
		"--pid-file", cfg.PIDFile,
		"--poll-interval", cfg.PollInterval.String(),
	)
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // detach from this invocation's session/terminal.
	if err := child.Start(); err != nil {
		return fail(cmd, subsystem, fmt.Errorf("watcher: spawn daemon: %w", err))
	}
	go child.Wait() //nolint:errcheck // reaps the detached child; its exit is observed via the pid file, not here.

	if !awaitPID(cfg.PIDFile, startupTimeout) {
		return fail(cmd, subsystem, fmt.Errorf("watcher: daemon did not report a pid within %s of starting", startupTimeout))
	}
	pid, _, err := IsRunning(cfg.PIDFile)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	return finishSuccess(cmd, map[string]any{"status": "started", "pid": pid, "pid_file": cfg.PIDFile})
}

// awaitPID polls until pidFile names a live process or timeout elapses.
func awaitPID(pidFile string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if _, running, _ := IsRunning(pidFile); running {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// finishSuccess is the one-line path every start/stop/status command uses
// to emit a class-0 result carrying only data.
func finishSuccess(cmd *cobra.Command, data map[string]any) error {
	result, err := clikit.NewSuccess(commandPath(cmd), data)
	if err != nil {
		return err
	}
	return finish(cmd, result)
}
