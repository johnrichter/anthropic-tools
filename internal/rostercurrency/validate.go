package rostercurrency

import (
	_ "embed"
	"fmt"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	shschema "github.com/johnrichter/claude-shared-tooling/go/schema"

	"github.com/johnrichter/anthropic-tools/internal/config"
)

// schema/model-roster.schema.json is a mechanical, byte-identical copy of
// ai-shared-lib/schemas/model-roster/model-roster.schema.json (go:embed cannot reach outside
// this package's own directory) -- the real roster contract, not a reimplementation of it, so a
// proposed row this check emits is validated against the same rules a human reviewer's own
// `check-jsonschema` run applies before it lands.
//
//go:embed schema/model-roster.schema.json
var rosterSchemaJSON []byte

var rosterSchema *shschema.Schema

func init() {
	var err error
	rosterSchema, err = shschema.Compile("anthropic-tools/roster-currency/model-roster", rosterSchemaJSON)
	if err != nil {
		panic(fmt.Sprintf("rostercurrency: compile embedded model-roster schema: %v", err))
	}
}

// ValidateProposedRow checks row against the roster contract by wrapping it in the smallest
// document the schema accepts: id's single row, plus the document-level fields every roster
// document must carry. It asserts only that row itself is well-formed and complete -- never that
// it is globally consistent with every other row already in the roster, which is the human
// reviewer's job when merging it in.
func ValidateProposedRow(id string, row map[string]any, asOf string) ([]clikit.Diagnostic, error) {
	doc := map[string]any{
		"_schema_version": 1,
		"_as_of":          asOf,
		"_source":         "roster-currency: proposed row pending human review; not yet re-verified field by field against every vendor page.",
		"_unit":           "USD per 1,000,000 tokens",
		"_cross_family_order": map[string]any{
			"as_of":           asOf,
			"source":          config.DefaultOverviewURL,
			"note":            "Proposed row asserts no cross-family ordering: cross_family_rank is null pending a human-sourced citation.",
			"inherited_pairs": []any{},
		},
		"effort_exempt_sentinels": []any{"inherit"},
		"models": map[string]any{
			id: row,
		},
	}
	return shschema.Validate(rosterSchema, doc)
}
