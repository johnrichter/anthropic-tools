package rostercurrency

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/johnrichter/anthropic-tools/internal/specs"
)

// binPath is built once per test binary run into a scratch dir well outside
// any working directory a test uses for --out/--feedback-register, so the
// "writes nothing else" assertions below can never trip on the build itself.
var binPath = func() string {
	dir, err := os.MkdirTemp("", "roster-currency-bin-*")
	if err != nil {
		panic(err)
	}
	path := filepath.Join(dir, "roster-currency")
	root := findModuleRoot()
	cmd := exec.Command("go", "build", "-o", path, "./cmd/roster-currency")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		panic("build roster-currency: " + err.Error() + "\n" + string(out))
	}
	return path
}()

func findModuleRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("go.mod not found above " + dir)
		}
		dir = parent
	}
}

func writeReleaseFeed(t *testing.T, path string, models map[string]specs.ModelEntry, batchDiscount *float64) {
	t.Helper()
	doc := specs.Document{AsOf: time.Now().UTC(), Model: models, BatchDiscount: batchDiscount, Missing: []string{}}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// runCLI runs the built roster-currency binary from cwd (the test's own
// scratch dir) with args, and returns its parsed clikit record plus every
// file present in cwd afterward, relative to cwd, for the "writes nothing
// outside its own output path" assertion.
func runCLI(t *testing.T, cwd string, args ...string) (record map[string]any, filesAfter []string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), binPath, args...)
	cmd.Dir = cwd
	out, _ := cmd.CombinedOutput() // non-zero exit is a normal, asserted outcome here
	if err := json.Unmarshal(out, &record); err != nil {
		t.Fatalf("stdout is not a clikit JSON record: %v\noutput:\n%s", err, out)
	}
	entries, err := os.ReadDir(cwd)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		filesAfter = append(filesAfter, e.Name())
	}
	return record, filesAfter
}

