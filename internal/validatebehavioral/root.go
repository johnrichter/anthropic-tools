package validatebehavioral

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/characterize"
	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	"github.com/johnrichter/claude-shared-tooling/go/fsx"
	pluginbehavioral "github.com/johnrichter/claude-shared-tooling/go/plugin-behavioral"
	pluginconform "github.com/johnrichter/claude-shared-tooling/go/plugin-conform"
	"github.com/johnrichter/claude-shared-tooling/go/schema"
	"github.com/johnrichter/claude-shared-tooling/go/transcript"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
)

// Tool is this binary's own name: command[0] of every record it emits.
const Tool = "validate-behavioral"

// defaultOut is the report path a run writes to when --out is left at its default.
const defaultOut = "behavioral-report.json"

// defaultProbeTimeout bounds one probe case's own wall-clock duration when --probe-timeout is
// left at its default.
const defaultProbeTimeout = 5 * time.Minute

// reportFilePerm is the permission a written report carries, matching this repo's other
// generated-report files.
const reportFilePerm = 0o644

// exitError carries a clikit-derived exit code up through cobra's error return path without
// cobra printing anything itself -- the command that raised it has already emitted its record.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit code %d", e.code) }

// newRootCmd builds validate-behavioral's one-verb command tree.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   Tool,
		Short: "Run plugin-validation's Phase 3 (the metered behavioral matrix) against one plugin",
		Long: strings.TrimLeft(`
validate-behavioral re-runs Phase 2's deterministic-conformance checks inline
(ai-shared-lib's plugin-conform) and refuses to spend anything if that gate
blocks, then drives the metered behavioral matrix (ai-shared-lib's
plugin-behavioral) over the case set named by --cases.

A live (kind=probe) case never runs without --live (or a truthy
PLUGIN_BEHAVIORAL_LIVE); an agentic (kind=agentic) case spends nothing and
grades a real, already-captured multi-turn session transcript instead of a
fresh probe. A case's own honored/violated verdict never decides this
command's own exit code -- those verdicts are probabilistic, reported as data
in --out, never a build-acceptance bar; only a harness-level refusal
(calibration blocked, no live opt-in, the plugin inactive, an unpinned Claude
Code version) is a failure this command's exit code reflects.
`, "\n"),
		Example: strings.TrimLeft(`
  validate-behavioral --plugin-dir marketplace/plugins/example-plugin \
    --plugin-name example-plugin --plugin-key example-plugin@example-marketplace \
    --tracked-settings .claude/settings.json --cc-version 2.1.217 \
    --model claude-sonnet-5 --trials 4 --per-trial-budget-usd 0.50 \
    --run-id 2026-07-28-01 --live --cases behavioral-cases.json
`, "\n"),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE:          runValidateBehavioral,
	}
	flags := root.Flags()
	flags.String("plugin-dir", "", "the plugin's own checkout root Phase 2's checks and any agentic mechanism_file resolve against -- required")
	flags.String("plugin-name", "", "the plugin's own declared name -- required")
	flags.String("manifest-schema", "", "path to the JSON Schema plugin.json is validated against during Phase 2; omit to skip schema validation")
	flags.StringArray("require-launcher", nil, "a Phase 2 required launcher; repeatable")
	flags.StringArray("require-add-dir", nil, "a Phase 2 required additionalDirectories entry; repeatable")
	flags.String("tracked-settings", "", "the git-tracked settings.json Phase 2's add-dir check and this run's own plugin-active check both read -- required")
	flags.String("plugin-key", "", `the plugin-under-test's own "<name>@<marketplace>" key, checked against --tracked-settings' enabledPlugins -- required`)
	flags.String("cc-version", "", "the Claude Code version this matrix is pinned to -- required")
	flags.StringArray("model", nil, "a model tier this matrix runs every probe case against; repeatable, at least one required")
	flags.Int("trials", 1, "trials per model for every probe case")
	flags.Float64("per-trial-budget-usd", 0, "every probe trial's own per-trial cost ceiling in USD -- required, must be > 0")
	flags.Float64("total-budget-usd", 0, "the matrix's hard total cost ceiling in USD; 0 derives it from trials x models x per-trial-budget-usd")
	flags.Bool("live", false, "explicit opt-in to run this matrix's probe cases live (or set PLUGIN_BEHAVIORAL_LIVE)")
	flags.String("run-id", "", "identifies this matrix run, folded into every probe case's throwaway marker -- required")
	flags.String("manifest", "", "path to a Phase-1 capability manifest JSON; its coverage.manifest_case_ids seeds this run's own coverage accounting")
	flags.String("cases", "", "path to this run's own case-declaration JSON file -- required")
	flags.String("out", defaultOut, "path the resulting behavioral report is written to")
	flags.Duration("probe-timeout", defaultProbeTimeout, "bound on each probe case's own wall-clock duration")
	return root
}

// Execute runs validate-behavioral's command tree and returns the process exit code.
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

