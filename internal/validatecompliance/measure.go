package validatecompliance

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	"github.com/johnrichter/claude-shared-tooling/go/compliance"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
)

// newMeasureCmd builds the `measure` subcommand: feed a mechanism check's results into the
// registry and the release-pause/feedback hand-off.
func newMeasureCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "measure",
		Short: "Feed a behavioral-tier measurement into the invariant registry and the release-pause hand-off",
		Long: strings.TrimLeft(`
measure loads a compliance-measurement-input document (--results) -- one
already-run mechanism check's declared-vs-actual trial outcomes per
invariant/model -- and applies it to every matching shipped rung-4 entry in
the invariant registry (--registry): the measured rate and "measured" status
are written back onto the entry, an unset floor is set from this run (never
declared ahead of it), and a rate below an already-calibrated floor opens a
release-pause-register entry plus a feedback-register defect naming the
invariant's owner.

A below-floor rate is this command's own successful output, not a failure:
the gate that actually refuses anything is release-transaction's, reading the
pause register this command writes, at the owner's NEXT release. Only a
harness-level problem -- an unreadable registry, or a results document that
names no mechanism or rests on fewer than the required trial count -- fails
this command's own exit code.
`, "\n"),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runMeasure,
	}
	flags := cmd.Flags()
	flags.String("registry", "", "path to invariant-registry.json -- required")
	flags.String("out-registry", "", "path the updated registry is written to (default: overwrite --registry)")
	flags.String("results", "", "path to this run's compliance-measurement-input document -- required")
	flags.String("pause-register", defaultPauseRegister, "release-pause register a below-floor finding is upserted into")
	flags.String("feedback-register", defaultFeedbackRegister, "feedback register a below-floor finding opens a defect in")
	flags.StringArray("owner-kind", nil, `override an owner's release-pause "owner_kind" ("name=plugin" or "name=cli"); repeatable`)
	flags.String("now", "", "RFC 3339 timestamp this run stamps every entry it measures with (default: the current time)")
	return cmd
}

func runMeasure(cmd *cobra.Command, _ []string) error {
	const subsystem = "validate_compliance_measure"
	flags := cmd.Flags()

	registryPath, _ := flags.GetString("registry")
	outRegistryPath, _ := flags.GetString("out-registry")
	resultsPath, _ := flags.GetString("results")
	pausePath, _ := flags.GetString("pause-register")
	feedbackPath, _ := flags.GetString("feedback-register")
	ownerKindRaw, _ := flags.GetStringArray("owner-kind")
	nowRaw, _ := flags.GetString("now")

	switch {
	case strings.TrimSpace(registryPath) == "":
		return usage(cmd, subsystem, "--registry is required: path to invariant-registry.json")
	case strings.TrimSpace(resultsPath) == "":
		return usage(cmd, subsystem, "--results is required: this run's compliance-measurement-input document")
	}
	if strings.TrimSpace(outRegistryPath) == "" {
		outRegistryPath = registryPath
	}

	overrides, err := ownerKindOverrides(ownerKindRaw)
	if err != nil {
		return usage(cmd, subsystem, err.Error())
	}

	now := time.Now()
	if strings.TrimSpace(nowRaw) != "" {
		parsed, parseErr := time.Parse(time.RFC3339, nowRaw)
		if parseErr != nil {
			return usage(cmd, subsystem, fmt.Sprintf("--now %q is not RFC 3339: %v", nowRaw, parseErr))
		}
		now = parsed
	}

	doc, err := compliance.LoadDocument(registryPath)
	if err != nil {
		return preconditionUnmet(cmd, subsystem, err)
	}
	results, err := compliance.LoadResults(resultsPath)
	if err != nil {
		return usage(cmd, subsystem, err.Error())
	}
	pause, err := compliance.LoadPauseRegister(pausePath)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	fb, err := compliance.LoadFeedbackRegister(feedbackPath)
	if err != nil {
		return fail(cmd, subsystem, err)
	}

	outcome := compliance.MeasureRegistry(doc, results, now)
	kindFn := ownerKindFn(doc, overrides)
	pause, fb = compliance.ApplyBelowFloor(pause, fb, outcome.BelowFloor, kindFn, now)

	if err := doc.Save(outRegistryPath); err != nil {
		return fail(cmd, subsystem, err)
	}
	if err := pause.Save(pausePath); err != nil {
		return fail(cmd, subsystem, err)
	}
	if err := fb.Save(feedbackPath); err != nil {
		return fail(cmd, subsystem, err)
	}

	data := map[string]any{
		"registry":          outRegistryPath,
		"measured_count":    len(results.Results) - len(outcome.Unmatched),
		"calibrated_count":  len(outcome.Calibrated),
		"below_floor_count": len(outcome.BelowFloor),
		"unmatched_count":   len(outcome.Unmatched),
	}

	if len(outcome.Unmatched) > 0 {
		caveat, buildErr := clikit.NewCaveat(
			"caveat."+subsystem+".unmatched_result",
			cliout.OneLine(fmt.Sprintf("%d result(s) named an invariant/model the registry declares no shipped rung-4 floor for: %s", len(outcome.Unmatched), strings.Join(outcome.Unmatched, ", "))),
			clikit.Manual("confirm the invariant id and model match a shipped rung-4 entry's declared compliance_floors, then re-run"),
			nil,
		)
		if buildErr != nil {
			return finish(cmd, mustInternal(cmd, buildErr))
		}
		result, buildErr := clikit.NewCaveats(commandPath(cmd), data, []clikit.Diagnostic{caveat})
		if buildErr != nil {
			return finish(cmd, mustInternal(cmd, buildErr))
		}
		return finish(cmd, result)
	}

	result, buildErr := clikit.NewSuccess(commandPath(cmd), data)
	if buildErr != nil {
		return finish(cmd, mustInternal(cmd, buildErr))
	}
	return finish(cmd, result)
}
