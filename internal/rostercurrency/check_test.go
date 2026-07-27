package rostercurrency

import (
	"testing"
	"time"

	"github.com/johnrichter/anthropic-tools/internal/specs"
)

func f(v float64) *float64 { return &v }
func n(v int) *int         { return &v }

// fullPriceTable is a complete, sourced price table -- every rate present.
func fullPriceTable() specs.PriceTable {
	return specs.PriceTable{
		Input: f(5), Output: f(25), CacheWrite5m: f(6.25), CacheWrite1h: f(10), CacheRead: f(0.5),
	}
}

func TestCheck_NewModelProducesSchemaValidProposedRow(t *testing.T) {
	doc := &specs.Document{
		AsOf: time.Date(2026, 7, 27, 0, 0, 0, 0, time.UTC),
		Model: map[string]specs.ModelEntry{
			"claude-opus-9-1-20260601": {
				DisplayName: "Claude Opus 9.1", IDConfirmed: true,
				MinCacheablePrefix: n(512),
				Price:              specs.Price{List: fullPriceTable()},
			},
		},
		BatchDiscount: f(0.5),
	}
	report, diags, err := Check(doc, map[string]bool{}, "schemas/model-roster/v1.0.0")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("Check produced schema diagnostics on its own proposed row: %v", diags)
	}
	if report.CheckedCount != 1 {
		t.Fatalf("CheckedCount = %d, want 1", report.CheckedCount)
	}
	if len(report.NewModels) != 1 {
		t.Fatalf("NewModels = %d, want 1", len(report.NewModels))
	}
	finding := report.NewModels[0]
	if finding.ID != "claude-opus-9-1" {
		t.Fatalf("finding.ID = %q, want normalized id without the snapshot suffix", finding.ID)
	}
	if finding.ProposedRow["family"] != "opus" {
		t.Errorf("family = %v, want opus", finding.ProposedRow["family"])
	}
	if finding.ProposedRow["release_date"] != "2026-06-01" {
		t.Errorf("release_date = %v, want 2026-06-01 (sourced from the snapshot suffix)", finding.ProposedRow["release_date"])
	}
	// The row must independently pass the real roster schema, not just this
	// package's own bookkeeping.
	rowDiags, err := ValidateProposedRow(finding.ID, finding.ProposedRow, report.AsOf)
	if err != nil {
		t.Fatalf("ValidateProposedRow: %v", err)
	}
	if len(rowDiags) != 0 {
		t.Fatalf("proposed row is not schema-valid: %v", rowDiags)
	}
}

func TestCheck_CrossFamilyRankNeverGuessed(t *testing.T) {
	doc := &specs.Document{
		AsOf: time.Now(),
		Model: map[string]specs.ModelEntry{
			"claude-fable-9": {
				DisplayName: "Claude Fable 9", IDConfirmed: true,
				MinCacheablePrefix: n(1),
				Price:              specs.Price{List: fullPriceTable()},
			},
		},
		BatchDiscount: f(0.5),
	}
	report, _, err := Check(doc, map[string]bool{}, "v1")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(report.NewModels) != 1 {
		t.Fatalf("NewModels = %d, want 1", len(report.NewModels))
	}
	finding := report.NewModels[0]
	if finding.ProposedRow["cross_family_rank"] != nil {
		t.Errorf("cross_family_rank = %v, want nil (never guessed)", finding.ProposedRow["cross_family_rank"])
	}
	if !contains(finding.Unestablished, "cross_family_rank") {
		t.Errorf("Unestablished = %v, want it to name cross_family_rank", finding.Unestablished)
	}
}

func TestCheck_UnsourcedFieldsAreUnestablishedNotDefaulted(t *testing.T) {
	// Every optional vendor-fact field is deliberately left unsourced: no
	// min_cacheable_prefix, no batch discount, an incomplete price table
	// (only Input set), no snapshot date in the id.
	doc := &specs.Document{
		AsOf: time.Now(),
		Model: map[string]specs.ModelEntry{
			"claude-haiku-9": {
				DisplayName: "Claude Haiku 9", IDConfirmed: true,
				MinCacheablePrefix: nil,
				Price:              specs.Price{List: specs.PriceTable{Input: f(1)}},
			},
		},
		BatchDiscount: nil,
	}
	report, diags, err := Check(doc, map[string]bool{}, "v1")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("unexpected schema diagnostics: %v", diags)
	}
	finding := report.NewModels[0]
	for _, want := range []string{"min_cacheable_prefix", "batch_discount", "price.list", "release_date"} {
		if !contains(finding.Unestablished, want) {
			t.Errorf("Unestablished = %v, missing %q", finding.Unestablished, want)
		}
	}
	if finding.ProposedRow["min_cacheable_prefix"] != nil {
		t.Errorf("min_cacheable_prefix = %v, want nil", finding.ProposedRow["min_cacheable_prefix"])
	}
	if finding.ProposedRow["batch_discount"] != nil {
		t.Errorf("batch_discount = %v, want nil", finding.ProposedRow["batch_discount"])
	}
	price, ok := finding.ProposedRow["price"].(map[string]any)
	if !ok {
		t.Fatalf("price is not a map: %v", finding.ProposedRow["price"])
	}
	if price["list"] != nil {
		t.Errorf("price.list = %v, want nil for an incomplete rate table (a partial table cannot be costed)", price["list"])
	}
	if price["contract"] != nil {
		t.Errorf("price.contract = %v, want nil", price["contract"])
	}
}

func TestCheck_UnconfirmedIDNeverProposed(t *testing.T) {
	// A retired model still listed on the pricing page, with an id this
	// discovery only guessed from its display name, must never be proposed:
	// keying a roster row by a guessed id is worse than not proposing at all.
	doc := &specs.Document{
		AsOf: time.Now(),
		Model: map[string]specs.ModelEntry{
			"claude-legacy-1": {DisplayName: "Claude Legacy 1", IDConfirmed: false, Price: specs.Price{List: fullPriceTable()}},
		},
	}
	report, _, err := Check(doc, map[string]bool{}, "v1")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if report.CheckedCount != 0 {
		t.Errorf("CheckedCount = %d, want 0 -- an unconfirmed id is never checked", report.CheckedCount)
	}
	if len(report.NewModels) != 0 {
		t.Fatalf("NewModels = %v, want none for an unconfirmed id", report.NewModels)
	}
}

func TestCheck_CurrentRosterProducesNoFinding(t *testing.T) {
	doc := &specs.Document{
		AsOf: time.Now(),
		Model: map[string]specs.ModelEntry{
			"claude-sonnet-5-20260101": {DisplayName: "Claude Sonnet 5", IDConfirmed: true, Price: specs.Price{List: fullPriceTable()}},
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
	if report.CheckedCount != 1 {
		t.Errorf("CheckedCount = %d, want 1", report.CheckedCount)
	}
	if len(report.NewModels) != 0 {
		t.Fatalf("NewModels = %v, want none: the roster already has this id", report.NewModels)
	}
}

func TestCheck_MalformedIDFailsRatherThanProposingGarbage(t *testing.T) {
	doc := &specs.Document{
		AsOf: time.Now(),
		Model: map[string]specs.ModelEntry{
			"not-a-claude-model-id": {DisplayName: "Mystery Model", IDConfirmed: true, Price: specs.Price{List: fullPriceTable()}},
		},
	}
	_, _, err := Check(doc, map[string]bool{}, "v1")
	if err == nil {
		t.Fatal("Check: want error for a confirmed id that does not parse as a pinned model id, got nil")
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
