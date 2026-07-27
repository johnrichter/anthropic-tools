// Command watch is anthropic-tools' auto-starting session cost-watcher: it
// discovers canonical local Claude Code session transcripts, prices and
// ledgers every new turn into the cost store, and records the per-turn
// dimensions that store does not carry itself alongside it. It only ever
// writes -- querying the store back out is a downstream consumer's job.
package main

import (
	"os"

	"github.com/johnrichter/anthropic-tools/internal/watcher"
)

func main() {
	os.Exit(watcher.Execute())
}