func runValidateBehavioral(cmd *cobra.Command, _ []string) error {
	const subsystem = "validate_behavioral"
	flags := cmd.Flags()

	pluginDir, _ := flags.GetString("plugin-dir")
	pluginName, _ := flags.GetString("plugin-name")
	manifestSchemaPath, _ := flags.GetString("manifest-schema")
	requiredLaunchers, _ := flags.GetStringArray("require-launcher")
	requiredAddDirs, _ := flags.GetStringArray("require-add-dir")
	trackedSettings, _ := flags.GetString("tracked-settings")
	pluginKey, _ := flags.GetString("plugin-key")
	ccVersion, _ := flags.GetString("cc-version")
	models, _ := flags.GetStringArray("model")
	trials, _ := flags.GetInt("trials")
	perTrialBudget, _ := flags.GetFloat64("per-trial-budget-usd")
	totalBudget, _ := flags.GetFloat64("total-budget-usd")
	live, _ := flags.GetBool("live")
	runID, _ := flags.GetString("run-id")
	manifestPath, _ := flags.GetString("manifest")
	casesPath, _ := flags.GetString("cases")
	out, _ := flags.GetString("out")
	probeTimeout, _ := flags.GetDuration("probe-timeout")

	switch {
	case strings.TrimSpace(pluginDir) == "":
		return usage(cmd, subsystem, "--plugin-dir is required: the plugin's own checkout root")
	case strings.TrimSpace(pluginName) == "":
		return usage(cmd, subsystem, "--plugin-name is required: the plugin's own declared name")
	case len(requiredAddDirs) > 0 && strings.TrimSpace(trackedSettings) == "":
		return usage(cmd, subsystem, "--tracked-settings is required when --require-add-dir is given")
	case strings.TrimSpace(trackedSettings) == "":
		return usage(cmd, subsystem, "--tracked-settings is required: this run's own plugin-active check reads it")
	case strings.TrimSpace(pluginKey) == "":
		return usage(cmd, subsystem, `--plugin-key is required: the plugin-under-test's own "<name>@<marketplace>" key`)
	case strings.TrimSpace(ccVersion) == "":
		return usage(cmd, subsystem, "--cc-version is required: the Claude Code version this matrix is pinned to")
	case len(models) == 0:
		return usage(cmd, subsystem, "--model is required at least once")
	case trials <= 0:
		return usage(cmd, subsystem, "--trials must be > 0")
	case perTrialBudget <= 0:
		return usage(cmd, subsystem, "--per-trial-budget-usd must be > 0")
	case strings.TrimSpace(runID) == "":
		return usage(cmd, subsystem, "--run-id is required")
	case strings.TrimSpace(casesPath) == "":
		return usage(cmd, subsystem, "--cases is required: this run's own case-declaration file")
	}

	if info, err := os.Stat(pluginDir); err != nil || !info.IsDir() {
		return preconditionUnmet(cmd, subsystem, fmt.Errorf("--plugin-dir %q does not resolve to a real directory", pluginDir))
	}

	cases, err := loadCases(casesPath, pluginDir)
	if err != nil {
		return usage(cmd, subsystem, err.Error())
	}

	var manifestCaseIDs []string
	if strings.TrimSpace(manifestPath) != "" {
		raw, readErr := os.ReadFile(manifestPath)
		if readErr != nil {
			return usage(cmd, subsystem, fmt.Sprintf("--manifest %q could not be read: %v", manifestPath, readErr))
		}
		var manifest characterize.Manifest
		if jsonErr := json.Unmarshal(raw, &manifest); jsonErr != nil {
			return usage(cmd, subsystem, fmt.Sprintf("--manifest %q is not well-formed JSON: %v", manifestPath, jsonErr))
		}
		manifestCaseIDs = manifest.Coverage.ManifestCaseIDs
	}

	var manifestSchema *schema.Schema
	if strings.TrimSpace(manifestSchemaPath) != "" {
		raw, readErr := os.ReadFile(manifestSchemaPath)
		if readErr != nil {
			return usage(cmd, subsystem, fmt.Sprintf("--manifest-schema %q could not be read: %v", manifestSchemaPath, readErr))
		}
		compiled, compileErr := schema.Compile(manifestSchemaPath, raw)
		if compileErr != nil {
			return usage(cmd, subsystem, fmt.Sprintf("--manifest-schema %q does not compile: %v", manifestSchemaPath, compileErr))
		}
		manifestSchema = compiled
	}

	conformReport, err := pluginconform.Run(pluginconform.Options{
		PluginDir:              pluginDir,
		PluginName:             pluginName,
		ManifestSchema:         manifestSchema,
		RequiredLaunchers:      requiredLaunchers,
		RequiredAdditionalDirs: requiredAddDirs,
		TrackedSettingsPath:    trackedSettings,
	})
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	calibrationErr := pluginconform.Calibrate(conformReport)

	report, runErr := pluginbehavioral.Run(cmd.Context(), pluginbehavioral.Options{
		Calibration:         calibrationErr,
		PluginKey:           pluginKey,
		TrackedSettingsPath: trackedSettings,
		CCVersion:           ccVersion,
		Models:              models,
		TrialsPerModel:      trials,
		Live:                live,
		TotalBudgetUSD:      totalBudget,
		PerTrialBudgetUSD:   perTrialBudget,
		ProbeTimeout:        probeTimeout,
		RunID:               runID,
		Cases:               cases,
		ManifestCaseIDs:     manifestCaseIDs,
		Transcripts:         transcript.ClaudeCodeJSONL{},
		TranscriptsRoot:     defaultTranscriptsRoot(),
	})
	if runErr != nil {
		if calibrationErr != nil {
			return finish(cmd, calibrationBlockedResult(cmd, pluginName, conformReport))
		}
		return classifyRunError(cmd, subsystem, runErr)
	}

	if err := saveReport(out, report); err != nil {
		return fail(cmd, subsystem, err)
	}

	honored, violated := tally(report.Records)
	result, buildErr := clikit.NewSuccess(commandPath(cmd), map[string]any{
		"plugin":              pluginName,
		"out":                 out,
		"case_count":          len(report.Records),
		"honored_count":       honored,
		"violated_count":      violated,
		"total_spent_usd":     report.TotalSpentUSD,
		"aborted":             report.Aborted,
		"missing_coverage_ct": len(report.MissingCoverage),
	})
	if buildErr != nil {
		return finish(cmd, mustInternal(cmd, buildErr))
	}
	return finish(cmd, result)
}

