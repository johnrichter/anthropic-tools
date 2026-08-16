package watcher

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver -- pure Go, no cgo.
)

// dimsSchemaDDL creates the tables this file owns, additive to (never
// touching) the cost package's own cost_events/watermarks/rate_history
// tables in the same store file. It captures the dimensions the design
// calls out that cost's schema does not carry: service tier, duration, and
// approximate skill attribution.
//
//   - watcher_dim_events is one immutable row per (transcript_path, line_no)
//     -- the same key cost_events uses, so a consumer joins the two -- never
//     updated after insert.
//   - watcher_dim_watermarks tracks, per transcript, the last line already
//     recorded plus the most recent skill name/line seen, so a resumed run
//     carries forward which skill was active without re-scanning from the
//     start of the file.
const dimsSchemaDDL = `
CREATE TABLE IF NOT EXISTS watcher_dim_events (
	transcript_path TEXT NOT NULL,
	line_no         INTEGER NOT NULL,
	service_tier    TEXT NOT NULL DEFAULT '',
	duration_ms     INTEGER,
	skill           TEXT NOT NULL DEFAULT '',
	recorded_at     TEXT NOT NULL,
	PRIMARY KEY (transcript_path, line_no)
);

CREATE TABLE IF NOT EXISTS watcher_dim_watermarks (
	transcript_path TEXT PRIMARY KEY,
	last_line       INTEGER NOT NULL,
	active_skill    TEXT NOT NULL DEFAULT '',
	updated_at      TEXT NOT NULL
);
`

// openDimsDB opens (creating if absent) the same SQLite file the cost store
// uses and ensures this package's own tables exist. A separate *sql.DB to
// the same file is safe: both connections carry the same busy_timeout /
// immediate-transaction pragmas cost.Store.Open uses, so a writer here
// waits out a lock cost's own Ingest holds instead of failing outright.
func openDimsDB(path string) (*sql.DB, error) {
	dsn := path + "?_pragma=busy_timeout(5000)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("watcher: open dimensions store %s: %w", path, err)
	}
	if _, err := db.Exec(dimsSchemaDDL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("watcher: migrate dimensions store %s: %w", path, err)
	}
	return db, nil
}

// dimsWatermark is the resumable state readDimsWatermark loads and
// recordDimensions advances: the last line already recorded, plus the
// skill (if any) active as of that line, carried forward across runs.
type dimsWatermark struct {
	lastLine    int
	activeSkill string
}

func readDimsWatermark(db *sql.DB, path string) (dimsWatermark, error) {
	var w dimsWatermark
	err := db.QueryRow(
		`SELECT last_line, active_skill FROM watcher_dim_watermarks WHERE transcript_path = ?`, path,
	).Scan(&w.lastLine, &w.activeSkill)
	if errors.Is(err, sql.ErrNoRows) {
		return dimsWatermark{}, nil
	}
	if err != nil {
		return dimsWatermark{}, fmt.Errorf("watcher: read dimensions watermark for %s: %w", path, err)
	}
	return w, nil
}

// ccDimLine is the slice of a Claude Code transcript line neither
// transcript.Turn nor ai-shared-lib's cost package carries: service tier
// and duration can sit at the top level or nested under `message` (the same
// dual shape transcript.ClaudeCodeJSONL tolerates for model/usage); a
// skillUsage marker, when present, names the skill active from this line
// forward.
type ccDimLine struct {
	DurationMs *int64          `json:"durationMs"`
	Usage      *ccTierUsage    `json:"usage"`
	SkillUsage json.RawMessage `json:"skillUsage"`
	Message    *struct {
		DurationMs *int64       `json:"durationMs"`
		Usage      *ccTierUsage `json:"usage"`
	} `json:"message"`
}

type ccTierUsage struct {
	ServiceTier string `json:"service_tier"`
}

// fields resolves this line's service tier and duration, top-level taking
// precedence over the message-nested shape.
func (l ccDimLine) fields() (serviceTier string, durationMs *int64) {
	if l.Usage != nil && l.Usage.ServiceTier != "" {
		serviceTier = l.Usage.ServiceTier
	} else if l.Message != nil && l.Message.Usage != nil {
		serviceTier = l.Message.Usage.ServiceTier
	}
	durationMs = l.DurationMs
	if durationMs == nil && l.Message != nil {
		durationMs = l.Message.DurationMs
	}
	return serviceTier, durationMs
}

