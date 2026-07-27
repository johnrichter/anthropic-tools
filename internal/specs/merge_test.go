package specs

import "testing"

func TestMerge_NeverClobbersNegotiatedRate(t *testing.T) {
	contract := &PriceTable{Input: floatPtr(1.5)}
	prev := &Document{Model: map[string]ModelEntry{
		"claude-opus": {DisplayName: "Claude Opus", Price: Price{Contract: contract}},
	}}
	nextListRate := floatPtr(3.0)
	next := &Document{Model: map[string]ModelEntry{
		"claude-opus": {DisplayName: "Claude Opus", Price: Price{List: PriceTable{Input: nextListRate}}},
	}}

	merged := Merge(prev, next)

	got := merged.Model["claude-opus"]
	if got.Price.Contract == nil || *got.Price.Contract.Input != 1.5 {
		t.Fatalf("negotiated contract rate was clobbered: got %+v", got.Price.Contract)
	}
	if got.Price.List.Input == nil || *got.Price.List.Input != 3.0 {
		t.Fatalf("fresh list rate was not carried forward: got %+v", got.Price.List)
	}
}

func TestMerge_LeavesModelWithNoPriorContractAlone(t *testing.T) {
	prev := &Document{Model: map[string]ModelEntry{}}
	next := &Document{Model: map[string]ModelEntry{
		"claude-sonnet": {DisplayName: "Claude Sonnet"},
	}}

	merged := Merge(prev, next)

	if merged.Model["claude-sonnet"].Price.Contract != nil {
		t.Fatal("a model with no prior document entry must not gain a contract rate from nowhere")
	}
}

func TestMerge_NilPrevIsNoOp(t *testing.T) {
	next := &Document{Model: map[string]ModelEntry{"x": {DisplayName: "X"}}}
	if got := Merge(nil, next); got != next {
		t.Fatal("Merge(nil, next) must return next unchanged")
	}
}

func floatPtr(v float64) *float64 { return &v }
