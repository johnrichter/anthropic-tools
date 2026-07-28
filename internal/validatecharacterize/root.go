// This file wires validate-characterize's own command tree onto ai-shared-lib's characterize
// package, the same way internal/rostercurrency wires roster-currency onto its own check logic:
// a second, thin cobra layer over one library's functions rather than a separate internal/cli-
// shaped package, since this binary's whole surface is one verb.
//
// It emits exactly one clikit record to stdout and exits with that record's code, exactly as the
// anthropic and roster-currency surfaces do; cobra's own usage/error printing is silenced so it
// never competes with that one record. Generic failure classification is shared with those
// surfaces via internal/cliout.Failure -- it names no tool, so reusing it here attaches no
// "anthropic"-shaped message to a validate-characterize record.
package validatecharacterize

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/characterize"
	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	"github.com/johnrichter/claude-shared-tooling/go/fsx"
	"github.com/johnrichter/claude-shared-tooling/go/sysops"
	"github.com/johnrichter/claude-shared-tooling/go/transcript"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
)

// Tool is this binary's own name: command[0] of every record it emits.
const Tool = "validate-characterize"

// generatorTool is the value this run stamps onto the manifest's generator.tool field --
// schemas/plugin-validation's own documented example for an agent-generated (as opposed to
// hand-authored) manifest, naming the CLI surface that drove characterize.Run rather than the
// underlying library alone.
const generatorTool = "anthropic-tools/validate-characterize"

// defaultOut is the manifest path a run writes to when --out is left at its default.
const defaultOut = "characterize-manifest.json"

// defaultTimeout bounds the characterizing probe's own wall-clock duration.
const defaultTimeout = 5 * time.Minute

// manifestFilePerm is the permission a written manifest carries, matching this repo's other
// generated-report files.
const manifestFilePerm = 0o644

// exitError carries a clikit-derived exit code up through cobra's error return path without
// cobra printing anything itself -- the command that raised it has already emitted its record.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit code %d", e.code) }

// newRootCmd builds validate-characterize's one-verb command tree.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   Tool,
		Short: "Characterize a Claude Code plugin and validate the resulting manifest",
		Long: strings.TrimLeft(`
validate-characterize runs an agent-driven, metered read of one plugin's own
files (ai-shared-lib's characterize package) and writes the resulting
capability manifest to --out, having already checked it against the same
schema (schemas/plugin-validation) a downstream consumer validates against.

Every surface in the manifest is cited to a real file under --plugin-dir; a
candidate the engine could not verify against a real file is never written as
a surface -- it is folded into the manifest's could_not_determine gaps
instead. A manifest that still fails its own schema is this run's own defect,
reported as internal rather than written to --out.
`, "\n"),
		Example: strings.TrimLeft(`
  validate-characterize --plugin-dir marketplace/plugins/example-plugin \
    --plugin-path marketplace/plugins/example-plugin \
    --plugin-name example-plugin --model claude-sonnet-5 --max-budget-usd 1.00
`, "\n"),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE:          runValidateCharacterize,
	}
	flags := root.Flags()
	flags.String("plugin-dir", "", "filesystem directory of the plugin's own checkout, read as the probe's own working directory -- required")
	flags.String("plugin-path", "", "repo-qualified path every citation in the resulting manifest is checked against -- required")
	flags.String("plugin-name", "", "the plugin's own declared name (its plugin.json name field) -- required")
	flags.String("marketplace", "", "the marketplace catalog this plugin is registered in, if any")
	flags.String("commit", "", "the plugin repo commit this manifest is read against, if known")
	flags.String("declared-version", "", "the plugin's own plugin.json version at the cited commit, if known")
	flags.String("model", "", "the model tier this run requests -- required; an ambient "+characterize.ModelPinEnv+" still overrides it")
	flags.Float64("max-budget-usd", 0, "this run's per-run cost ceiling in USD -- required, must be > 0")
	flags.String("out", defaultOut, "path the resulting capability manifest is written to")
	flags.Duration("timeout", defaultTimeout, "bound on the characterizing probe's own wall-clock duration")
	flags.String("transcripts-root", "", "session-transcript storage root, for best-effort corroboration that the probe honored its resolved model; omit to skip corroboration")
	flags.String("transcripts-scope", "", "the transcript source's scope key (e.g. a workspace/cwd slug) paired with --transcripts-root")
	return root
}

