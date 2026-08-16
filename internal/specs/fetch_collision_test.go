package specs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// collisionPricingHTML has three differently-named rows that all slugify to
// "claude-x" (the overview page below confirms none of them, forcing the
// slug fallback), plus one unambiguous row that must survive untouched.
const collisionPricingHTML = `<html><body>
<table><tr><th>Model</th><th>Base Input Tokens</th><th>Output Tokens</th></tr>
<tr><td>Claude X</td><td>$1 / MTok</td><td>$5 / MTok</td></tr>
<tr><td>Claude X (beta)</td><td>$2 / MTok</td><td>$6 / MTok</td></tr>
<tr><td>Claude X (legacy)</td><td>$3 / MTok</td><td>$7 / MTok</td></tr>
<tr><td>Claude Solo</td><td>$4 / MTok</td><td>$8 / MTok</td></tr>
</table>
</body></html>`

const emptyPageHTML = `<html><body></body></html>`

// collisionFixtureServer serves collisionPricingHTML for pricing and empty
// (no confirmed IDs, no cache prefixes, no batch discount) pages otherwise.
func collisionFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/pricing", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(collisionPricingHTML))
	})
	mux.HandleFunc("/overview", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(emptyPageHTML))
	})
	mux.HandleFunc("/caching", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(emptyPageHTML))
	})
	mux.HandleFunc("/batch", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(emptyPageHTML))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// TestFetch_ThreeWayModelIDCollisionDropsAllAndFlagsOnce exercises the case
// the quality-reviewer fix targeted: 3+ differently-named rows resolving to
// the same unconfirmed slug. None of the colliding rows may end up recorded
// under any display name (misattributing a price to the wrong model is worse
// than dropping it), the collision must be flagged exactly once, and an
// unrelated row must be unaffected.
func TestFetch_ThreeWayModelIDCollisionDropsAllAndFlagsOnce(t *testing.T) {
	srv := collisionFixtureServer(t)
	f := NewFetcher(30_000_000_000)
	doc, err := f.Fetch(t.Context(), Options{
		PricingURL:  srv.URL + "/pricing",
		OverviewURL: srv.URL + "/overview",
		CachingURL:  srv.URL + "/caching",
		BatchURL:    srv.URL + "/batch",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	if _, ok := doc.Model["claude-x"]; ok {
		t.Errorf("colliding id claude-x must not appear in doc.Model, got %+v", doc.Model["claude-x"])
	}
	for id, entry := range doc.Model {
		if strings.HasPrefix(entry.DisplayName, "Claude X") {
			t.Errorf("a colliding row survived under id %q: %+v -- price would be misattributed", id, entry)
		}
	}

	solo, ok := doc.Model["claude-solo"]
	if !ok {
		t.Fatal("unrelated row 'Claude Solo' must be recorded unaffected by the collision")
	}
	if solo.Price.List.Input == nil || *solo.Price.List.Input != 4 {
		t.Errorf("Claude Solo price corrupted: got %+v", solo.Price.List)
	}

	var flagCount int
	for _, m := range doc.Missing {
		if m == "model_id_collision.claude-x" {
			flagCount++
		}
	}
	if flagCount != 1 {
		t.Errorf("expected exactly one model_id_collision.claude-x flag for a 3-way collision, got %d in %v", flagCount, doc.Missing)
	}
}
