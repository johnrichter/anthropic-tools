// This file wires roster-currency's own command tree onto this package's check logic, the same
// way internal/watcher wires watch onto its own collection logic: a second, thin cobra layer
// over one package's own functions rather than a separate internal/cli-shaped package, since
// this binary's whole surface is one verb.
//
// It emits exactly one clikit record to stdout and exits with that record's code, exactly as the
// anthropic and watch surfaces do; cobra's own usage/error printing is silenced so it never
// competes with that one record. Generic failure classification (network, HTTP status, the
// vendor-fetch errors internal/specs raises) is shared with the anthropic surface via
// internal/cliout.Failure -- it names no tool, so reusing it here attaches no "anthropic"-shaped
// message to a roster-currency record.
package rostercurrency

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
	"github.com/johnrichter/anthropic-tools/internal/config"
	"github.com/johnrichter/anthropic-tools/internal/specs"
)

// Tool is this binary's own name: command[0] of every record it emits.
const Tool = "roster-currency"

// exitError carries a clikit-derived exit code up through cobra's error return path without
// cobra printing anything itself -- the command that raised it has already emitted its record.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit code %d", e.code) }

// newRootCmd builds roster-currency's one-verb command tree.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   Tool,
		Short: "Detect a released Claude model missing from the pinned model roster",
		Long: strings.TrimLeft(`
roster-currency compares Anthropic's currently published model set against the
model roster at a pinned git ref. For every released model the roster has no
row for, it writes a PROPOSED row -- valid against the roster's own JSON
Schema, filled only from published specs -- to --out for human review, and
opens a roster-stale finding in --feedback-register naming that review as the
refresh action.

A field it cannot source from a published page, notably the cross-family
ordering rank, is left explicitly unestablished rather than guessed. This
check never writes to the roster itself: the only write to
ai-shared-lib/schemas/ is a human-approved commit made outside this tool.
`, "\n"),
		Example: strings.TrimLeft(`
  roster-currency --roster-repo ai-shared-lib --roster-ref schemas/model-roster/v1.0.0
  roster-currency --release-feed testdata/release-feed.json --roster-repo ai-shared-lib --roster-ref schemas/model-roster/v1.0.0
`, "\n"),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE:          runCheck,
	}
	flags := root.Flags()
	flags.String("release-feed", "", "specs document to check instead of a live vendor-page fetch (for a fixture or a prior `anthropic specs fetch` run)")
	flags.String("roster-repo", "ai-shared-lib", "path to the ai-shared-lib checkout the roster is read from")
	flags.String("roster-ref", "", "git tag or commit the roster is pinned to -- required")
	flags.String("out", "roster-currency-report.json", "path the proposed row(s) are written to for review")
	flags.String("feedback-register", "feedback.json", "feedback register a roster-stale finding is opened in")
	flags.String("pricing-url", config.DefaultPricingURL, "Anthropic pricing page URL (live fetch only)")
	flags.String("overview-url", config.DefaultOverviewURL, "Anthropic models-overview page URL (live fetch only)")
	flags.String("caching-url", config.DefaultCachingURL, "Anthropic prompt-caching page URL (live fetch only)")
	flags.String("batch-url", config.DefaultBatchURL, "Anthropic batch-processing page URL (live fetch only)")
	flags.Duration("timeout", config.DefaultTimeout, "bound on each outbound page fetch (live fetch only)")
	return root
}

// Execute runs roster-currency's command tree and returns the process exit code.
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

