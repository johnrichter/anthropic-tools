package specs

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// fixtureServer serves the four curled Anthropic pages this package parses,
// so Fetch can be exercised end-to-end against real page structure without
// reaching the network.
func fixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	serve := func(pattern, file string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("read fixture %s: %v", file, err)
			}
			_, _ = w.Write(raw)
		})
	}
	serve("/pricing", "testdata/pricing.html")
	serve("/overview", "testdata/overview.html")
	serve("/caching", "testdata/caching.html")
	serve("/batch", "testdata/batch.html")
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestFetch_DualRateAndBatchDiscount(t *testing.T) {
	srv := fixtureServer(t)
	f := NewFetcher(30_000_000_000) // 30s
	doc, err := f.Fetch(t.Context(), Options{
		PricingURL:  srv.URL + "/pricing",
		OverviewURL: srv.URL + "/overview",
		CachingURL:  srv.URL + "/caching",
		BatchURL:    srv.URL + "/batch",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(doc.Model) == 0 {
		t.Fatal("Fetch returned no models")
	}

	var sawDualRate bool
	for id, entry := range doc.Model {
		if entry.Price.List.CacheWrite5m != nil && entry.Price.List.CacheWrite1h != nil {
			sawDualRate = true
		}
		if entry.Price.Contract != nil {
			t.Errorf("model %s: a fresh fetch must never populate Contract, got %+v", id, entry.Price.Contract)
		}
	}
	if !sawDualRate {
		t.Error("no model carried both cache_write_5m and cache_write_1h -- dual-rate window not parsed")
	}

	if doc.BatchDiscount == nil {
		t.Error("batch_discount not parsed from batch-processing fixture")
	}

	diags, err := ValidateDocument(doc)
	if err != nil {
		t.Fatalf("ValidateDocument: %v", err)
	}
	if len(diags) != 0 {
		t.Errorf("fetched document failed schema validation: %+v", diags)
	}
}
