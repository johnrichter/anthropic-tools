package rostercurrency

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFeedbackRegister_MissingFileIsFreshRegister(t *testing.T) {
	reg, err := LoadFeedbackRegister(filepath.Join(t.TempDir(), "feedback.json"))
	if err != nil {
		t.Fatalf("LoadFeedbackRegister: %v", err)
	}
	if reg.Schema != FeedbackSchema {
		t.Errorf("Schema = %q, want %q", reg.Schema, FeedbackSchema)
	}
	if len(reg.Entries) != 0 {
		t.Errorf("Entries = %v, want none", reg.Entries)
	}
}

func TestOpenRosterStaleFinding_NamesRefreshActionAndNumbersByAppendOrder(t *testing.T) {
	reg := FeedbackRegister{Schema: FeedbackSchema, Entries: []FeedbackEntry{{ID: "FB1"}}}
	out, entry := OpenRosterStaleFinding(reg, []string{"claude-opus-9", "claude-haiku-9"}, "v1.0.0", "report.json", "2026-07-27")

	if entry.ID != "FB2" {
		t.Errorf("entry.ID = %q, want FB2 (len(existing)+1)", entry.ID)
	}
	if len(out.Entries) != 2 {
		t.Fatalf("out.Entries = %d, want 2", len(out.Entries))
	}
	if len(reg.Entries) != 1 {
		t.Fatalf("input reg.Entries mutated: len = %d, want 1 (append-only, no aliasing)", len(reg.Entries))
	}
	if !strings.Contains(entry.ProposedSolution, "report.json") {
		t.Errorf("ProposedSolution = %q, want it to name the report path as the review artifact", entry.ProposedSolution)
	}
	if !strings.Contains(entry.ProposedSolution, "human-approved commit") {
		t.Errorf("ProposedSolution = %q, want it to name a human-approved commit as the refresh action", entry.ProposedSolution)
	}
	if !strings.Contains(entry.Title, "claude-haiku-9") || !strings.Contains(entry.Title, "claude-opus-9") {
		t.Errorf("Title = %q, want it to name both missing ids", entry.Title)
	}
	// Ids must be sorted in the rendered list regardless of input order, so
	// the finding is deterministic across runs.
	if !strings.Contains(entry.Feedback, "claude-haiku-9, claude-opus-9") {
		t.Errorf("Feedback = %q, want ids sorted", entry.Feedback)
	}
	if entry.Criticality != entry.Impact*entry.Urgency {
		t.Errorf("Criticality = %d, want Impact*Urgency = %d", entry.Criticality, entry.Impact*entry.Urgency)
	}
}

func TestSaveAndLoadFeedbackRegister_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feedback.json")
	reg := FeedbackRegister{Schema: FeedbackSchema, Entries: []FeedbackEntry{{ID: "FB1", Title: "x", Impact: 4, Urgency: 4, Criticality: 16}}}
	if err := SaveFeedbackRegister(path, reg); err != nil {
		t.Fatalf("SaveFeedbackRegister: %v", err)
	}
	got, err := LoadFeedbackRegister(path)
	if err != nil {
		t.Fatalf("LoadFeedbackRegister: %v", err)
	}
	if len(got.Entries) != 1 || got.Entries[0].ID != "FB1" {
		t.Errorf("round-tripped register = %+v, want the one entry preserved", got)
	}
}
