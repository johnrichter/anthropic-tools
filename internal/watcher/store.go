package watcher

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/johnrichter/claude-shared-tooling/go/cost"
	"github.com/johnrichter/claude-shared-tooling/go/transcript"
)

// Ledger is one open cost store: the cost package's own price/attribution
// ledger, plus this package's supplementary per-turn dimensions table in
// the same SQLite file. Watch only ever writes through it -- Rollup/Query
// are the cost package's read surface for a downstream consumer, never
// called from here.
type Ledger struct {
	cost *cost.Store
	dims *sql.DB
}

// OpenLedger opens (creating if absent) the cost store at path, creating its
// parent directory first -- a fresh store-path a caller has never pointed
// watch at before (the common case for a first `run --once`, or any
// store-path outside the default ~/.claude/cost tree the pid file happens to
// share) must open cleanly, not depend on some other file's directory
// having been created first.
func OpenLedger(path string) (*Ledger, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("watcher: create cost store directory: %w", err)
	}
	costStore, err := cost.Open(path)
	if err != nil {
		return nil, fmt.Errorf("watcher: open cost store: %w", err)
	}
	dims, err := openDimsDB(path)
	if err != nil {
		_ = costStore.Close()
		return nil, err
	}
	return &Ledger{cost: costStore, dims: dims}, nil
}

// Close releases both underlying database handles.
func (l *Ledger) Close() error {
	dimsErr := l.dims.Close()
	costErr := l.cost.Close()
	if costErr != nil {
		return costErr
	}
	return dimsErr
}

// TurnSummary reports what one IngestTranscript call did, combining the
// cost package's own ingest summary with this package's dimensions count.
type TurnSummary struct {
	cost.IngestSummary
	DimensionsRecorded int
}

// IngestTranscript prices and ledgers path's new turns via the cost store,
// then records their service tier/duration/skill dimensions. Both halves
// are independently resumable (each keeps its own watermark), so a partial
// failure in one never blocks the other from making progress on a later
// call against the same transcript.
func (l *Ledger) IngestTranscript(source transcript.TranscriptSource, path string, meta cost.TranscriptMeta) (TurnSummary, error) {
	costSummary, costErr := l.cost.Ingest(source, path, meta)
	dimsSummary, dimsErr := recordDimensions(l.dims, path)
	summary := TurnSummary{IngestSummary: costSummary, DimensionsRecorded: dimsSummary.linesRecorded}
	if costErr != nil {
		return summary, costErr
	}
	if dimsErr != nil {
		return summary, dimsErr
	}
	return summary, nil
}
