package watcher

import (
	"errors"
	"fmt"

	"github.com/johnrichter/claude-shared-tooling/go/cost"
	"github.com/johnrichter/claude-shared-tooling/go/transcript"
)

// source is the one TranscriptSource this binary reads Claude Code's own
// format through. It carries no state, so a single value is reused across
// every transcript a run touches.
var source transcript.ClaudeCodeJSONL

// Summary aggregates one RunOnce pass across every transcript it touched --
// what a caller (the CLI's `run` command, or a test driving RunOnce
// directly) reports or asserts on.
type Summary struct {
	TranscriptsScanned int
	EventsIngested     int
	UnmappableEvents   int
	ErrorsFlagged      int
	DimensionsRecorded int
}

// RunOnce discovers every main transcript under cfg.TranscriptsRoot plus
// each one's subagent transcripts, ingests every new turn in each into the
// cost store at cfg.StorePath, and returns what it did. A transcript this
// pass cannot ingest (a malformed path, an unresolvable model rate) is
// recorded against that transcript and the scan continues with the rest --
// one bad session never stops the whole pass, and every such failure is
// still returned, joined, rather than silently swallowed.
func RunOnce(cfg Config) (Summary, error) {
	if err := cfg.Validate(); err != nil {
		return Summary{}, err
	}
	ledger, err := OpenLedger(cfg.StorePath)
	if err != nil {
		return Summary{}, err
	}
	defer func() { _ = ledger.Close() }()

	mains, err := discoverMainTranscripts(cfg.TranscriptsRoot)
	if err != nil {
		return Summary{}, err
	}

	var summary Summary
	var errs []error
	for _, mainPath := range mains {
		project, err := resolveProject(mainPath)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		summary.TranscriptsScanned++
		if err := ingestOne(ledger, mainPath, cost.TranscriptMeta{Project: project, IsMain: true}, &summary); err != nil {
			errs = append(errs, fmt.Errorf("watcher: ingest %s: %w", mainPath, err))
		}

		subagents, err := source.DiscoverSubagentTranscripts(mainPath)
		if err != nil {
			errs = append(errs, fmt.Errorf("watcher: discover subagents of %s: %w", mainPath, err))
			continue
		}
		for _, subPath := range subagents {
			summary.TranscriptsScanned++
			meta := cost.TranscriptMeta{Project: project, IsMain: false, Agent: agentName(subPath)}
			if err := ingestOne(ledger, subPath, meta, &summary); err != nil {
				errs = append(errs, fmt.Errorf("watcher: ingest %s: %w", subPath, err))
			}
		}
	}
	return summary, errors.Join(errs...)
}

// ingestOne runs one transcript through ledger and folds its TurnSummary
// into summary.
func ingestOne(ledger *Ledger, path string, meta cost.TranscriptMeta, summary *Summary) error {
	turns, err := ledger.IngestTranscript(source, path, meta)
	summary.EventsIngested += turns.EventsIngested
	summary.UnmappableEvents += turns.UnmappableEvents
	summary.ErrorsFlagged += turns.ErrorsFlagged
	summary.DimensionsRecorded += turns.DimensionsRecorded
	return err
}
