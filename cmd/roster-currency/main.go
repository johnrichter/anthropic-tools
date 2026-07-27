// Command roster-currency compares Anthropic's currently published model set
// against the model roster pinned at a git ref, and for any released model
// with no roster row, writes a PROPOSED row for human review. It never
// writes to the roster itself.
package main

import (
	"os"

	"github.com/johnrichter/anthropic-tools/internal/rostercurrency"
)

func main() {
	os.Exit(rostercurrency.Execute())
}
