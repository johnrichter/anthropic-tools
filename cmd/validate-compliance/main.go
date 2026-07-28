// Command validate-compliance wires the invariant registry's rung-4 advisories into measured,
// enforceable state: `measure` feeds a behavioral-tier mechanism check's results into the
// registry and the release-pause/feedback hand-off, and `check-unmeasured` opens a defect for any
// of an owner's shipped rung-4 entries still declared-unmeasured at that owner's release.
package main

import (
	"os"

	"github.com/johnrichter/anthropic-tools/internal/validatecompliance"
)

func main() {
	os.Exit(validatecompliance.Execute())
}
