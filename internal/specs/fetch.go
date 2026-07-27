package specs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/net/html"
)

// maxPageBytes bounds one page fetch: generous for a docs page, bounded
// against a runaway or malicious response.
const maxPageBytes = 10 << 20

// ErrPricingTableNotFound means the pricing page loaded but no table on it
// matched the shape this package parses -- most likely the vendor changed
// the page's structure.
var ErrPricingTableNotFound = errors.New("specs: pricing page has no recognizable pricing table; its structure may have changed")

// HTTPStatusError means a vendor page fetch reached the server but got back
// a status other than 200.
type HTTPStatusError struct {
	URL        string
	StatusCode int
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("%s: unexpected status %d", e.URL, e.StatusCode)
}

// Fetcher retrieves Anthropic's specs/pricing pages and assembles a Document.
type Fetcher struct {
	client *http.Client
	now    func() time.Time
}

// NewFetcher builds a Fetcher bounded by timeout on each page request.
func NewFetcher(timeout time.Duration) *Fetcher {
	return &Fetcher{client: &http.Client{Timeout: timeout}, now: time.Now}
}

// Options names the four vendor pages a fetch reads.
type Options struct {
	PricingURL  string
	OverviewURL string
	CachingURL  string
	BatchURL    string
}

// Fetch retrieves all four pages and returns the specs/pricing document they
// describe, with AsOf set to the current time. Every model row's price
// carries only the list rate this fetch observed -- Contract is always nil
// here; a caller preserves any prior negotiated rate by merging (see Merge).
func (f *Fetcher) Fetch(ctx context.Context, opts Options) (*Document, error) {
	pricingPage, err := f.get(ctx, opts.PricingURL)
	if err != nil {
		return nil, fmt.Errorf("specs: fetch pricing page: %w", err)
	}
	overviewPage, err := f.get(ctx, opts.OverviewURL)
	if err != nil {
		return nil, fmt.Errorf("specs: fetch models overview page: %w", err)
	}
	cachingPage, err := f.get(ctx, opts.CachingURL)
	if err != nil {
		return nil, fmt.Errorf("specs: fetch prompt-caching page: %w", err)
	}
	batchPage, err := f.get(ctx, opts.BatchURL)
	if err != nil {
		return nil, fmt.Errorf("specs: fetch batch-processing page: %w", err)
	}

	rows := parsePricingTables(pricingPage)
	if len(rows) == 0 {
		return nil, ErrPricingTableNotFound
	}

	doc := newDocument()
	doc.AsOf = f.now().UTC()
	doc.Source = Source{
		PricingURL:  opts.PricingURL,
		OverviewURL: opts.OverviewURL,
		CachingURL:  opts.CachingURL,
		BatchURL:    opts.BatchURL,
	}

	confirmedIDs := parseConfirmedIDs(overviewPage)
	minPrefixes := parseMinCacheablePrefixes(cachingPage)

	collided := map[string]bool{}
	for _, row := range rows {
		id, confirmed := resolveModelID(row.displayName, confirmedIDs)
		if collided[id] {
			continue
		}
		if existing, dup := doc.Model[id]; dup && existing.DisplayName != row.displayName {
			// Two differently-named rows resolved to the same id: recording
			// either would misattribute its price to the wrong model, so
			// this fetch keeps neither guess and flags the collision. Both the
			// already-recorded row and every later colliding one are dropped.
			delete(doc.Model, id)
			collided[id] = true
			doc.Missing = addMissing(doc.Missing, "model_id_collision."+id)
			continue
		}
		entry := ModelEntry{
			DisplayName: row.displayName,
			IDConfirmed: confirmed,
			Price:       Price{List: row.table},
			Missing:     append([]string{}, row.missing...),
		}
		if prefix, ok := minPrefixes[row.displayName]; ok {
			p := prefix
			entry.MinCacheablePrefix = &p
		} else {
			entry.Missing = addMissing(entry.Missing, "min_cacheable_prefix")
		}
		doc.Model[id] = entry
	}

	if discount, ok := parseBatchDiscount(batchPage); ok {
		doc.BatchDiscount = &discount
	} else {
		doc.Missing = addMissing(doc.Missing, "batch_discount")
	}

	return doc, nil
}

// get retrieves url and parses it as HTML.
func (f *Fetcher) get(ctx context.Context, url string) (*html.Node, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &HTTPStatusError{URL: url, StatusCode: resp.StatusCode}
	}
	node, err := html.Parse(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: parse html: %w", url, err)
	}
	return node, nil
}
