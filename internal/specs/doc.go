// Package specs fetches Anthropic's published model specs and pricing,
// resolves each model's canonical ID, and maintains an append-only history of
// list prices for cost repricing.
//
// A field this package cannot source comes back nil/blank with its name
// recorded in the owning entry's Missing list, never a guessed value. A
// negotiated (contract) rate is never sourced by this package at all -- it
// only carries one forward from a prior document, so a fresh fetch never
// clobbers it.
package specs

import "time"

// PriceTable is one model's per-million-token rates. Every field is present
// in the document; a rate this package could not read is nil, not omitted.
type PriceTable struct {
	Input        *float64 `json:"input"`
	Output       *float64 `json:"output"`
	CacheWrite5m *float64 `json:"cache_write_5m"`
	CacheWrite1h *float64 `json:"cache_write_1h"`
	CacheRead    *float64 `json:"cache_read"`
}

// Price pairs a model's published list rate with any negotiated contract
// rate. Contract is never populated by a fetch; it only ever carries forward
// from a document this package previously wrote.
type Price struct {
	List     PriceTable  `json:"list"`
	Contract *PriceTable `json:"contract"`
}

// ModelEntry is one model's specs/pricing row.
type ModelEntry struct {
	// DisplayName is the model's name as it appears on the vendor's pages.
	DisplayName string `json:"display_name"`
	// IDConfirmed is true when ID came from the models-overview page's own
	// "Claude API ID" row, false when it was derived from DisplayName because
	// no overview entry named this model (typically a retired model still
	// listed on the pricing page).
	IDConfirmed bool `json:"id_confirmed"`
	// MinCacheablePrefix is the smallest cacheable prompt length, in tokens.
	MinCacheablePrefix *int  `json:"min_cacheable_prefix"`
	Price              Price `json:"price"`
	// Missing names every field on this entry this package could not read.
	Missing []string `json:"missing"`
}

// Source records the vendor pages a document was built from.
type Source struct {
	PricingURL  string `json:"pricing_url"`
	OverviewURL string `json:"overview_url"`
	CachingURL  string `json:"caching_url"`
	BatchURL    string `json:"batch_url"`
}

// Document is one fetch's complete specs/pricing snapshot, keyed by resolved
// model ID.
type Document struct {
	AsOf   time.Time `json:"as_of"`
	Source Source    `json:"source"`
	// BatchDiscount is the Batches API's API-wide discount off list price
	// (e.g. 0.5 for 50% off), not a per-model figure.
	BatchDiscount *float64              `json:"batch_discount"`
	Model         map[string]ModelEntry `json:"model"`
	// Missing names every document-wide field this package could not read.
	Missing []string `json:"missing"`
}

// newDocument builds an empty document with its map and slice fields ready to
// populate, so a document a fetch has not yet touched never serializes a null
// where the schema requires an array or object.
func newDocument() *Document {
	return &Document{
		Model:   map[string]ModelEntry{},
		Missing: []string{},
	}
}

// addMissing appends name to Missing if not already present.
func addMissing(missing []string, name string) []string {
	for _, m := range missing {
		if m == name {
			return missing
		}
	}
	return append(missing, name)
}