// Execute runs validate-characterize's command tree and returns the process exit code.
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

func runValidateCharacterize(cmd *cobra.Command, _ []string) error {
	const subsystem = "validate_characterize"
	flags := cmd.Flags()

	pluginDir, _ := flags.GetString("plugin-dir")
	pluginPath, _ := flags.GetString("plugin-path")
	pluginName, _ := flags.GetString("plugin-name")
	marketplace, _ := flags.GetString("marketplace")
	commit, _ := flags.GetString("commit")
	declaredVersion, _ := flags.GetString("declared-version")
	model, _ := flags.GetString("model")
	maxBudgetUSD, _ := flags.GetFloat64("max-budget-usd")
	out, _ := flags.GetString("out")
	timeout, _ := flags.GetDuration("timeout")
	transcriptsRoot, _ := flags.GetString("transcripts-root")
	transcriptsScope, _ := flags.GetString("transcripts-scope")

	switch {
	case strings.TrimSpace(pluginDir) == "":
		return usage(cmd, subsystem, "--plugin-dir is required: the filesystem directory of the plugin's own checkout")
	case strings.TrimSpace(pluginPath) == "":
		return usage(cmd, subsystem, "--plugin-path is required: the repo-qualified path every citation is checked against")
	case strings.TrimSpace(pluginName) == "":
		return usage(cmd, subsystem, "--plugin-name is required: the plugin's own declared name")
	case strings.TrimSpace(model) == "":
		return usage(cmd, subsystem, "--model is required: the tier this run requests")
	case maxBudgetUSD <= 0:
		return usage(cmd, subsystem, "--max-budget-usd must be > 0: a metered run declaring no ceiling is refused before any probe runs")
	}

	if info, err := os.Stat(pluginDir); err != nil || !info.IsDir() {
		return preconditionUnmet(cmd, subsystem, fmt.Errorf("--plugin-dir %q does not resolve to a real directory", pluginDir))
	}

	opts := characterize.Options{
		Plugin: characterize.PluginIdentity{
			Name:            pluginName,
			Path:            pluginPath,
			Marketplace:     marketplace,
			Commit:          commit,
			DeclaredVersion: declaredVersion,
		},
		PluginDir:       pluginDir,
		Model:           model,
		MaxBudgetUSD:    maxBudgetUSD,
		ProbeOptions:    sysops.Options{Timeout: timeout},
		Transcripts:     transcript.ClaudeCodeJSONL{},
		TranscriptsRoot: transcriptsRoot,
		TranscriptScope: transcriptsScope,
		Tool:            generatorTool,
	}

	manifest, runErr := characterize.Run(cmd.Context(), opts)
	var budgetErr *characterize.BudgetCeilingExceededError
	overBudget := errors.As(runErr, &budgetErr)
	if runErr != nil && !overBudget {
		return fail(cmd, subsystem, runErr)
	}

	diags, err := manifest.Validate()
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	if len(diags) > 0 {
		return finish(cmd, schemaInvalidResult(cmd, pluginName, diags))
	}

	if err := saveManifest(out, manifest); err != nil {
		return fail(cmd, subsystem, err)
	}

	if overBudget {
		result, buildErr := budgetResult(cmd, manifest, out, budgetErr)
		if buildErr != nil {
			return finish(cmd, mustInternal(cmd, buildErr))
		}
		return finish(cmd, result)
	}

	result, buildErr := clikit.NewSuccess(commandPath(cmd), map[string]any{
		"plugin":        pluginName,
		"out":           out,
		"model":         manifest.Generator.Model,
		"surface_count": len(manifest.Surfaces),
		"gap_count":     len(manifest.CouldNotDetermine),
		"generated_at":  manifest.GeneratedAt,
	})
	if buildErr != nil {
		return finish(cmd, mustInternal(cmd, buildErr))
	}
	return finish(cmd, result)
}

