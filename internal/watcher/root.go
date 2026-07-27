package watcher

// This file wires watch's own command tree onto its collection logic, the
// same way internal/cli wires the anthropic surface onto internal/specs --
// a second, thin cobra layer over this package's own discovery/ingest
// functions rather than a separate internal/cli-shaped package, since
// watch's whole command surface is four small verbs.
//
// Every command emits exactly one clikit record to stdout and exits with
// that record's code, exactly as the anthropic surface does; cobra's own
// usage/error printing is silenced so it never competes with that record.

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	"github.com/spf13/cobra"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
	"github.com/johnrichter/anthropic-tools/internal/config"
)

// exitError carries a clikit-derived exit code up through cobra's error
// return path without cobra printing anything itself.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit code %d", e.code) }

// newRootCmd builds watch's command tree.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   cliout.WatchTool,
		Short: "Auto-starting session cost-watcher: self-collect Claude Code transcripts into the cost store",
		Long: strings.TrimLeft(`
watch discovers canonical local Claude Code session transcripts, prices and
ledgers every new turn into the cost store (ai-shared-lib's cost package),
and records the per-turn dimensions that store does not carry itself
(service tier, duration, time-correlated skill) alongside it. It only ever
writes -- querying the store back out is the cost package's job, not this
one's.

Running watch with no subcommand is the same as 'watch start': idempotent,
safe to invoke from anywhere (a shell profile, a session hook) without
first checking whether an instance is already running.
`, "\n"),
		Example: strings.TrimLeft(`
  watch start
  watch status
  watch run --once
  watch stop
`, "\n"),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE:          runStart,
	}
	flags := root.PersistentFlags()
	flags.String("config", "", "path to a YAML config file (flag > env > file > default)")
	flags.String("transcripts-root", config.DefaultTranscriptsRoot(), "canonical Claude Code session-log root to scan")
	flags.String("store-path", config.DefaultStorePath(), "cost store SQLite file to write to")
	flags.String("pid-file", config.DefaultPIDFile(), "file tracking the running watch daemon's process id")
	flags.Duration("poll-interval", config.DefaultPollInterval, "how often a running watch rescans for new or appended transcripts")

	root.AddCommand(
		newStartCmd(),
		newStopCmd(),
		newStatusCmd(),
		newRunCmd(),
	)
	return root
}

// Execute runs watch's command tree and returns the process exit code.
func Execute() int {
	root := newRootCmd()
	ranCmd, err := root.ExecuteC()
	if err == nil {
		return 0
	}
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	return emitUsageError(ranCmd, err)
}

// loadConfig resolves this invocation's settings from its --config flag and
// persistent flags.
func loadConfig(cmd *cobra.Command) (*config.WatchSettings, error) {
	configFile, _ := cmd.Flags().GetString("config")
	return config.LoadWatch(cmd.Flags(), configFile)
}

// runtimeConfig maps resolved settings onto the plain Config RunOnce/RunLoop
// take, keeping this package's collection logic decoupled from koanf.
func runtimeConfig(s *config.WatchSettings) Config {
	return Config{
		TranscriptsRoot: s.TranscriptsRoot,
		StorePath:       s.StorePath,
		PIDFile:         s.PIDFile,
		PollInterval:    s.PollInterval,
	}
}

func commandPath(cmd *cobra.Command) []string { return strings.Fields(cmd.CommandPath()) }

// finish emits result and turns it into cobra's error-return path.
func finish(cmd *cobra.Command, result *clikit.Result) error {
	if err := clikit.Emit(cmd.OutOrStdout(), result); err != nil {
		return err
	}
	if result.ExitCode == 0 {
		return nil
	}
	return &exitError{code: result.ExitCode}
}

// fail emits the record for an error the command could not complete through.
func fail(cmd *cobra.Command, subsystem string, err error) error {
	result, buildErr := cliout.WatchFailure(commandPath(cmd), subsystem, err)
	if buildErr != nil {
		return buildErr
	}
	return finish(cmd, result)
}

// usage emits the record for an invocation this command rejects outright.
func usage(cmd *cobra.Command, subsystem, message string) error {
	result, buildErr := cliout.WatchUsage(commandPath(cmd), subsystem, message)
	if buildErr != nil {
		return buildErr
	}
	return finish(cmd, result)
}

// emitUsageError handles an error cobra raised before any subcommand ran.
func emitUsageError(cmd *cobra.Command, err error) int {
	diag, buildErr := clikit.NewError(
		"usage.cli.invalid_invocation",
		cliout.OneLine(err.Error()),
		clikit.Manual("run `"+cliout.WatchTool+" --help` (or `"+cliout.WatchTool+" <command> --help`) for valid flags and usage"),
		nil,
	)
	if buildErr != nil {
		fmt.Fprintln(os.Stderr, err)
		return clikit.StatusInternal.ExitCode()
	}
	cmdPath := []string{cliout.WatchTool}
	if cmd != nil {
		if p := commandPath(cmd); len(p) > 0 {
			cmdPath = p
		}
	}
	result, buildErr := clikit.NewUsage(cmdPath, nil, []clikit.Diagnostic{diag}, nil)
	if buildErr != nil {
		fmt.Fprintln(os.Stderr, err)
		return clikit.StatusInternal.ExitCode()
	}
	if emitErr := clikit.Emit(os.Stdout, result); emitErr != nil {
		fmt.Fprintln(os.Stderr, emitErr)
	}
	return result.ExitCode
}
