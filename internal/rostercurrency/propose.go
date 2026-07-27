package rostercurrency

import (
	"fmt"

	"github.com/johnrichter/anthropic-tools/internal/specs"
)

// ProposedRow is one PROPOSED roster row candidate: the row exactly as it would be written into
// model-roster.json's "models" object, keyed by ID, plus the names of every field in it this
// check could not source and so left at its schema-legal "not sourced" value.
type ProposedRow struct {
	ID            string
	Row           map[string]any
	Unestablished []string
}

// govModelNotes is the review note every proposed row carries, spelling out which fields a human
// still has to fill in and why the ones defaulted here are defaults rather than vendor facts.
const govModelNotes = "PROPOSED by roster-currency, pending human review before this lands in " +
	"model-roster.json. selectable defaults to new-work and effort_exempt to false as the " +
	"neutral starting policy for a brand-new model; cross_family_rank is left null because no " +
	"published cross-family ordering citation exists yet for a model this check has just " +
	"discovered. Re-check every field named in this row's unestablished list against the vendor " +
	"pages before committing."

// Propose builds id's proposed roster row from entry (its specs/pricing discovery record),
// batchDiscount (the document-wide Batches API discount), and releaseDate (the vendor's dated
// full ID, when this discovery observed one). Every field this call cannot source from those
// inputs is written as its schema-legal "not sourced" value -- null where the schema allows it,
// an empty list or a documented neutral default where it does not -- and named in the returned
// Unestablished list; none is ever guessed at a plausible-looking value.
func Propose(id string, entry specs.ModelEntry, batchDiscount *float64, releaseDate *string) (ProposedRow, error) {
	family, generation, ok := parseID(id)
	if !ok {
		return ProposedRow{}, fmt.Errorf("rostercurrency: %q is not a well-formed pinned model id", id)
	}
	generationOut := make([]any, len(generation))
	for i, g := range generation {
		generationOut[i] = g
	}

	unestablished := []string{"context_window", "max_output_tokens", "knowledge_cutoff", "cross_family_rank", "effort_available", "effort_exempt", "selectable", "price.contract"}
	row := map[string]any{
		"family":            family,
		"generation":        generationOut,
		"context_window":    nil,
		"max_output_tokens": nil,
		"knowledge_cutoff":  nil,
		"lifecycle":         "active",
		"deprecation_date":  nil,
		"selectable":        "new-work",
		"cross_family_rank": nil,
		"effort_available":  []any{},
		"effort_exempt":     false,
		"notes":             govModelNotes,
	}

	if releaseDate != nil {
		row["release_date"] = *releaseDate
	} else {
		row["release_date"] = nil
		unestablished = append(unestablished, "release_date")
	}

	if entry.MinCacheablePrefix != nil {
		row["min_cacheable_prefix"] = *entry.MinCacheablePrefix
	} else {
		row["min_cacheable_prefix"] = nil
		unestablished = append(unestablished, "min_cacheable_prefix")
	}

	if batchDiscount != nil {
		row["batch_discount"] = *batchDiscount
	} else {
		row["batch_discount"] = nil
		unestablished = append(unestablished, "batch_discount")
	}

	price := map[string]any{"contract": nil}
	if list, complete := priceTableRow(entry.Price.List); complete {
		price["list"] = list
	} else {
		price["list"] = nil
		unestablished = append(unestablished, "price.list")
	}
	row["price"] = price

	return ProposedRow{ID: id, Row: row, Unestablished: unestablished}, nil
}

// priceTableRow renders pt as the roster schema's priceTable shape. The roster requires all five
// rates together -- a partial table cannot be costed -- so an incompletely-sourced fetch (any
// rate missing) reports complete=false rather than publishing a partial table.
func priceTableRow(pt specs.PriceTable) (row map[string]any, complete bool) {
	if pt.Input == nil || pt.Output == nil || pt.CacheWrite5m == nil || pt.CacheWrite1h == nil || pt.CacheRead == nil {
		return nil, false
	}
	return map[string]any{
		"input":          *pt.Input,
		"output":         *pt.Output,
		"cache_write_5m": *pt.CacheWrite5m,
		"cache_write_1h": *pt.CacheWrite1h,
		"cache_read":     *pt.CacheRead,
	}, true
}
