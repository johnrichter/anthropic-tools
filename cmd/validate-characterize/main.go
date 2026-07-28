// Command validate-characterize characterizes a Claude Code plugin from its own
// files -- an agent-driven, metered read that produces a capability manifest -- then
// validates the result against schemas/plugin-validation before writing it out.
package main

import (
	"os"

	"github.com/johnrichter/anthropic-tools/internal/validatecharacterize"
)

func main() {
	os.Exit(validatecharacterize.Execute())
}
