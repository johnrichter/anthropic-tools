package specs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/johnrichter/claude-shared-tooling/go/fsx"
)

// RateEntry is one dated snapshot of every model's list price.
type RateEntry struct {
	AsOf      string                `json:"as_of"`
	SourceURL string                `json:"source_url"`
	List      map[string]PriceTable `json:"list"`
}

// RateHistory is the append-only ledger cost repricing reads from.
type RateHistory struct {
	Entries []RateEntry `json:"entries"`
}

// ErrDateExists is returned by Append when history already carries an entry
// for the requested date -- the history is append-only, so this date's
// prices are never overwritten by a second fetch on the same day.
var ErrDateExists = errors.New("specs: rate-history already has an entry for this date")

// LoadRateHistory reads a rate-history ledger. A missing file returns an
// empty history, not an error -- the expected shape of "no history yet".
func LoadRateHistory(path string) (*RateHistory, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &RateHistory{}, nil
		}
		return nil, fmt.Errorf("specs: read %s: %w", path, err)
	}
	var h RateHistory
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil, fmt.Errorf("specs: parse %s: %w", path, err)
	}
	return &h, nil
}

// SaveRateHistory writes h atomically, pretty-printed for reviewability.
func SaveRateHistory(path string, h *RateHistory) error {
	raw, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return fmt.Errorf("specs: encode rate history: %w", err)
	}
	raw = append(raw, '\n')
	if err := fsx.WriteAtomic(path, raw, filePerm); err != nil {
		return fmt.Errorf("specs: write %s: %w", path, err)
	}
	return nil
}

// Append adds one dated snapshot of every model's list price from doc,
// sourced from doc.Source.PricingURL. It refuses -- returning ErrDateExists
// -- when h already has an entry for asOf, rather than overwriting it: the
// ledger only ever grows.
func (h *RateHistory) Append(asOf string, doc *Document) error {
	for _, e := range h.Entries {
		if e.AsOf == asOf {
			return ErrDateExists
		}
	}
	list := make(map[string]PriceTable, len(doc.Model))
	for id, entry := range doc.Model {
		list[id] = entry.Price.List
	}
	h.Entries = append(h.Entries, RateEntry{
		AsOf:      asOf,
		SourceURL: doc.Source.PricingURL,
		List:      list,
	})
	return nil
}
