// Command anthropic fetches Anthropic model specs/pricing, maintains an
// append-only rate history, and discovers/extracts Anthropic news.
package main

import (
	"os"

	"github.com/johnrichter/anthropic-tools/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
