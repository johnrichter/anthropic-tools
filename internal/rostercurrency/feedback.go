package rostercurrency

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/johnrichter/claude-shared-tooling/go/fsx"
)

// FeedbackSchema identifies the register document shape a roster-stale finding is filed under:
// the delivery-agent-team's feedback-register/v1 contract -- {schema, project, entries[]}, one
// entry per finding, ranked downstream by impact*urgency.
const FeedbackSchema = "feedback-register/v1"

// staleImpact and staleUrgency score a roster-stale finding. Impact is high: every roster
// projection (the plan-schema model enum, the authoring gate's allowlist, the rate table) treats
// an absent row as roster-stale, not as a decision input, until the row lands. Urgency is high:
// the gap opens the moment the model ships, not on some later schedule.
const (
	staleImpact  = 4
	staleUrgency = 4
)

// FeedbackEntry is one register row.
type FeedbackEntry struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	SourceTaskID     string `json:"source_task_id,omitempty"`
	Feedback         string `json:"feedback"`
	ProposedSolution string `json:"proposed_solution,omitempty"`
	WhyItMatters     string `json:"why_it_matters,omitempty"`
	Impact           int    `json:"impact"`
	Urgency          int    `json:"urgency"`
	Criticality      int    `json:"criticality"`
	Added            string `json:"added,omitempty"`
}

// FeedbackRegister is the append-only feedback.json document a roster-stale finding is opened
// in.
type FeedbackRegister struct {
	Schema  string          `json:"schema"`
	Project string          `json:"project,omitempty"`
	Entries []FeedbackEntry `json:"entries"`
}

// LoadFeedbackRegister reads path, tolerating an absent file as a fresh, empty, schema-stamped
// register -- this check's first finding for a project does not require one to pre-exist.
func LoadFeedbackRegister(path string) (FeedbackRegister, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return FeedbackRegister{Schema: FeedbackSchema}, nil
		}
		return FeedbackRegister{}, fmt.Errorf("rostercurrency: read %s: %w", path, err)
	}
	var reg FeedbackRegister
	if err := json.Unmarshal(raw, &reg); err != nil {
		return FeedbackRegister{}, fmt.Errorf("rostercurrency: parse %s: %w", path, err)
	}
	if reg.Schema == "" {
		reg.Schema = FeedbackSchema
	}
	return reg, nil
}

// OpenRosterStaleFinding appends one roster-stale entry to reg naming ids, rosterRef and the
// refresh action (review reportPath, then land a human-approved commit). Its id is FB<n>,
// n = len(reg.Entries)+1, matching the register's own append-order convention. reg's backing
// array is never mutated.
func OpenRosterStaleFinding(reg FeedbackRegister, ids []string, rosterRef, reportPath, at string) (FeedbackRegister, FeedbackEntry) {
	sorted := append([]string{}, ids...)
	sort.Strings(sorted)
	list := strings.Join(sorted, ", ")

	entry := FeedbackEntry{
		ID:    fmt.Sprintf("FB%d", len(reg.Entries)+1),
		Title: fmt.Sprintf("roster-stale: %s missing from model-roster.json", list),
		Feedback: fmt.Sprintf(
			"roster-currency discovered %d released model(s) not in the roster at %s: %s.",
			len(sorted), rosterRef, list,
		),
		ProposedSolution: fmt.Sprintf(
			"Review the proposed row(s) in %s, fill in any field it left unestablished from the vendor pages, and land a human-approved commit adding them to ai-shared-lib/schemas/model-roster/model-roster.json.",
			reportPath,
		),
		WhyItMatters: "every roster projection (plan-schema enum, authoring-gate allowlist, rate table) treats an absent row as roster-stale, not as a decision input, until this lands.",
		Impact:       staleImpact,
		Urgency:      staleUrgency,
		Criticality:  staleImpact * staleUrgency,
		Added:        at,
	}
	out := reg
	out.Entries = append(append([]FeedbackEntry{}, reg.Entries...), entry)
	return out, entry
}

// SaveFeedbackRegister writes reg to path atomically, pretty-printed for reviewability.
func SaveFeedbackRegister(path string, reg FeedbackRegister) error {
	raw, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return fmt.Errorf("rostercurrency: encode feedback register: %w", err)
	}
	raw = append(raw, '\n')
	if err := fsx.WriteAtomic(path, raw, reportFilePerm); err != nil {
		return fmt.Errorf("rostercurrency: write %s: %w", path, err)
	}
	return nil
}
