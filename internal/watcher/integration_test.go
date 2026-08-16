package watcher

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnrichter/claude-shared-tooling/go/cost"
	_ "modernc.org/sqlite"
)

// mainTranscriptLines is a fixture main-session transcript exercising every attribute/metric
// the watcher must self-collect: two models (one with a 5m cache-write split, one flat), a
// service_tier + duration + skillUsage marker (line 2, carried forward by file order onto line
// 3, which sets none of its own), a tool_use block (line 2), a malformed line (line 4, flags an
// error rather than aborting the scan), and a cwd for project resolution.
var mainTranscriptLines = []string{
	`{"type":"user","sessionId":"sess-t1","isSidechain":false,"cwd":"/proj/one","message":{"role":"user","content":"hi"}}`,
	`{"type":"assistant","sessionId":"sess-t1","isSidechain":false,"durationMs":1234,"skillUsage":{"name":"triage"},"message":{"role":"assistant","model":"claude-sonnet-5","usage":{"input_tokens":100,"cache_creation_input_tokens":40,"cache_read_input_tokens":20,"output_tokens":10,"service_tier":"standard","cache_creation":{"ephemeral_5m_input_tokens":40,"ephemeral_1h_input_tokens":0}},"content":[{"type":"tool_use","name":"Bash"}]}}`,
	`{"type":"assistant","sessionId":"sess-t1","isSidechain":false,"durationMs":500,"message":{"role":"assistant","model":"claude-opus-4-8","usage":{"input_tokens":50,"cache_creation_input_tokens":0,"cache_read_input_tokens":5,"output_tokens":8,"service_tier":"priority"}}}`,
	`not-json-at-all`,
	`{"type":"user","sessionId":"sess-t1","isSidechain":false,"cwd":"/proj/one","message":{"role":"user","content":"bye"}}`,
}

var subagentTranscriptLines = []string{
	`{"type":"assistant","sessionId":"sess-t1","isSidechain":true,"message":{"role":"assistant","model":"claude-sonnet-5","usage":{"input_tokens":8,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":2}}}`,
}

