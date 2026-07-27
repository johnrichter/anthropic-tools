package watcher

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
)

func newRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run collection in the foreground: one pass, or loop until signaled",
		Long: `Discovers canonical Claude Code session transcripts under --transcripts-root
and ingests every new turn into the cost store at --store-path, exactly as
'watch start' does through its spawned daemon. --once runs a single pass and
exits, with no pid file involved -- for a one-off collection or a scripted
check, not the daemon lifecycle.

Without --once this loops every --poll-interval until it receives SIGINT or
SIGTERM, recording its own pid the same way the daemon start spawns does, so
'watch status'/'watch stop' work identically regardless of how this process
was launched. It refuses to start a second loop against a pid file that
already names a live process.`,
		Example: `  watch run --once
  watch run`,
		Args: cobra.NoArgs,
		RunE: runRun,
	}
	cmd.Flags().Bool("once", false, "run a single collection pass and exit, instead of looping until signaled")
	return cmd
}

func runRun(cmd *cobra.Command, _ []string) error {
	const subsystem = "run"
	cfg, err := loadConfig(cmd)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	once, err := cmd.Flags().GetBool("once")
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	rtCfg := runtimeConfig(cfg)

	if once {
		summary, err := RunOnce(rtCfg)
		if err != nil {
			return fail(cmd, subsystem, err)
		}
		return finishSuccess(cmd, summaryData(summary))
	}

	if pid, running, err := IsRunning(cfg.PIDFile); err != nil {
		return fail(cmd, subsystem, err)
	} else if running {
		return fail(cmd, subsystem, cliout.AlreadyRunning(fmt.Errorf("pid %d already recorded at %s", pid, cfg.PIDFile)))
	}
	if err := WritePIDFile(cfg.PIDFile); err != nil {
		return fail(cmd, subsystem, err)
	}
	defer func() { _ = RemovePIDFile(cfg.PIDFile) }() //nolint:errcheck // best-effort cleanup; does not change this run's own outcome.

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var last Summary
	if err := RunLoop(ctx, rtCfg, func(s Summary, _ error) { last = s }); err != nil {
		return fail(cmd, subsystem, err)
	}
	return finishSuccess(cmd, summaryData(last))
}

// summaryData renders a Summary as the data map a run result carries.
func summaryData(s Summary) map[string]any {
	return map[string]any{
		"transcripts_scanned": s.TranscriptsScanned,
		"events_ingested":     s.EventsIngested,
		"unmappable_events":   s.UnmappableEvents,
		"errors_flagged":      s.ErrorsFlagged,
		"dimensions_recorded": s.DimensionsRecorded,
	}
}