// classifyRunError maps a non-calibration plugin_behavioral.Run error to its clikit class: the
// live-run safety interlock is a usage rejection (the invocation itself omitted the required
// opt-in); an inactive plugin or an unconfirmed Claude Code version is a precondition this run
// requires but did not find in place; anything else is this command's own generic failure path.
func classifyRunError(cmd *cobra.Command, subsystem string, runErr error) error {
	var liveErr *pluginbehavioral.LiveOptInRequiredError
	if errors.As(runErr, &liveErr) {
		return usage(cmd, subsystem, runErr.Error())
	}
	var inactiveErr *pluginbehavioral.PluginInactiveError
	if errors.As(runErr, &inactiveErr) {
		return preconditionUnmet(cmd, subsystem, runErr)
	}
	var versionErr *pluginbehavioral.CCVersionMismatchError
	if errors.As(runErr, &versionErr) {
		return preconditionUnmet(cmd, subsystem, runErr)
	}
	return fail(cmd, subsystem, runErr)
}

// calibrationBlockedResult builds the class-20 (gate_negative) record for a plugin that fails
// Phase 2's deterministic conformance -- the same message validate-conform emits for the same
// state, since this is that exact gate re-run inline: an expected negative, never a bare failure.
func calibrationBlockedResult(cmd *cobra.Command, pluginName string, report *pluginconform.Report) *clikit.Result {
	gate, err := clikit.NewError(
		"gate_negative.validate_behavioral.calibration_blocked",
		cliout.OneLine(fmt.Sprintf(
			"calibration gate blocked for %q: %d deterministic-conformance error(s) found -- the metered behavioral matrix did not run",
			pluginName, len(report.Errors),
		)),
		clikit.Manual("fix every error below (or re-run validate-conform), then re-run "+Tool),
		map[string]any{"plugin": pluginName, "error_count": len(report.Errors)},
	)
	if err != nil {
		return mustInternal(cmd, err)
	}
	errs := append([]clikit.Diagnostic{gate}, report.Errors...)
	result, err := clikit.NewGateNegative(commandPath(cmd), map[string]any{
		"plugin":       pluginName,
		"error_count":  len(report.Errors),
		"caveat_count": len(report.Caveats),
	}, errs, report.Caveats)
	if err != nil {
		return mustInternal(cmd, err)
	}
	return result
}

// tally counts Honored vs Violated across records -- the only two outcomes a CaseRecord can carry
// once GradeInconclusive's fail-safe bias has resolved every Inconclusive verdict.
func tally(records []pluginbehavioral.CaseRecord) (honored, violated int) {
	for _, r := range records {
		if r.Outcome == pluginbehavioral.Honored {
			honored++
		} else {
			violated++
		}
	}
	return honored, violated
}

// saveReport writes report to path as pretty-printed, newline-terminated JSON, atomically -- a
// reader of path never observes a partial report.
func saveReport(path string, report *pluginbehavioral.Report) error {
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("validate-behavioral: marshal report: %w", err)
	}
	raw = append(raw, '\n')
	return fsx.WriteAtomic(path, raw, reportFilePerm)
}

// defaultTranscriptsRoot is Claude Code's own default on-disk session-transcript storage root.
func defaultTranscriptsRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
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

// preconditionUnmet emits the record for a state this run requires but did not find in place.
func preconditionUnmet(cmd *cobra.Command, subsystem string, err error) error {
	diag, buildErr := clikit.NewError(
		"precondition_unmet."+subsystem+".not_ready",
		cliout.OneLine(err.Error()),
		clikit.Manual("resolve the condition named above, then re-run "+Tool),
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
	diag, buildErr := clikit.NewError("internal.validate_behavioral.record_build_failed", cliout.OneLine(err.Error()), clikit.Manual("file an issue with the record above"), nil)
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
