package watcher

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
)

func newStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop a running watch daemon",
		Long: `Signals the daemon recorded at --pid-file (SIGTERM) and waits for it to
exit, then removes the pid file. Reports precondition_unmet, not success, when
no daemon is running there -- 'watch start' is the fix, not a silent no-op.`,
		Example: `  watch stop`,
		Args:    cobra.NoArgs,
		RunE:    runStop,
	}
}

func runStop(cmd *cobra.Command, _ []string) error {
	const subsystem = "stop"
	cfg, err := loadConfig(cmd)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	wasRunning, err := Stop(cfg.PIDFile)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	if !wasRunning {
		return fail(cmd, subsystem, cliout.NotRunning(fmt.Errorf("no watch daemon recorded at %s", cfg.PIDFile)))
	}
	return finishSuccess(cmd, map[string]any{"status": "stopped", "pid_file": cfg.PIDFile})
}
