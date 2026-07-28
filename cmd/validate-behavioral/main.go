// Command validate-behavioral runs plugin-validation's Phase 3 (the metered behavioral matrix)
// against one plugin: it re-runs Phase 2's calibration gate inline and refuses to spend anything
// if that gate blocks, then drives ai-shared-lib's plugin-behavioral matrix over a caller-authored
// case set.
package main

import (
	"os"

	"github.com/johnrichter/anthropic-tools/internal/validatebehavioral"
)

func main() {
	os.Exit(validatebehavioral.Execute())
}
