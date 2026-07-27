package specs

import "testing"

func TestRateHistory_AppendOnly_RefusesDuplicateDate(t *testing.T) {
	h := &RateHistory{}
	doc := &Document{
		Source: Source{PricingURL: "https://example.test/pricing"},
		Model: map[string]ModelEntry{
			"claude-opus": {Price: Price{List: PriceTable{Input: floatPtr(1.0)}}},
		},
	}

	if err := h.Append("2026-07-27", doc); err != nil {
		t.Fatalf("first Append: %v", err)
	}
	if len(h.Entries) != 1 {
		t.Fatalf("want 1 entry, got %d", len(h.Entries))
	}

	// A second fetch on the same date must never overwrite the first --
	// the ledger only ever grows, feeding cost's historical repricing.
	err := h.Append("2026-07-27", doc)
	if err != ErrDateExists {
		t.Fatalf("want ErrDateExists, got %v", err)
	}
	if len(h.Entries) != 1 {
		t.Fatalf("a refused Append must not mutate history: got %d entries", len(h.Entries))
	}
}

func TestRateHistory_AppendDistinctDates(t *testing.T) {
	h := &RateHistory{}
	doc := &Document{Model: map[string]ModelEntry{}}

	if err := h.Append("2026-07-26", doc); err != nil {
		t.Fatalf("Append 2026-07-26: %v", err)
	}
	if err := h.Append("2026-07-27", doc); err != nil {
		t.Fatalf("Append 2026-07-27: %v", err)
	}
	if len(h.Entries) != 2 {
		t.Fatalf("want 2 entries, got %d", len(h.Entries))
	}
}