func containsAll(have []string, want ...string) bool {
	set := map[string]bool{}
	for _, h := range have {
		set[h] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

func TestCLI_NewModelWritesOnlyReportAndFeedback(t *testing.T) {
	cwd := t.TempDir()
	rosterRepo := initTestRosterRepo(t, validRosterJSON, "schemas/model-roster/v1.0.0")

	feedPath := filepath.Join(cwd, "release-feed.json")
	writeReleaseFeed(t, feedPath, map[string]specs.ModelEntry{
		"claude-opus-9-1-20260601": {
			DisplayName: "Claude Opus 9.1", IDConfirmed: true,
			MinCacheablePrefix: n(512),
			Price:              specs.Price{List: fullPriceTable()},
		},
	}, f(0.5))

	record, files := runCLI(t, cwd,
		"--release-feed", feedPath,
		"--roster-repo", rosterRepo,
		"--roster-ref", "schemas/model-roster/v1.0.0",
		"--out", "report.json",
		"--feedback-register", "feedback.json",
	)

	if record["status"] != "gate_negative" {
		t.Fatalf("status = %v, want gate_negative for a released model missing from the roster; record=%v", record["status"], record)
	}
	if got := int(record["exit_code"].(float64)); got != 20 {
		t.Errorf("exit_code = %d, want 20 (gate_negative)", got)
	}

	// Only the fixture it was given, plus exactly its two declared writes,
	// may exist in the working directory afterward.
	want := []string{"release-feed.json", "report.json", "feedback.json"}
	if len(files) != len(want) || !containsAll(files, want...) {
		t.Fatalf("working dir contents = %v, want exactly %v (no writes outside configured output paths)", files, want)
	}

	reportRaw, err := os.ReadFile(filepath.Join(cwd, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	if err := json.Unmarshal(reportRaw, &report); err != nil {
		t.Fatalf("report.json is not a valid Report: %v", err)
	}
	if len(report.NewModels) != 1 || report.NewModels[0].ID != "claude-opus-9-1" {
		t.Fatalf("report.NewModels = %+v, want one finding for claude-opus-9-1", report.NewModels)
	}
	if report.NewModels[0].ProposedRow["cross_family_rank"] != nil {
		t.Errorf("cross_family_rank = %v, want nil in the written report", report.NewModels[0].ProposedRow["cross_family_rank"])
	}

	fbRaw, err := os.ReadFile(filepath.Join(cwd, "feedback.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reg FeedbackRegister
	if err := json.Unmarshal(fbRaw, &reg); err != nil {
		t.Fatalf("feedback.json is not a valid FeedbackRegister: %v", err)
	}
	if reg.Schema != FeedbackSchema {
		t.Errorf("feedback register schema = %q, want %q", reg.Schema, FeedbackSchema)
	}
	if len(reg.Entries) != 1 {
		t.Fatalf("feedback register entries = %d, want 1", len(reg.Entries))
	}
	entry := reg.Entries[0]
	if !strings.Contains(entry.Feedback, "claude-opus-9-1") {
		t.Errorf("finding feedback = %q, want it to name claude-opus-9-1", entry.Feedback)
	}
	if !strings.Contains(entry.ProposedSolution, "report.json") || !strings.Contains(entry.ProposedSolution, "human-approved commit") {
		t.Errorf("finding proposed_solution = %q, want it to name report.json review + a human-approved commit as the refresh action", entry.ProposedSolution)
	}
}

func TestCLI_CurrentRosterSucceedsAndWritesNoFeedback(t *testing.T) {
	cwd := t.TempDir()
	rosterRepo := initTestRosterRepo(t, validRosterJSON, "schemas/model-roster/v1.0.0")

	feedPath := filepath.Join(cwd, "release-feed.json")
	writeReleaseFeed(t, feedPath, map[string]specs.ModelEntry{
		"claude-sonnet-5-20260101": {DisplayName: "Claude Sonnet 5", IDConfirmed: true, Price: specs.Price{List: fullPriceTable()}},
	}, f(0.5))

	record, files := runCLI(t, cwd,
		"--release-feed", feedPath,
		"--roster-repo", rosterRepo,
		"--roster-ref", "schemas/model-roster/v1.0.0",
		"--out", "report.json",
		"--feedback-register", "feedback.json",
	)

	if record["status"] != "success" {
		t.Fatalf("status = %v, want success for a current roster; record=%v", record["status"], record)
	}
	if got := int(record["exit_code"].(float64)); got != 0 {
		t.Errorf("exit_code = %d, want 0", got)
	}

	// No feedback register is opened, and no finding, when nothing is stale.
	want := []string{"release-feed.json", "report.json"}
	if len(files) != len(want) || !containsAll(files, want...) {
		t.Fatalf("working dir contents = %v, want exactly %v (no feedback register written when the roster is current)", files, want)
	}
}

func TestCLI_UnresolvableRosterRefFailsLoud(t *testing.T) {
	cwd := t.TempDir()
	rosterRepo := initTestRosterRepo(t, validRosterJSON, "schemas/model-roster/v1.0.0")

	feedPath := filepath.Join(cwd, "release-feed.json")
	writeReleaseFeed(t, feedPath, map[string]specs.ModelEntry{
		"claude-sonnet-5": {DisplayName: "Claude Sonnet 5", IDConfirmed: true, Price: specs.Price{List: fullPriceTable()}},
	}, f(0.5))

	record, files := runCLI(t, cwd,
		"--release-feed", feedPath,
		"--roster-repo", rosterRepo,
		"--roster-ref", "schemas/model-roster/v9.9.9-nonexistent",
		"--out", "report.json",
		"--feedback-register", "feedback.json",
	)

	if record["status"] != "precondition_unmet" {
		t.Fatalf("status = %v, want precondition_unmet for an unresolvable roster ref; record=%v", record["status"], record)
	}
	if got := int(record["exit_code"].(float64)); got != 30 {
		t.Errorf("exit_code = %d, want 30 (precondition_unmet)", got)
	}
	// Nothing is written at all -- the precondition failed before any
	// comparison, report, or feedback write was attempted.
	want := []string{"release-feed.json"}
	if len(files) != len(want) || !containsAll(files, want...) {
		t.Fatalf("working dir contents = %v, want exactly %v (no write on an unresolvable ref)", files, want)
	}
}

func TestCLI_MissingRosterRefFlagIsUsageError(t *testing.T) {
	cwd := t.TempDir()
	record, _ := runCLI(t, cwd, "--out", "report.json")
	if record["status"] != "usage" {
		t.Fatalf("status = %v, want usage for a missing --roster-ref; record=%v", record["status"], record)
	}
}
