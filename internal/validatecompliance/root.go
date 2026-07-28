package validatecompliance

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	"github.com/johnrichter/claude-shared-tooling/go/compliance"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
)

// Tool is this binary's own name: command[0] of every record it emits.
const Tool = "validate-compliance"

// defaultPauseRegister and defaultFeedbackRegister are the release-pause and feedback registers
// every subcommand reads and writes back to when left at their defaults.
const (
	defaultPauseRegister    = "release-pause-register.json"
	defaultFeedbackRegister = "feedback.json"
)

// exitError carries a clikit-derived exit code up through cobra's error return path without
// cobra printing anything itself -- the command that raised it has already emitted its record.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit code %d", e.code) }

// newRootCmd builds validate-compliance's command tree: measure and check-unmeasured.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   Tool,
		Short: "Wire the invariant registry's rung-4 advisories into measured, enforceable state",
		Long: strings.TrimLeft(`
validate-compliance is the measurement half of the invariant registry's rung
4: an advisory with a declared, per-model compliance floor. It never runs a
probe itself -- it wires a behavioral tier's already-run mechanism-check
results into the registry, the release-pause register, and the feedback
register.
`, "\n"),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newMeasureCmd(), newCheckUnmeasuredCmd())
	return root
}

// Execute runs validate-compliance's command tree and returns the process exit code.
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

// ownerKindOverrides parses repeated "name=plugin" / "name=cli" flag values into a lookup map,
// rejecting anything outside the release-pause register's two-value owner_kind enum.
func ownerKindOverrides(raw []string) (map[string]string, error) {
	out := make(map[string]string, len(raw))
	for _, kv := range raw {
		name, kind, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("--owner-kind %q must be name=plugin or name=cli", kv)
		}
		if kind != "plugin" && kind != "cli" {
			return nil, fmt.Errorf("--owner-kind %q: kind must be %q or %q", kv, "plugin", "cli")
		}
		out[name] = kind
	}
	return out, nil
}

// ownerKindFn builds the (owner string) -> "plugin"|"cli" lookup MeasureRegistry's callers thread
// through: an explicit override wins, otherwise doc's own discovery-derived default applies.
func ownerKindFn(doc *compliance.Document, overrides map[string]string) func(string) string {
	return func(owner string) string {
		if kind, ok := overrides[owner]; ok {
			return kind
		}
		return doc.OwnerKind(owner)
	}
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

// preconditionUnmet emits the record for a state this run requires but did not find in place --
// notably an unreadable or malformed registry, which compliance.LoadDocument reports as a
// packaging defect rather than as "no rung-4 entries."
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
	diag, buildErr := clikit.NewError("internal.validate_compliance.record_build_failed", cliout.OneLine(err.Error()), clikit.Manual("file an issue with the record above"), nil)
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