func runCheck(cmd *cobra.Command, _ []string) error {
	const subsystem = "roster_currency"

	rosterRepo, _ := cmd.Flags().GetString("roster-repo")
	rosterRef, _ := cmd.Flags().GetString("roster-ref")
	releaseFeed, _ := cmd.Flags().GetString("release-feed")
	out, _ := cmd.Flags().GetString("out")
	feedbackPath, _ := cmd.Flags().GetString("feedback-register")

	if strings.TrimSpace(rosterRef) == "" {
		return usage(cmd, subsystem, "--roster-ref is required: the exact tag or commit the roster is pinned to")
	}

	rosterIDs, err := PinnedRosterIDs(cmd.Context(), rosterRepo, rosterRef)
	if err != nil {
		return preconditionUnmet(cmd, subsystem, err)
	}

	doc, err := discover(cmd, releaseFeed)
	if err != nil {
		return err
	}

	report, diags, err := Check(doc, rosterIDs, rosterRef)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	if len(diags) > 0 {
		// A proposed row this check built failed its own schema validation -- a defect in this
		// check, not a roster-stale finding, so it is reported as internal rather than folded
		// into the gate-negative outcome below.
		result, buildErr := clikit.NewInternal(commandPath(cmd), map[string]any{"roster_ref": rosterRef}, diags, nil)
		if buildErr != nil {
			return buildErr
		}
		return finish(cmd, result)
	}

	if err := SaveReport(out, report); err != nil {
		return fail(cmd, subsystem, err)
	}

	if len(report.NewModels) == 0 {
		result, buildErr := clikit.NewSuccess(commandPath(cmd), map[string]any{
			"roster_ref":    rosterRef,
			"checked_count": report.CheckedCount,
			"out":           out,
		})
		if buildErr != nil {
			return buildErr
		}
		return finish(cmd, result)
	}

	return finish(cmd, staleResult(cmd, report, out, feedbackPath))
}

// discover produces the discovery document runCheck compares against the roster: releaseFeed
// when non-empty (a fixture or a prior fetch), otherwise a live fetch of the configured vendor
// pages -- the same discovery internal/specs' own "anthropic specs fetch" performs.
func discover(cmd *cobra.Command, releaseFeed string) (*specs.Document, error) {
	const subsystem = "roster_currency"
	if releaseFeed != "" {
		doc, err := specs.LoadDocument(releaseFeed)
		if err != nil {
			return nil, fail(cmd, subsystem, err)
		}
		if doc == nil {
			return nil, fail(cmd, subsystem, cliout.NotFound(fmt.Errorf("no release feed at %s", releaseFeed)))
		}
		return doc, nil
	}

	timeout, _ := cmd.Flags().GetDuration("timeout")
	pricingURL, _ := cmd.Flags().GetString("pricing-url")
	overviewURL, _ := cmd.Flags().GetString("overview-url")
	cachingURL, _ := cmd.Flags().GetString("caching-url")
	batchURL, _ := cmd.Flags().GetString("batch-url")

	fetcher := specs.NewFetcher(timeout)
	doc, err := fetcher.Fetch(cmd.Context(), specs.Options{
		PricingURL:  pricingURL,
		OverviewURL: overviewURL,
		CachingURL:  cachingURL,
		BatchURL:    batchURL,
	})
	if err != nil {
		return nil, fail(cmd, subsystem, err)
	}
	return doc, nil
}

// staleResult builds the gate-negative record for one or more released models missing from the
// roster: it opens the roster-stale finding in feedbackPath, naming reportPath's review as the
// refresh action, before building the record.
func staleResult(cmd *cobra.Command, report Report, reportPath, feedbackPath string) *clikit.Result {
	ids := make([]string, len(report.NewModels))
	for i, f := range report.NewModels {
		ids[i] = f.ID
	}

	reg, err := LoadFeedbackRegister(feedbackPath)
	if err != nil {
		return mustFail(cmd, "roster_currency", err)
	}
	reg, entry := OpenRosterStaleFinding(reg, ids, report.RosterRef, reportPath, time.Now().UTC().Format("2006-01-02"))
	if err := SaveFeedbackRegister(feedbackPath, reg); err != nil {
		return mustFail(cmd, "roster_currency", err)
	}

	diag, buildErr := clikit.NewError(
		"gate_negative.roster_currency.roster_stale",
		cliout.OneLine(fmt.Sprintf("%d released model(s) missing from the roster at %s: %s", len(ids), report.RosterRef, strings.Join(ids, ", "))),
		clikit.Manual("review the proposed row(s) in "+reportPath+" and land a human-approved commit to ai-shared-lib/schemas/model-roster/model-roster.json"),
		map[string]any{"new_model_ids": ids},
	)
	if buildErr != nil {
		return mustInternal(cmd, buildErr)
	}
	result, buildErr := clikit.NewGateNegative(commandPath(cmd), map[string]any{
		"roster_ref":        report.RosterRef,
		"checked_count":     report.CheckedCount,
		"out":               reportPath,
		"feedback_entry_id": entry.ID,
		"feedback_register": feedbackPath,
	}, []clikit.Diagnostic{diag}, nil)
	if buildErr != nil {
		return mustInternal(cmd, buildErr)
	}
	return result
}

