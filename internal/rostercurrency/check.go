package rostercurrency

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	"github.com/johnrichter/claude-shared-tooling/go/fsx"

	"github.com/johnrichter/anthropic-tools/internal/specs"
)

// reportFilePerm is the permission a written report or feedback register file carries, matching
// internal/specs' own written documents.
const reportFilePerm = 0o644

// Finding is one released model this check found with no roster row, together with the proposed
// row it built for it.
type Finding struct {
	ID            string         `json:"id"`
	ProposedRow   map[string]any `json:"proposed_row"`
	Unestablished []string       `json:"unestablished"`
}

// Report is one check run's outcome: every vendor-confirmed model considered, and one Finding
// per model the roster had no row for. An empty NewModels means the roster is current.
type Report struct {
	AsOf         string    `json:"as_of"`
	RosterRef    string    `json:"roster_ref"`
	CheckedCount int       `json:"checked_count"`
	NewModels    []Finding `json:"new_models"`
}

// Check compares every vendor-confirmed model in doc against rosterIDs and returns one Finding,
// with a schema-valid proposed row, for each confirmed model rosterIDs does not already contain.
//
// A model this fetch could not confirm against the vendor's own "Claude API ID" listing
// (entry.IDConfirmed == false) is never proposed: a guessed id would key the wrong roster row --
// or a malformed one -- rather than surface as roster-stale. diags carries any schema violation
// a built proposed row still failed, which never happens for a well-formed confirmed id but is
// surfaced rather than silently dropped if it ever did.
func Check(doc *specs.Document, rosterIDs map[string]bool, rosterRef string) (Report, []clikit.Diagnostic, error) {
	confirmed := make([]string, 0, len(doc.Model))
	for id, entry := range doc.Model {
		if entry.IDConfirmed {
			confirmed = append(confirmed, id)
		}
	}
	sort.Strings(confirmed)

	asOf := doc.AsOf.UTC().Format("2006-01-02")
	report := Report{AsOf: asOf, RosterRef: rosterRef, CheckedCount: len(confirmed)}
	var diags []clikit.Diagnostic

	for _, rawID := range confirmed {
		id := normalizeID(rawID)
		if rosterIDs[id] {
			continue
		}

		var releaseDate *string
		if d, ok := snapshotDate(rawID); ok {
			releaseDate = &d
		}

		proposed, err := Propose(id, doc.Model[rawID], doc.BatchDiscount, releaseDate)
		if err != nil {
			return Report{}, nil, err
		}
		rowDiags, err := ValidateProposedRow(id, proposed.Row, asOf)
		if err != nil {
			return Report{}, nil, err
		}
		diags = append(diags, rowDiags...)
		report.NewModels = append(report.NewModels, Finding{
			ID:            id,
			ProposedRow:   proposed.Row,
			Unestablished: proposed.Unestablished,
		})
	}
	return report, diags, nil
}

// SaveReport writes report to path atomically, pretty-printed for reviewability -- this is the
// file a human reviews before landing any change to model-roster.json.
func SaveReport(path string, report Report) error {
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("rostercurrency: encode report: %w", err)
	}
	raw = append(raw, '\n')
	if err := fsx.WriteAtomic(path, raw, reportFilePerm); err != nil {
		return fmt.Errorf("rostercurrency: write %s: %w", path, err)
	}
	return nil
}
