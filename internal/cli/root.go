// Package cli wires anthropic-tools' command tree onto internal/specs and
// internal/news.
//
// Every command emits exactly one clikit record to stdout and exits with
// that record's code; cobra's own usage and error printing is silenced so it
// never competes with that one record.
package cli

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
// return path without cobra printing anything itself -- the command that
// raised it has already emitted its record.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit code %d", e.code) }

// newRootCmd builds the command tree.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   cliout.Tool,
		Short: "Fetch Anthropic model specs/pricing, keep a rate history, and discover/extract Anthropic news",
		Long: strings.TrimLeft(`
anthropic fetches Anthropic's published model specs and pricing, keeps an
append-only history of list prices for cost repricing, and discovers/extracts
Anthropic news items.

A negotiated (contract) rate is never sourced from a fetch -- it is only ever
carried forward from a document this tool previously wrote, so a fresh fetch
never overwrites one. A field a fetch could not read is left blank with its
name recorded in that field's owner, never guessed.
`, "\n"),
		Example: strings.TrimLeft(`
  anthropic specs fetch
  anthropic specs rate-history append
  anthropic news discover --feed-url https://www.anthropic.com/rss.xml
  anthropic news extract --url https://www.anthropic.com/news/some-post
`, "\n"),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	flags := root.PersistentFlags()
	flags.String("config", "", "path to a YAML config file (flag > env > file > default)")
	flags.String("specs-out", config.DefaultSpecsOut, "specs/pricing document a fetch writes and a rate-history append reads by default")
	flags.String("rate-history", config.DefaultRateHistory, "append-only list-price rate history")
	flags.String("pricing-url", config.DefaultPricingURL, "Anthropic pricing page URL")
	flags.String("overview-url", config.DefaultOverviewURL, "Anthropic models-overview page URL")
	flags.String("caching-url", config.DefaultCachingURL, "Anthropic prompt-caching page URL")
	flags.String("batch-url", config.DefaultBatchURL, "Anthropic batch-processing page URL")
	flags.Duration("timeout", config.DefaultTimeout, "bound on each outbound page fetch")

	root.AddCommand(
		newSpecsCmd(),
		newNewsCmd(),
	)
	return root
}

// Execute runs the command tree and returns the process exit code.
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

// loadConfig resolves this invocation's settings from its --config flag.
func loadConfig(cmd *cobra.Command) (*config.Settings, error) {
	configFile, _ := cmd.Flags().GetString("config")
	return config.Load(cmd.Flags(), configFile)
}

// commandPath renders a command's full invocation as the token slice a
// clikit record requires.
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
// subsystem names the layer that raised it, so the diagnostic code says
// where to look.
func fail(cmd *cobra.Command, subsystem string, err error) error {
	result, buildErr := cliout.Failure(commandPath(cmd), subsystem, err)
	if buildErr != nil {
		return buildErr
	}
	return finish(cmd, result)
}

// usage emits the record for an invocation this command rejects outright.
func usage(cmd *cobra.Command, subsystem, message string) error {
	result, buildErr := cliout.Usage(commandPath(cmd), subsystem, message)
	if buildErr != nil {
		return buildErr
	}
	return finish(cmd, result)
}

// emitUsageError handles an error cobra raised before any subcommand ran --
// no record has been emitted yet, so this is the one place that builds one
// for that case.
func emitUsageError(cmd *cobra.Command, err error) int {
	diag, buildErr := clikit.NewError(
		"usage.cli.invalid_invocation",
		cliout.OneLine(err.Error()),
		clikit.Manual("run `"+cliout.Tool+" --help` (or `"+cliout.Tool+" <command> --help`) for valid flags and usage"),
		nil,
	)
	if buildErr != nil {
		fmt.Fprintln(os.Stderr, err)
		return clikit.StatusInternal.ExitCode()
	}
	cmdPath := []string{cliout.Tool}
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
