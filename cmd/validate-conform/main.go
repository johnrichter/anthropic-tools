// Command validate-conform runs plugin-validation's Phase 2 (deterministic conformance) against
// one plugin -- frontmatter/schema validity, hooks.json well-formedness, rule-glob resolution,
// and the mechanism tier -- and doubles as the mandatory calibration-first gate: it refuses to
// certify a plugin ready for Phase 3's metered behavioral matrix on any finding.
package main

import (
	"os"

	"github.com/johnrichter/anthropic-tools/internal/validateconform"
)

func main() {
	os.Exit(validateconform.Execute())
}
