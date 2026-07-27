package watcher

import (
	"github.com/spf13/cobra"
)

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Report whether a watch daemon is running",
		Long: `Reads --pid-file and reports the running/not_running state and, when
running, its pid. Always a success result either way -- neither state is an
error for status to report.`,
		Example: `  watch status`,
		Args:    cobra.NoArgs,
		RunE:    runStatus,
	}
}

func runStatus(cmd *cobra.Command, _ []string) error {
	const subsystem = "status"
	cfg, err := loadConfig(cmd)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	pid, running, err := IsRunning(cfg.PIDFile)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	if !running {
		return finishSuccess(cmd, map[string]any{"status": "not_running", "pid_file": cfg.PIDFile})
	}
	return finishSuccess(cmd, map[string]any{"status": "running", "pid": pid, "pid_file": cfg.PIDFile})
}
