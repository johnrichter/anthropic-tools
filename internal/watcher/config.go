package watcher

import (
	"errors"
	"time"
)

// Config is one watch run's resolved settings -- a plain, koanf-agnostic
// struct so RunOnce/RunLoop stay testable without going through config
// loading, the same separation internal/specs keeps from internal/config.
type Config struct {
	// TranscriptsRoot is the canonical Claude Code session-log root:
	// <root>/<scope>/<sessionID>.jsonl per session, plus its subagents.
	TranscriptsRoot string
	// StorePath is the SQLite file this run opens (creating if absent) for
	// both the cost ledger and watch's own supplementary dimensions table.
	StorePath string
	// PIDFile tracks a running daemon's process id; start/stop/status all
	// read and write the same path.
	PIDFile string
	// PollInterval bounds how often RunLoop rescans TranscriptsRoot.
	PollInterval time.Duration
}

// Validate checks the fields RunOnce/RunLoop require to be non-empty.
// PollInterval is not checked here -- RunOnce ignores it entirely, and
// RunLoop's own caller (config.LoadWatch) already floors it to a default.
func (c Config) Validate() error {
	if c.TranscriptsRoot == "" {
		return errors.New("watcher: TranscriptsRoot is required")
	}
	if c.StorePath == "" {
		return errors.New("watcher: StorePath is required")
	}
	return nil
}