// commandPath renders a command's full invocation as the token slice a clikit record requires.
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

// fail emits the record for an error this command could not complete through, reusing
// internal/cliout's generic (tool-agnostic) classification.
func fail(cmd *cobra.Command, subsystem string, err error) error {
	result, buildErr := cliout.Failure(commandPath(cmd), subsystem, err)
	if buildErr != nil {
		return buildErr
	}
	return finish(cmd, result)
}

// mustFail is fail's non-error-returning form, for a helper (staleResult) that must produce a
// *clikit.Result rather than propagate a cobra error.
func mustFail(cmd *cobra.Command, subsystem string, err error) *clikit.Result {
	result, buildErr := cliout.Failure(commandPath(cmd), subsystem, err)
	if buildErr != nil {
		return mustInternal(cmd, buildErr)
	}
	return result
}

// usage emits the record for an invocation this command rejects outright.
func usage(cmd *cobra.Command, subsystem, message string) error {
	diag, err := clikit.NewError(
		"usage."+subsystem+".invalid_invocation",
		cliout.OneLine(message),
		clikit.Manual("run `"+Tool+" --help` for valid flags and usage"),
		nil,
	)
	if err != nil {
		return err
	}
	result, err := clikit.NewUsage(commandPath(cmd), nil, []clikit.Diagnostic{diag}, nil)
	if err != nil {
		return err
	}
	return finish(cmd, result)
}

// preconditionUnmet emits the record for a roster ref this check could not resolve -- the state
// the whole comparison requires (a readable pinned roster) is not in place, so nothing else was
// attempted.
func preconditionUnmet(cmd *cobra.Command, subsystem string, err error) error {
	diag, buildErr := clikit.NewError(
		"precondition_unmet."+subsystem+".unresolvable_roster_ref",
		cliout.OneLine(err.Error()),
		clikit.Manual("confirm --roster-ref names a tag or commit that exists in --roster-repo and carries "+RosterPathInRepo),
		nil,
	)
	if buildErr != nil {
		return buildErr
	}
	result, buildErr := clikit.NewPreconditionUnmet(commandPath(cmd), nil, []clikit.Diagnostic{diag}, nil)
	if buildErr != nil {
		return buildErr
	}
	return finish(cmd, result)
}

// mustInternal builds a class-90 result for a clikit construction failure -- building the record
// itself is the only thing that can go wrong here, and that is always this tool's own defect.
func mustInternal(cmd *cobra.Command, err error) *clikit.Result {
	diag, buildErr := clikit.NewError("internal.roster_currency.record_build_failed", cliout.OneLine(err.Error()), clikit.Manual("file an issue with the record above"), nil)
	if buildErr != nil {
		panic(buildErr)
	}
	result, buildErr := clikit.NewInternal(commandPath(cmd), nil, []clikit.Diagnostic{diag}, nil)
	if buildErr != nil {
		panic(buildErr)
	}
	return result
}

// emitUsageError handles an error cobra raised before any subcommand ran -- no record has been
// emitted yet, so this is the one place that builds one for that case.
func emitUsageError(cmd *cobra.Command, err error) int {
	diag, buildErr := clikit.NewError(
		"usage.cli.invalid_invocation",
		cliout.OneLine(err.Error()),
		clikit.Manual("run `"+Tool+" --help` for valid flags and usage"),
		nil,
	)
	if buildErr != nil {
		fmt.Fprintln(os.Stderr, err)
		return clikit.StatusInternal.ExitCode()
	}
	cmdPath := []string{Tool}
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
