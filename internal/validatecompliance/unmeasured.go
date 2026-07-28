package validatecompliance

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	"github.com/johnrichter/claude-shared-tooling/go/compliance"
)

// newCheckUnmeasuredCmd builds the `check-unmeasured` subcommand: the release-time question of
// whether an owner still carries a rung-4 entry nobody has measured.
func newCheckUnmeasuredCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check-unmeasured",
		Short: "Open a defect for any of an owner's shipped rung-4 entries still declared-unmeasured",
		Long: strings.TrimLeft(`
check-unmeasured asks, for one owner, whether every shipped rung-4 invariant
it owns has been measured at least once. An entry still declared-unmeasured
opens its own feedback-register defect naming the owner, and a matching
release-pause-register row -- but that row is always "declared-unmeasured",
never "open": an advisory nobody has measured yet is not counted as
enforcement, so it is surfaced without pausing anything.

This is always a successful run: finding an unmeasured entry and opening its
defect is the check's own complete, correct output, not a failure. Only a
harness-level problem (an unreadable registry) fails this command's own exit
code.
`, "\n"),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runCheckUnmeasured,
	}
	flags := cmd.Flags()
	flags.String("registry", "", "path to invariant-registry.json -- required")
	flags.String("owner", "", "the plugin or CLI whose shipped rung-4 entries are checked -- required")
	flags.String("pause-register", defaultPauseRegister, "release-pause register a still-unmeasured entry is upserted into")
	flags.String("feedback-register", defaultFeedbackRegister, "feedback register a still-unmeasured entry opens a defect in")
	flags.StringArray("owner-kind", nil, `override an owner's release-pause "owner_kind" ("name=plugin" or "name=cli"); repeatable`)
	flags.String("now", "", "RFC 3339 timestamp any newly opened defect is stamped with (default: the current time)")
	return cmd
}

func runCheckUnmeasured(cmd *cobra.Command, _ []string) error {
	const subsystem = "validate_compliance_check_unmeasured"
	flags := cmd.Flags()

	registryPath, _ := flags.GetString("registry")
	owner, _ := flags.GetString("owner")
	pausePath, _ := flags.GetString("pause-register")
	feedbackPath, _ := flags.GetString("feedback-register")
	ownerKindRaw, _ := flags.GetStringArray("owner-kind")
	nowRaw, _ := flags.GetString("now")

	switch {
	case strings.TrimSpace(registryPath) == "":
		return usage(cmd, subsystem, "--registry is required: path to invariant-registry.json")
	case strings.TrimSpace(owner) == "":
		return usage(cmd, subsystem, "--owner is required: the plugin or CLI whose next release this check runs for")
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
	pause, err := compliance.LoadPauseRegister(pausePath)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	fb, err := compliance.LoadFeedbackRegister(feedbackPath)
	if err != nil {
		return fail(cmd, subsystem, err)
	}

	pending := compliance.UnmeasuredAtRelease(doc, owner)
	pause, fb = compliance.ApplyUnmeasured(pause, fb, pending, ownerKindFn(doc, overrides), now)

	if err := pause.Save(pausePath); err != nil {
		return fail(cmd, subsystem, err)
	}
	if err := fb.Save(feedbackPath); err != nil {
		return fail(cmd, subsystem, err)
	}

	ids := make([]string, len(pending))
	for i, e := range pending {
		ids[i] = e.ID
	}

	result, buildErr := clikit.NewSuccess(commandPath(cmd), map[string]any{
		"owner":            owner,
		"unmeasured_count": len(pending),
		"unmeasured_ids":   ids,
	})
	if buildErr != nil {
		return finish(cmd, mustInternal(cmd, buildErr))
	}
	return finish(cmd, result)
}
