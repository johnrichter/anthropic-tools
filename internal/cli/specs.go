package cli

import (
	"fmt"
	"regexp"
	"time"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
	"github.com/johnrichter/anthropic-tools/internal/specs"
)

func newSpecsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "specs",
		Short: "Fetch Anthropic model specs/pricing, and maintain their rate history",
	}
	cmd.AddCommand(newSpecsFetchCmd(), newRateHistoryCmd())
	return cmd
}

func newSpecsFetchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "fetch",
		Short: "Fetch specs/pricing from Anthropic's docs and write the specs document",
		Long: `Reads the pricing, models-overview, prompt-caching and batch-processing pages,
resolves each model's canonical ID (confirmed against the overview page's own
"Claude API ID" row where listed, otherwise a slug derived from its display
name), and writes the result to --specs-out.

Any negotiated (price.contract) rate already on file at --specs-out is
carried forward unchanged -- this command has no source for a contract rate
and never fabricates or clobbers one. A field this fetch could not read is
left blank and its name recorded, which is reported as a caveat rather than
silent success.`,
		Example: `  anthropic specs fetch
  anthropic specs fetch --specs-out anthropic-specifications.json --timeout 45s`,
		Args: cobra.NoArgs,
		RunE: runSpecsFetch,
	}
}

func runSpecsFetch(cmd *cobra.Command, _ []string) error {
	const subsystem = "specs_fetch"
	cfg, err := loadConfig(cmd)
	if err != nil {
		return fail(cmd, subsystem, err)
	}

	fetcher := specs.NewFetcher(cfg.Timeout)
	fetched, err := fetcher.Fetch(cmd.Context(), specs.Options{
		PricingURL:  cfg.PricingURL,
		OverviewURL: cfg.OverviewURL,
		CachingURL:  cfg.CachingURL,
		BatchURL:    cfg.BatchURL,
	})
	if err != nil {
		return fail(cmd, subsystem, err)
	}

	prev, err := specs.LoadDocument(cfg.SpecsOut)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	merged := specs.Merge(prev, fetched)

	diags, err := specs.ValidateDocument(merged)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	if len(diags) > 0 {
		result, buildErr := clikit.NewUsage(commandPath(cmd), nil, diags, nil)
		if buildErr != nil {
			return buildErr
		}
		return finish(cmd, result)
	}

	if err := specs.SaveDocument(cfg.SpecsOut, merged); err != nil {
		return fail(cmd, subsystem, err)
	}

	return finish(cmd, specsFetchResult(commandPath(cmd), cfg.SpecsOut, merged))
}

// specsFetchResult reports success, or a caveat naming how many models have
// at least one unreadable field -- a fetch that silently wrote incomplete
// data would defeat "never fabricate".
func specsFetchResult(command []string, path string, doc *specs.Document) *clikit.Result {
	missingModels := 0
	for _, e := range doc.Model {
		if len(e.Missing) > 0 {
			missingModels++
		}
	}
	data := map[string]any{
		"path":        path,
		"as_of":       doc.AsOf.Format(time.RFC3339),
		"model_count": len(doc.Model),
	}
	if missingModels == 0 && len(doc.Missing) == 0 {
		result, err := clikit.NewSuccess(command, data)
		if err != nil {
			return mustInternal(command, err)
		}
		return result
	}
	data["missing_model_count"] = missingModels
	data["missing_document_fields"] = doc.Missing
	caveat, err := clikit.NewCaveat(
		"caveats.specs_fetch.incomplete_data",
		cliout.OneLine(fmt.Sprintf("%d of %d models have at least one unreadable field; see missing_model_count and each model's own missing list in %s", missingModels, len(doc.Model), path)),
		clikit.Manual("inspect the flagged fields in "+path+"; a vendor page structure change may need the parser updated"),
		nil,
	)
	if err != nil {
		return mustInternal(command, err)
	}
	result, err := clikit.NewCaveats(command, data, []clikit.Diagnostic{caveat})
	if err != nil {
		return mustInternal(command, err)
	}
	return result
}

// mustInternal builds a class-90 result for a clikit construction failure --
// building the record itself is the only thing that can go wrong here, and
// that is always this tool's own defect.
func mustInternal(command []string, err error) *clikit.Result {
	diag, buildErr := clikit.NewError("internal.cliout.record_build_failed", cliout.OneLine(err.Error()), clikit.Manual("file an issue with the record above"), nil)
	if buildErr != nil {
		panic(buildErr)
	}
	result, buildErr := clikit.NewInternal(command, nil, []clikit.Diagnostic{diag}, nil)
	if buildErr != nil {
		panic(buildErr)
	}
	return result
}

var dateOnly = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

func newRateHistoryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rate-history",
		Short: "Maintain the append-only list-price rate history",
	}
	cmd.AddCommand(newRateHistoryAppendCmd())
	return cmd
}

func newRateHistoryAppendCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "append",
		Short: "Append the current specs document's list prices to the rate history",
		Long: `Reads a specs document (--in, default --specs-out) and appends one dated
snapshot of every model's list price to --rate-history. The history is
append-only: an entry already on file for --as-of is never overwritten --
this refuses with a conflict instead.`,
		Example: `  anthropic specs fetch && anthropic specs rate-history append
  anthropic specs rate-history append --as-of 2026-07-27`,
		Args: cobra.NoArgs,
		RunE: runRateHistoryAppend,
	}
	cmd.Flags().String("in", "", "specs document to append from (default: --specs-out)")
	cmd.Flags().String("as-of", "", "date this snapshot is recorded under, YYYY-MM-DD (default: today, UTC)")
	return cmd
}

func runRateHistoryAppend(cmd *cobra.Command, _ []string) error {
	const subsystem = "rate_history_append"
	cfg, err := loadConfig(cmd)
	if err != nil {
		return fail(cmd, subsystem, err)
	}

	in, _ := cmd.Flags().GetString("in")
	if in == "" {
		in = cfg.SpecsOut
	}
	asOf, _ := cmd.Flags().GetString("as-of")
	if asOf == "" {
		asOf = time.Now().UTC().Format("2006-01-02")
	} else if !dateOnly.MatchString(asOf) {
		return usage(cmd, subsystem, "--as-of must be in YYYY-MM-DD form")
	}

	doc, err := specs.LoadDocument(in)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	if doc == nil {
		return fail(cmd, subsystem, cliout.NotFound(fmt.Errorf("no specs document at %s; run `%s specs fetch` first", in, cliout.Tool)))
	}

	history, err := specs.LoadRateHistory(cfg.RateHistory)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	if err := history.Append(asOf, doc); err != nil {
		return fail(cmd, subsystem, err)
	}

	diags, err := specs.ValidateRateHistory(history)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	if len(diags) > 0 {
		result, buildErr := clikit.NewUsage(commandPath(cmd), nil, diags, nil)
		if buildErr != nil {
			return buildErr
		}
		return finish(cmd, result)
	}

	if err := specs.SaveRateHistory(cfg.RateHistory, history); err != nil {
		return fail(cmd, subsystem, err)
	}

	result, err := clikit.NewSuccess(commandPath(cmd), map[string]any{
		"path":        cfg.RateHistory,
		"as_of":       asOf,
		"model_count": len(doc.Model),
		"entry_count": len(history.Entries),
	})
	if err != nil {
		return err
	}
	return finish(cmd, result)
}
