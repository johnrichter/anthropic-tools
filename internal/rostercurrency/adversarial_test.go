package rostercurrency

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/johnrichter/anthropic-tools/internal/specs"
)

// TestCheck_MultipleNewModelsAllReported verifies more than one missing
// model in a single run all surface as findings, not just the first.
func TestCheck_MultipleNewModelsAllReported(t *testing.T) {
	doc := &specs.Document{
		AsOf: time.Now(),
		Model: map[string]specs.ModelEntry{
			"claude-opus-9-1":  {DisplayName: "Opus 9.1", IDConfirmed: true, Price: specs.Price{List: fullPriceTable()}},
			"claude-haiku-9-1": {DisplayName: "Haiku 9.1", IDConfirmed: true, Price: specs.Price{List: fullPriceTable()}},
			"claude-sonnet-5":  {DisplayName: "Sonnet 5", IDConfirmed: true, Price: specs.Price{List: fullPriceTable()}},
		},
		BatchDiscount: f(0.5),
	}
	report, diags, err := Check(doc, map[string]bool{"claude-sonnet-5": true}, "v1")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if len(report.NewModels) != 2 {
		t.Fatalf("NewModels = %d, want 2 (sonnet already in roster is excluded)", len(report.NewModels))
	}
}

// TestPinnedRosterIDs_NeverWritesToRosterRepo asserts PinnedRosterIDs -- the
// monorepo read path -- makes no filesystem change to the checkout it reads
// from. `git show` is read-only by construction, but this pins that
// invariant against regression (e.g. a future switch to `git checkout`).
func TestPinnedRosterIDs_NeverWritesToRosterRepo(t *testing.T) {
	dir := initTestRosterRepo(t, validRosterJSON, "schemas/model-roster/v1.0.0")
	before := treeHash(t, dir)

	if _, err := PinnedRosterIDs(context.Background(), dir, "schemas/model-roster/v1.0.0"); err != nil {
		t.Fatalf("PinnedRosterIDs: %v", err)
	}

	after := treeHash(t, dir)
	if before != after {
		t.Fatalf("roster repo tree changed after PinnedRosterIDs: before=%s after=%s", before, after)
	}
	// Working tree itself carries no untracked/modified files either.
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Fatalf("git status --porcelain non-empty after PinnedRosterIDs: %q", out)
	}
}

func treeHash(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "HEAD^{tree}")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestCLI_ProposedRowNeverGuessesUnsourcedFields runs the real binary end to
// end against a fixture with no batch discount, no min-cacheable-prefix, and
// no release-date-bearing id, and asserts every such field lands in the
// written report.json as unestablished/null, matching the acceptance
// criterion that an unsourced field is never guessed.
func TestCLI_ProposedRowNeverGuessesUnsourcedFields(t *testing.T) {
	cwd := t.TempDir()
	rosterRepo := initTestRosterRepo(t, validRosterJSON, "schemas/model-roster/v1.0.0")

	feedPath := filepath.Join(cwd, "release-feed.json")
	writeReleaseFeed(t, feedPath, map[string]specs.ModelEntry{
		"claude-fable-9": {
			DisplayName: "Claude Fable 9", IDConfirmed: true,
			Price: specs.Price{List: specs.PriceTable{Input: f(1)}}, // incomplete table
		},
	}, nil)

	record, _ := runCLI(t, cwd,
		"--release-feed", feedPath,
		"--roster-repo", rosterRepo,
		"--roster-ref", "schemas/model-roster/v1.0.0",
		"--out", "report.json",
		"--feedback-register", "feedback.json",
	)
	if record["status"] != "gate_negative" {
		t.Fatalf("status = %v, want gate_negative; record=%v", record["status"], record)
	}

	raw, err := os.ReadFile(filepath.Join(cwd, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.NewModels) != 1 {
		t.Fatalf("NewModels = %d, want 1", len(report.NewModels))
	}
	finding := report.NewModels[0]
	for _, want := range []string{"cross_family_rank", "batch_discount", "price.list", "release_date"} {
		if !contains(finding.Unestablished, want) {
			t.Errorf("Unestablished = %v, missing %q", finding.Unestablished, want)
		}
	}
	if finding.ProposedRow["cross_family_rank"] != nil {
		t.Errorf("cross_family_rank = %v, want null in the written report (never guessed)", finding.ProposedRow["cross_family_rank"])
	}
}