// writeFixtureTree lays out <root>/scope/main.jsonl plus its subagents/agent-foo.jsonl sibling,
// the exact two-level-plus-subagents layout discoverMainTranscripts/DiscoverSubagentTranscripts
// require, and returns the main transcript's path.
func writeFixtureTree(t *testing.T, root string) string {
	t.Helper()
	scopeDir := filepath.Join(root, "scope")
	if err := os.MkdirAll(filepath.Join(scopeDir, "subagents"), 0o755); err != nil {
		t.Fatalf("mkdir fixture tree: %v", err)
	}
	mainPath := filepath.Join(scopeDir, "main.jsonl")
	if err := os.WriteFile(mainPath, []byte(strings.Join(mainTranscriptLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write main fixture: %v", err)
	}
	subPath := filepath.Join(scopeDir, "subagents", "agent-foo.jsonl")
	if err := os.WriteFile(subPath, []byte(strings.Join(subagentTranscriptLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write subagent fixture: %v", err)
	}
	return mainPath
}

func testConfig(t *testing.T, transcriptsRoot string) Config {
	t.Helper()
	return Config{
		TranscriptsRoot: transcriptsRoot,
		StorePath:       filepath.Join(t.TempDir(), "nested", "cost.db"),
	}
}

// TestRunOnce_IngestsFullAttributeSet checks a single RunOnce pass against the fixture tree
// ingests the main and subagent transcripts, flags the malformed line as an error rather than
// aborting, and persists every acceptance-criterion attribute/metric on the cost side.
func TestRunOnce_IngestsFullAttributeSet(t *testing.T) {
	root := t.TempDir()
	writeFixtureTree(t, root)
	cfg := testConfig(t, root)

	summary, err := RunOnce(cfg)
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if summary.TranscriptsScanned != 2 {
		t.Fatalf("got %d transcripts scanned, want 2 (main + 1 subagent)", summary.TranscriptsScanned)
	}
	if summary.ErrorsFlagged != 1 {
		t.Fatalf("got %d errors flagged, want 1 (the malformed line)", summary.ErrorsFlagged)
	}
	// 2 billable assistant turns in main + 1 in the subagent; the malformed line is counted
	// separately as ErrorsFlagged, not folded into EventsIngested.
	if summary.EventsIngested != 3 {
		t.Fatalf("got %d events ingested, want 3", summary.EventsIngested)
	}
	if summary.DimensionsRecorded == 0 {
		t.Fatalf("got 0 dimensions recorded, want > 0")
	}

	store, err := cost.Open(cfg.StorePath)
	if err != nil {
		t.Fatalf("cost.Open (read side): %v", err)
	}
	defer func() { _ = store.Close() }()

	// The malformed line parses to no JSON at all, so it carries no session id -- query the
	// whole store (scoped to this test's own fixture-only store-path) rather than by session.
	events, err := store.Query(cost.QueryFilter{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("got %d total events, want 4 (3 billable + 1 malformed-flagged error)", len(events))
	}

	var sawSonnet, sawOpus, sawSubagent, sawError, sawTool bool
	for _, e := range events {
		if e.Project != "/proj/one" {
			t.Errorf("event line %d: got project %q, want /proj/one", e.LineNo, e.Project)
		}
		switch {
		case e.ModelID == "claude-sonnet-5" && e.Agent == "":
			sawSonnet = true
			if e.Tokens.Input != 100 || e.Tokens.CacheWrite5m != 40 || e.Tokens.CacheWrite1h != 0 || e.Tokens.CacheRead != 20 || e.Tokens.Output != 10 {
				t.Errorf("sonnet event: unexpected token buckets: %+v", e.Tokens)
			}
			if e.PriceBasis == "" || e.PriceAsOf == "" {
				t.Errorf("sonnet event: missing price snapshot: basis=%q as_of=%q", e.PriceBasis, e.PriceAsOf)
			}
			if e.Total <= 0 {
				t.Errorf("sonnet event: got non-positive total cost %v", e.Total)
			}
		case e.ModelID == "claude-opus-4-8":
			sawOpus = true
		}
		if e.Agent == "foo" {
			sawSubagent = true
			if e.Role != cost.RoleAgent {
				t.Errorf("subagent event: got role %q, want agent", e.Role)
			}
		}
		if e.Errored {
			sawError = true
		}
		if strings.Contains(e.Tool, "Bash") {
			sawTool = true
		}
	}
	if !sawSonnet || !sawOpus {
		t.Errorf("expected events for both models, sawSonnet=%v sawOpus=%v", sawSonnet, sawOpus)
	}
	if !sawSubagent {
		t.Errorf("expected a subagent-attributed event (agent=foo)")
	}
	if !sawError {
		t.Errorf("expected the malformed line to surface as an errored cost event")
	}
	if !sawTool {
		t.Errorf("expected the tool_use line to carry tool=Bash")
	}

	// Rollups across every acceptance-mandated dimension must all succeed and be non-empty.
	for _, dim := range []cost.Dimension{cost.DimSession, cost.DimProject, cost.DimAgent, cost.DimTool, cost.DimError} {
		rows, err := store.Rollup(cost.QueryFilter{}, dim)
		if err != nil {
			t.Fatalf("Rollup(%s): %v", dim, err)
		}
		if len(rows) == 0 {
			t.Errorf("Rollup(%s): got 0 rows, want > 0", dim)
		}
	}

	assertDimsRecorded(t, cfg.StorePath, mustAbs(t, filepath.Join(root, "scope", "main.jsonl")))
}

// TestRunOnce_ResumableWatermark checks a second RunOnce pass against an unchanged transcript
// tree ingests nothing new (cost side and dims side both), and that appending fresh lines after
// the first pass is picked up incrementally rather than re-ingesting the whole file.
func TestRunOnce_ResumableWatermark(t *testing.T) {
	root := t.TempDir()
	mainPath := writeFixtureTree(t, root)
	cfg := testConfig(t, root)

	first, err := RunOnce(cfg)
	if err != nil {
		t.Fatalf("RunOnce (first pass): %v", err)
	}
	if first.EventsIngested == 0 {
		t.Fatalf("first pass ingested 0 events")
	}

	second, err := RunOnce(cfg)
	if err != nil {
		t.Fatalf("RunOnce (second pass, unchanged transcripts): %v", err)
	}
	if second.EventsIngested != 0 || second.ErrorsFlagged != 0 || second.DimensionsRecorded != 0 {
		t.Fatalf("second pass over unchanged transcripts got %+v, want all-zero (watermark should have skipped everything)", second)
	}

	// Append one more billable line to the main transcript and confirm only the new line is
	// picked up -- not a full re-ingest of the file.
	f, err := os.OpenFile(mainPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open main transcript for append: %v", err)
	}
	appended := `{"type":"assistant","sessionId":"sess-t1","isSidechain":false,"message":{"role":"assistant","model":"claude-sonnet-5","usage":{"input_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":1}}}` + "\n"
	if _, err := f.WriteString(appended); err != nil {
		t.Fatalf("append line: %v", err)
	}
	_ = f.Close()

	third, err := RunOnce(cfg)
	if err != nil {
		t.Fatalf("RunOnce (third pass, appended line): %v", err)
	}
	if third.EventsIngested != 1 {
		t.Fatalf("third pass got %d events ingested, want exactly 1 (the appended line)", third.EventsIngested)
	}

	store, err := cost.Open(cfg.StorePath)
	if err != nil {
		t.Fatalf("cost.Open: %v", err)
	}
	defer func() { _ = store.Close() }()
	events, err := store.Query(cost.QueryFilter{TranscriptPath: mustAbs(t, mainPath)})
	if err != nil {
		// TranscriptPath as stored may not be absolute depending on how it was opened; fall
		// back to session-scoped query if the exact-path filter finds nothing.
		events, err = store.Query(cost.QueryFilter{Session: "sess-t1"})
		if err != nil {
			t.Fatalf("Query fallback: %v", err)
		}
	}
	if len(events) == 0 {
		t.Fatalf("expected events to remain queryable after incremental ingest")
	}
}

// TestRunOnce_PriceSnapshotImmutable checks a cost event's stored price snapshot fields do not
// change across a second ingest pass, even though nothing here can force a live roster rate
// change -- the invariant under test is that Ingest never rewrites an already-stored row at
// all, which a second identical pass over the same watermark range makes directly observable:
// the row's own price fields are byte-identical before and after.
func TestRunOnce_PriceSnapshotImmutable(t *testing.T) {
	root := t.TempDir()
	writeFixtureTree(t, root)
	cfg := testConfig(t, root)

	if _, err := RunOnce(cfg); err != nil {
		t.Fatalf("RunOnce (first pass): %v", err)
	}
	store, err := cost.Open(cfg.StorePath)
	if err != nil {
		t.Fatalf("cost.Open: %v", err)
	}
	before, err := store.Query(cost.QueryFilter{Session: "sess-t1"})
	if err != nil {
		t.Fatalf("Query (before): %v", err)
	}
	_ = store.Close()

	if _, err := RunOnce(cfg); err != nil {
		t.Fatalf("RunOnce (second pass): %v", err)
	}
	store2, err := cost.Open(cfg.StorePath)
	if err != nil {
		t.Fatalf("cost.Open: %v", err)
	}
	defer func() { _ = store2.Close() }()
	after, err := store2.Query(cost.QueryFilter{Session: "sess-t1"})
	if err != nil {
		t.Fatalf("Query (after): %v", err)
	}

	if len(before) != len(after) {
		t.Fatalf("event count changed across a no-op second pass: before=%d after=%d", len(before), len(after))
	}
	for i := range before {
		b, a := before[i], after[i]
		if b.PriceBasis != a.PriceBasis || b.PriceAsOf != a.PriceAsOf || b.Total != a.Total || b.ID != a.ID {
			t.Errorf("event %d: price snapshot mutated across re-run: before=%+v after=%+v", i, b, a)
		}
	}
}

// TestOpenLedger_CreatesMissingStoreDirectory is a regression test for the fixed gap: a
// store-path whose parent directory does not exist yet (the common case for a first run
// against a fresh, non-default store location) must open cleanly rather than failing with a
// raw SQLite open error.
func TestOpenLedger_CreatesMissingStoreDirectory(t *testing.T) {
	root := t.TempDir()
	storePath := filepath.Join(root, "does", "not", "exist", "cost.db")
	if _, err := os.Stat(filepath.Dir(storePath)); err == nil {
		t.Fatalf("test setup invariant broken: parent directory already exists")
	}

	ledger, err := OpenLedger(storePath)
	if err != nil {
		t.Fatalf("OpenLedger against a missing parent directory: %v", err)
	}
	defer func() { _ = ledger.Close() }()

	if _, err := os.Stat(storePath); err != nil {
		t.Fatalf("expected store file to exist after OpenLedger: %v", err)
	}
}

// TestRunOnce_UnknownModelDoesNotAbortWholeScan checks a transcript whose model the roster
// cannot price fails loudly for that transcript alone (per cost.Store.Ingest's documented
// contract), while a sibling transcript with a resolvable model still gets ingested in the
// same pass -- one bad session must not blank out an entire collection run.
func TestRunOnce_UnknownModelDoesNotAbortWholeScan(t *testing.T) {
	root := t.TempDir()
	goodScope := filepath.Join(root, "good")
	badScope := filepath.Join(root, "bad")
	if err := os.MkdirAll(goodScope, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(badScope, 0o755); err != nil {
		t.Fatal(err)
	}
	goodLine := `{"type":"assistant","sessionId":"sess-good","isSidechain":false,"cwd":"/proj/good","message":{"role":"assistant","model":"claude-sonnet-5","usage":{"input_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":1}}}` + "\n"
	badLine := `{"type":"assistant","sessionId":"sess-bad","isSidechain":false,"cwd":"/proj/bad","message":{"role":"assistant","model":"claude-nonexistent-model-9","usage":{"input_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":1}}}` + "\n"
	if err := os.WriteFile(filepath.Join(goodScope, "main.jsonl"), []byte(goodLine), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badScope, "main.jsonl"), []byte(badLine), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := testConfig(t, root)
	summary, err := RunOnce(cfg)
	if err == nil {
		t.Fatalf("expected RunOnce to report the unresolvable-model transcript's error, got nil")
	}
	if summary.EventsIngested < 1 {
		t.Fatalf("expected the good transcript to still be ingested despite the bad one failing, got summary=%+v", summary)
	}

	store, err := cost.Open(cfg.StorePath)
	if err != nil {
		t.Fatalf("cost.Open: %v", err)
	}
	defer func() { _ = store.Close() }()
	goodEvents, err := store.Query(cost.QueryFilter{Session: "sess-good"})
	if err != nil {
		t.Fatalf("Query sess-good: %v", err)
	}
	if len(goodEvents) != 1 {
		t.Fatalf("got %d events for sess-good, want 1", len(goodEvents))
	}
	badEvents, err := store.Query(cost.QueryFilter{Session: "sess-bad"})
	if err != nil {
		t.Fatalf("Query sess-bad: %v", err)
	}
	if len(badEvents) != 0 {
		t.Fatalf("got %d events for sess-bad (unresolvable model), want 0 -- an unpriceable turn must not be stored at zero/guessed cost", len(badEvents))
	}
}

// TestRunOnce_NoTranscripts checks an empty (but existing) transcripts root is a clean no-op,
// not an error -- the common steady state between sessions for an auto-started watcher.
func TestRunOnce_NoTranscripts(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig(t, root)
	summary, err := RunOnce(cfg)
	if err != nil {
		t.Fatalf("RunOnce against an empty transcripts root: %v", err)
	}
	if summary.TranscriptsScanned != 0 || summary.EventsIngested != 0 {
		t.Fatalf("got %+v, want an all-zero summary", summary)
	}
}

// TestRunOnce_MissingTranscriptsRoot checks a transcripts root that does not exist on disk at
// all is also a clean no-op (filepath.Glob against a missing directory yields no matches, not
// an error) -- an auto-starting watcher on a machine that has never run Claude Code yet, or
// whose canonical log directory has not been created, must not fail outright.
func TestRunOnce_MissingTranscriptsRoot(t *testing.T) {
	cfg := testConfig(t, filepath.Join(t.TempDir(), "never-created"))
	summary, err := RunOnce(cfg)
	if err != nil {
		t.Fatalf("RunOnce against a nonexistent transcripts root: %v", err)
	}
	if summary.TranscriptsScanned != 0 {
		t.Fatalf("got %+v, want zero transcripts scanned", summary)
	}
}

// TestRunOnce_ValidatesConfig checks RunOnce rejects an incomplete Config outright rather than
// opening a store or scanning anything.
func TestRunOnce_ValidatesConfig(t *testing.T) {
	if _, err := RunOnce(Config{}); err == nil {
		t.Fatal("RunOnce(Config{}) succeeded, want a validation error")
	}
	if _, err := RunOnce(Config{TranscriptsRoot: "/tmp"}); err == nil {
		t.Fatal("RunOnce with no StorePath succeeded, want a validation error")
	}
}

// assertDimsRecorded opens the store's dimensions tables directly (the same file the cost
// package's own tables live in) and checks watch's supplementary per-turn dimensions -- service
// tier, duration, time-correlated skill -- were recorded and the skill marker from line 2
// carried forward onto line 3, which set none of its own.
func assertDimsRecorded(t *testing.T, storePath, mainPath string) {
	t.Helper()
	db, err := sql.Open("sqlite", storePath)
	if err != nil {
		t.Fatalf("open dims db: %v", err)
	}
	defer func() { _ = db.Close() }()

	rows, err := db.Query(
		`SELECT line_no, service_tier, duration_ms, skill FROM watcher_dim_events WHERE transcript_path = ? ORDER BY line_no`,
		mainPath,
	)
	if err != nil {
		t.Fatalf("query watcher_dim_events: %v", err)
	}
	defer func() { _ = rows.Close() }()

	type row struct {
		lineNo      int
		serviceTier string
		durationMs  sql.NullInt64
		skill       string
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.lineNo, &r.serviceTier, &r.durationMs, &r.skill); err != nil {
			t.Fatalf("scan watcher_dim_events row: %v", err)
		}
		got = append(got, r)
	}
	if len(got) == 0 {
		t.Fatalf("no watcher_dim_events rows recorded for %s", mainPath)
	}

	byLine := map[int]row{}
	for _, r := range got {
		byLine[r.lineNo] = r
	}
	line2, ok := byLine[2]
	if !ok || line2.serviceTier != "standard" || !line2.durationMs.Valid || line2.durationMs.Int64 != 1234 || line2.skill != "triage" {
		t.Errorf("line 2 dims: got %+v, want service_tier=standard duration_ms=1234 skill=triage", byLine[2])
	}
	line3, ok := byLine[3]
	if !ok || line3.serviceTier != "priority" || line3.skill != "triage" {
		t.Errorf("line 3 dims: got %+v, want service_tier=priority skill=triage (carried forward from line 2)", byLine[3])
	}

	var watermarkLine int
	var activeSkill string
	if err := db.QueryRow(
		`SELECT last_line, active_skill FROM watcher_dim_watermarks WHERE transcript_path = ?`, mainPath,
	).Scan(&watermarkLine, &activeSkill); err != nil {
		t.Fatalf("query watcher_dim_watermarks: %v", err)
	}
	if watermarkLine != len(mainTranscriptLines) || activeSkill != "triage" {
		t.Errorf("watermark: got last_line=%d active_skill=%q, want last_line=%d active_skill=triage", watermarkLine, activeSkill, len(mainTranscriptLines))
	}
}

// TestRunOnce_BlankLinesKeepDimsAndCostLineNumbersAligned is a regression test for the join-key
// contract: watcher_dim_events and cost_events both key a turn by (transcript_path, line_no), and
// a consumer joins them on it. transcript.Turns numbers non-blank lines only, so the dims scan
// must do the same -- a blank line in the transcript must not shift the dims line_no out of step
// with the cost line_no for the same content line.
func TestRunOnce_BlankLinesKeepDimsAndCostLineNumbersAligned(t *testing.T) {
	root := t.TempDir()
	scopeDir := filepath.Join(root, "scope")
	if err := os.MkdirAll(scopeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A blank line precedes the sole billable assistant turn: cost_events must key it at line 2
	// (blank not counted), and watcher_dim_events must agree.
	lines := []string{
		`{"type":"user","sessionId":"sess-blank","isSidechain":false,"cwd":"/proj/blank","message":{"role":"user","content":"hi"}}`,
		``,
		`{"type":"assistant","sessionId":"sess-blank","isSidechain":false,"durationMs":77,"message":{"role":"assistant","model":"claude-sonnet-5","usage":{"input_tokens":3,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":1,"service_tier":"standard"}}}`,
	}
	mainPath := filepath.Join(scopeDir, "main.jsonl")
	if err := os.WriteFile(mainPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t, root)
	if _, err := RunOnce(cfg); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	store, err := cost.Open(cfg.StorePath)
	if err != nil {
		t.Fatalf("cost.Open: %v", err)
	}
	defer func() { _ = store.Close() }()
	events, err := store.Query(cost.QueryFilter{Session: "sess-blank"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	var costLine int
	for _, e := range events {
		if e.ModelID == "claude-sonnet-5" {
			costLine = e.LineNo
		}
	}
	if costLine == 0 {
		t.Fatalf("expected a billable assistant event for sess-blank")
	}

	db, err := sql.Open("sqlite", cfg.StorePath)
	if err != nil {
		t.Fatalf("open dims db: %v", err)
	}
	defer func() { _ = db.Close() }()
	var tier string
	if err := db.QueryRow(
		`SELECT service_tier FROM watcher_dim_events WHERE transcript_path = ? AND line_no = ?`,
		mustAbs(t, mainPath), costLine,
	).Scan(&tier); err != nil {
		t.Fatalf("no dims row at the same line_no cost keyed the turn under (%d): %v -- join key is misaligned across a blank line", costLine, err)
	}
	if tier != "standard" {
		t.Errorf("dims row at line %d: got service_tier %q, want standard", costLine, tier)
	}
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatalf("filepath.Abs(%s): %v", p, err)
	}
	return abs
}
