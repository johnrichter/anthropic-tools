package validateconform

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	pluginconform "github.com/johnrichter/claude-shared-tooling/go/plugin-conform"
	"github.com/johnrichter/claude-shared-tooling/go/schema"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
)

// Tool is this binary's own name: command[0] of every record it emits.
const Tool = "validate-conform"

// exitError carries a clikit-derived exit code up through cobra's error return path without
// cobra printing anything itself -- the command that raised it has already emitted its record.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit code %d", e.code) }

// newRootCmd builds validate-conform's one-verb command tree.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   Tool,
		Short: "Run plugin-validation's Phase 2 (deterministic conformance) and its calibration gate",
		Long: strings.TrimLeft(`
validate-conform runs the $0, no-model half of plugin-validation against one
plugin: frontmatter/manifest schema validity, hooks.json well-formedness,
every rules/*.md paths: glob resolving inside the plugin's own tree, and the
mechanism tier (matcher self-consistency, launchers on PATH, tracked
additionalDirectories).

The same run doubles as the mandatory calibration-first gate: any
deterministic-conformance error blocks Phase 3's metered behavioral matrix,
reported as a gate-negative record rather than a plain success, so a caller
can never mistake this run for a pass by ignoring its own exit code.
`, "\n"),
		Example: strings.TrimLeft(`
  validate-conform --plugin-dir marketplace/plugins/example-plugin \
    --plugin-name example-plugin \
    --manifest-schema schemas/plugin-manifest.schema.json \
    --require-launcher navigator --require-add-dir ~/kb \
    --tracked-settings .claude/settings.json
`, "\n"),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE:          runValidateConform,
	}
	flags := root.Flags()
	flags.String("plugin-dir", "", "the plugin's own checkout root every check reads from -- required")
	flags.String("plugin-name", "", "the plugin's own declared name -- required")
	flags.String("manifest-schema", "", "path to the JSON Schema plugin.json is validated against; omit to skip schema validation (well-formedness is still checked)")
	flags.StringArray("require-launcher", nil, "an external CLI base name this plugin depends on resolving on PATH; repeatable")
	flags.StringArray("require-add-dir", nil, "an additionalDirectories entry this plugin requires a consumer to have registered; repeatable")
	flags.String("tracked-settings", "", "the git-tracked settings.json --require-add-dir is checked against; required when --require-add-dir is given")
	return root
}

// Execute runs validate-conform's command tree and returns the process exit code.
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

func runValidateConform(cmd *cobra.Command, _ []string) error {
	const subsystem = "validate_conform"
	flags := cmd.Flags()

	pluginDir, _ := flags.GetString("plugin-dir")
	pluginName, _ := flags.GetString("plugin-name")
	manifestSchemaPath, _ := flags.GetString("manifest-schema")
	requiredLaunchers, _ := flags.GetStringArray("require-launcher")
	requiredAddDirs, _ := flags.GetStringArray("require-add-dir")
	trackedSettings, _ := flags.GetString("tracked-settings")

	switch {
	case strings.TrimSpace(pluginDir) == "":
		return usage(cmd, subsystem, "--plugin-dir is required: the plugin's own checkout root every check reads from")
	case strings.TrimSpace(pluginName) == "":
		return usage(cmd, subsystem, "--plugin-name is required: the plugin's own declared name")
	case len(requiredAddDirs) > 0 && strings.TrimSpace(trackedSettings) == "":
		return usage(cmd, subsystem, "--tracked-settings is required when --require-add-dir is given")
	}

	if info, err := os.Stat(pluginDir); err != nil || !info.IsDir() {
		return preconditionUnmet(cmd, subsystem, fmt.Errorf("--plugin-dir %q does not resolve to a real directory", pluginDir))
	}

	var manifestSchema *schema.Schema
	if strings.TrimSpace(manifestSchemaPath) != "" {
		raw, err := os.ReadFile(manifestSchemaPath)
		if err != nil {
			return usage(cmd, subsystem, fmt.Sprintf("--manifest-schema %q could not be read: %v", manifestSchemaPath, err))
		}
		compiled, err := schema.Compile(manifestSchemaPath, raw)
		if err != nil {
			return usage(cmd, subsystem, fmt.Sprintf("--manifest-schema %q does not compile: %v", manifestSchemaPath, err))
		}
		manifestSchema = compiled
	}

	opts := pluginconform.Options{
		PluginDir:              pluginDir,
		PluginName:             pluginName,
		ManifestSchema:         manifestSchema,
		RequiredLaunchers:      requiredLaunchers,
		RequiredAdditionalDirs: requiredAddDirs,
		TrackedSettingsPath:    trackedSettings,
	}

	report, err := pluginconform.Run(opts)
	if err != nil {
		return fail(cmd, subsystem, err)
	}

	if calErr := pluginconform.Calibrate(report); calErr != nil {
		result, buildErr := calibrationBlockedResult(cmd, pluginName, report)
		if buildErr != nil {
			return finish(cmd, mustInternal(cmd, buildErr))
		}
		return finish(cmd, result)
	}

	if len(report.Caveats) > 0 {
		result, buildErr := clikit.NewCaveats(commandPath(cmd), map[string]any{
			"plugin":       pluginName,
			"caveat_count": len(report.Caveats),
		}, report.Caveats)
		if buildErr != nil {
			return finish(cmd, mustInternal(cmd, buildErr))
		}
		return finish(cmd, result)
	}

	result, buildErr := clikit.NewSuccess(commandPath(cmd), map[string]any{
		"plugin":     pluginName,
		"calibrated": true,
	})
	if buildErr != nil {
		return finish(cmd, mustInternal(cmd, buildErr))
	}
	return finish(cmd, result)
}

// calibrationBlockedResult builds the class-20 (gate_negative) record for a plugin that fails
// deterministic conformance: an expected negative -- the question "is this plugin calibrated for
// the metered matrix" was asked, and the answer is no. Its governing diagnostic states the block
// explicitly, ahead of the underlying per-check findings, so a caller can never read this record
// as a pass by skimming past its own exit code.
func calibrationBlockedResult(cmd *cobra.Command, pluginName string, report *pluginconform.Report) (*clikit.Result, error) {
	gate, err := clikit.NewError(
		"gate_negative.validate_conform.calibration_blocked",
		cliout.OneLine(fmt.Sprintf(
			"calibration gate blocked for %q: %d deterministic-conformance error(s) found -- the metered behavioral matrix MUST NOT run until every one is fixed",
			pluginName, len(report.Errors),
		)),
		clikit.Manual("fix every error in this record's own errors list, then re-run "+Tool+"; only a calibrated (all-clear) plugin may enter the metered behavioral matrix"),
		map[string]any{"plugin": pluginName, "error_count": len(report.Errors)},
	)
	if err != nil {
		return nil, err
	}
	errs := append([]clikit.Diagnostic{gate}, report.Errors...)
	return clikit.NewGateNegative(commandPath(cmd), map[string]any{
		"plugin":       pluginName,
		"error_count":  len(report.Errors),
		"caveat_count": len(report.Caveats),
	}, errs, report.Caveats)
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
// state deterministic conformance requires (a readable plugin checkout) is not in place, so no
// check ran.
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
	diag, buildErr := clikit.NewError("internal.validate_conform.record_build_failed", cliout.OneLine(err.Error()), clikit.Manual("file an issue with the record above"), nil)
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