// skillName extracts a skill identifier from a skillUsage marker, tolerating
// either a single object ({"name": "..."}) or a list of them (the last
// entry naming one wins). An absent or unrecognized shape yields "" rather
// than a guessed name.
func skillName(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	type named struct {
		Name  string `json:"name"`
		Skill string `json:"skill"`
	}
	pick := func(n named) string {
		if n.Name != "" {
			return n.Name
		}
		return n.Skill
	}
	var obj named
	if err := json.Unmarshal(raw, &obj); err == nil {
		return pick(obj)
	}
	var list []named
	if err := json.Unmarshal(raw, &list); err == nil {
		for i := len(list) - 1; i >= 0; i-- {
			if s := pick(list[i]); s != "" {
				return s
			}
		}
	}
	return ""
}

// dimsResult reports what one recordDimensions call did, for Summary to
// aggregate.
type dimsResult struct {
	linesRecorded int
}

// recordDimensions scans path from watermark's last line forward and
// records every new line's service tier, duration and time-correlated
// skill into watcher_dim_events, then advances the watermark. Skill
// correlation is file-order, not clock-based: a session transcript's lines
// are already written in chronological order, so "most recent skillUsage
// marker at or before this line" is exactly what following file order
// gives, with no timestamp parsing required. It is resumable: a line at or
// below the stored watermark is never re-read.
func recordDimensions(db *sql.DB, path string) (dimsResult, error) {
	watermark, err := readDimsWatermark(db, path)
	if err != nil {
		return dimsResult{}, err
	}

	f, err := os.Open(path)
	if err != nil {
		return dimsResult{}, fmt.Errorf("watcher: open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	tx, err := db.Begin()
	if err != nil {
		return dimsResult{}, fmt.Errorf("watcher: begin dimensions transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit has succeeded

	activeSkill := watermark.activeSkill
	lastLine := watermark.lastLine
	recordedAt := time.Now().UTC().Format(time.RFC3339)
	var result dimsResult

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	lineNo := 0
	for sc.Scan() {
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue // a blank line is not a turn -- skip it without consuming a line number, so this counter stays aligned with cost_events' own (transcript.Turns numbers non-blank lines only).
		}
		lineNo++
		var l ccDimLine
		if err := json.Unmarshal(raw, &l); err != nil {
			continue // not this package's concern -- transcript.Turn already flags a malformed line.
		}
		if name := skillName(l.SkillUsage); name != "" {
			activeSkill = name
		}
		if lineNo <= watermark.lastLine {
			continue
		}
		serviceTier, durationMs := l.fields()
		if _, err := tx.Exec(
			`INSERT INTO watcher_dim_events (transcript_path, line_no, service_tier, duration_ms, skill, recorded_at)
			 VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT (transcript_path, line_no) DO NOTHING`,
			path, lineNo, serviceTier, durationMs, activeSkill, recordedAt,
		); err != nil {
			return dimsResult{}, fmt.Errorf("watcher: record dimensions %s:%d: %w", path, lineNo, err)
		}
		result.linesRecorded++
		lastLine = lineNo
	}
	if err := sc.Err(); err != nil {
		return dimsResult{}, fmt.Errorf("watcher: scan %s: %w", path, err)
	}

	if lastLine > watermark.lastLine || activeSkill != watermark.activeSkill {
		if _, err := tx.Exec(
			`INSERT INTO watcher_dim_watermarks (transcript_path, last_line, active_skill, updated_at) VALUES (?, ?, ?, ?)
			 ON CONFLICT (transcript_path) DO UPDATE SET last_line = excluded.last_line, active_skill = excluded.active_skill, updated_at = excluded.updated_at`,
			path, lastLine, activeSkill, recordedAt,
		); err != nil {
			return dimsResult{}, fmt.Errorf("watcher: advance dimensions watermark for %s: %w", path, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return dimsResult{}, fmt.Errorf("watcher: commit dimensions for %s: %w", path, err)
	}
	return result, nil
}
