package specs

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// pricingColumns maps a pricing table's header text to the PriceTable field
// it fills. Every current and legacy pricing table on the page shares this
// header shape.
var pricingColumns = map[string]string{
	"Base Input Tokens":      "input",
	"5m Cache Writes":        "cache_write_5m",
	"1h Cache Writes":        "cache_write_1h",
	"Cache Hits & Refreshes": "cache_read",
	"Output Tokens":          "output",
}

// rateCell matches a "$12.50 / MTok" style cell, capturing the numeric rate.
var rateCell = regexp.MustCompile(`\$\s*([0-9]+(?:\.[0-9]+)?)\s*/\s*MTok`)

// pricingRow is one model's list rates as scraped, keyed by its display name
// -- the pricing page carries no model ID.
type pricingRow struct {
	displayName string
	table       PriceTable
	missing     []string
}

// parsePricingTables finds every pricing table on the page (current and
// legacy models both use the same header shape) and returns one row per
// model, in document order.
func parsePricingTables(root *html.Node) []pricingRow {
	var out []pricingRow
	for _, t := range extractTables(root) {
		if len(t) == 0 {
			continue
		}
		cols := matchPricingHeader(t[0])
		if cols == nil {
			continue
		}
		for _, row := range t[1:] {
			if len(row) == 0 {
				continue
			}
			out = append(out, parsePricingRow(row, cols))
		}
	}
	return out
}

// matchPricingHeader returns, for each column index beyond the model name,
// the PriceTable field it fills -- or nil if header is not a pricing table's.
func matchPricingHeader(header []string) []string {
	if len(header) == 0 || !strings.EqualFold(strings.TrimSpace(header[0]), "Model") {
		return nil
	}
	cols := make([]string, len(header))
	found := 0
	for i, h := range header[1:] {
		if field, ok := pricingColumns[strings.TrimSpace(h)]; ok {
			cols[i+1] = field
			found++
		}
	}
	if found == 0 {
		return nil
	}
	return cols
}

func parsePricingRow(row []string, cols []string) pricingRow {
	pr := pricingRow{displayName: row[0]}
	for i := 1; i < len(row) && i < len(cols); i++ {
		field := cols[i]
		if field == "" {
			continue
		}
		val, ok := parseRate(row[i])
		if !ok {
			pr.missing = addMissing(pr.missing, "price.list."+field)
			continue
		}
		switch field {
		case "input":
			pr.table.Input = &val
		case "output":
			pr.table.Output = &val
		case "cache_write_5m":
			pr.table.CacheWrite5m = &val
		case "cache_write_1h":
			pr.table.CacheWrite1h = &val
		case "cache_read":
			pr.table.CacheRead = &val
		}
	}
	return pr
}

// parseRate reads a "$X / MTok" cell. A cell in any other shape (e.g. "Free",
// "Contact us") is reported as unparsed rather than guessed.
func parseRate(cell string) (float64, bool) {
	m := rateCell.FindStringSubmatch(cell)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