// saveManifest writes manifest to path as pretty-printed, newline-terminated JSON, atomically --
// a reader of path never observes a partial manifest.
func saveManifest(path string, manifest *characterize.Manifest) error {
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("validate-characterize: marshal manifest: %w", err)
	}
	raw = append(raw, '\n')
	return fsx.WriteAtomic(path, raw, manifestFilePerm)
}

// schemaInvalidResult builds the class-90 record for a manifest that still fails the very schema
// characterize.Manifest.Validate checks it against -- a defect in the characterization engine or
// this CLI's own wiring, never the characterized plugin's, and never written to --out.
func schemaInvalidResult(cmd *cobra.Command, pluginName string, diags []clikit.Diagnostic) *clikit.Result {
	messages := make([]string, len(diags))
	for i, d := range diags {
		messages[i] = d.Message
	}
	diag, err := clikit.NewError(
		"internal.validate_characterize.manifest_schema_invalid",
		cliout.OneLine(fmt.Sprintf("characterize produced a manifest that fails its own schema (%d violation(s)): %s", len(diags), strings.Join(messages, "; "))),
		clikit.Manual("file an issue against ai-shared-lib/go/characterize with the plugin and violation(s) above -- this is the characterization engine's own defect, not the plugin's"),
		map[string]any{"violation_count": len(diags)},
	)
	if err != nil {
		return mustInternal(cmd, err)
	}
	result, err := clikit.NewInternal(commandPath(cmd), map[string]any{"plugin": pluginName}, []clikit.Diagnostic{diag}, nil)
	if err != nil {
		return mustInternal(cmd, err)
	}
	return result
}

// budgetResult builds the class-10 (caveats) record for a run whose real spend exceeded its
// declared ceiling: the manifest that spend bought is already written to out by the time this is
// called, so the outcome is qualified success, never a bare failure.
func budgetResult(cmd *cobra.Command, manifest *characterize.Manifest, out string, budgetErr *characterize.BudgetCeilingExceededError) (*clikit.Result, error) {
	caveat, err := clikit.NewCaveat(
		"caveats.validate_characterize.budget_ceiling_exceeded",
		cliout.OneLine(budgetErr.Error()),
		clikit.Manual("review the manifest already written to "+out+"; the spend already happened regardless of the outcome reported here"),
		map[string]any{"ceiling_usd": budgetErr.CeilingUSD, "spent_usd": budgetErr.SpentUSD},
	)
	if err != nil {
		return nil, err
	}
	return clikit.NewCaveats(commandPath(cmd), map[string]any{
		"plugin":        manifest.Plugin.Name,
		"out":           out,
		"surface_count": len(manifest.Surfaces),
		"gap_count":     len(manifest.CouldNotDetermine),
	}, []clikit.Diagnostic{caveat})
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

// preconditionUnmet emits the record for a plugin directory this run could not resolve -- the
// state characterization requires (a readable plugin checkout) is not in place, so no probe ran.
func preconditionUnmet(cmd *cobra.Command, subsystem string, err error) error {
	diag, buildErr := clikit.NewError(
		"precondition_unmet."+subsystem+".plugin_dir_unresolvable",
		cliout.OneLine(err.Error()),
		clikit.Manual("confirm --plugin-dir names a real, readable directory"),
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
	diag, buildErr := clikit.NewError("internal.validate_characterize.record_build_failed", cliout.OneLine(err.Error()), clikit.Manual("file an issue with the record above"), nil)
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
