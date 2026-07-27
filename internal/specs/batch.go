package specs

import (
	"regexp"
	"strconv"

	"golang.org/x/net/html"
)

// batchDiscount matches the two phrasings the batch-processing page has used
// for its API-wide discount: "charged at X% of the standard API price(s)"
// (X is what you pay) and "X% discount on all usage" (X is the saving).
var (
	batchChargedAt  = regexp.MustCompile(`(?i)charged at\s+([0-9]+(?:\.[0-9]+)?)%\s+of\s+the\s+standard`)
	batchDiscountOf = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)%\s+discount\s+on\s+all\s+usage`)
)

// parseBatchDiscount reads the batch-processing page's prose for the
// Batches API's API-wide list-price discount, expressed as a fraction
// (0.5 for 50%). Returns false when no known phrasing matched.
func parseBatchDiscount(root *html.Node) (float64, bool) {
	for _, p := range findParagraphs(root) {
		if m := batchChargedAt.FindStringSubmatch(p); m != nil {
			if pct, err := strconv.ParseFloat(m[1], 64); err == nil {
				return 1 - pct/100, true
			}
		}
		if m := batchDiscountOf.FindStringSubmatch(p); m != nil {
			if pct, err := strconv.ParseFloat(m[1], 64); err == nil {
				return pct / 100, true
			}
		}
	}
	return 0, false
}
