package news

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/johnrichter/claude-shared-tooling/go/webfetch"
)

func TestExtract_OneURLFailureDoesNotStopOthers(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/good", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head><title>Good</title></head><body></body></html>`))
	})
	mux.HandleFunc("/bad", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	f := webfetch.NewFetcher(5 * time.Second)
	results := Extract(t.Context(), f, []string{srv.URL + "/bad", srv.URL + "/good"})

	if len(results) != 2 {
		t.Fatalf("want 2 results (one per url, independent of failure), got %d", len(results))
	}
	if results[0].Error == "" {
		t.Errorf("bad url: want a non-empty Error, got none: %+v", results[0])
	}
	if results[1].Error != "" {
		t.Errorf("good url: want no Error, got %q", results[1].Error)
	}
	if results[1].Meta.Title != "Good" {
		t.Errorf("good url: want Title verbatim %q, got %q", "Good", results[1].Meta.Title)
	}
}

func TestExtract_EmptyURLList_ReturnsEmptyNotNilSlice(t *testing.T) {
	f := webfetch.NewFetcher(5 * time.Second)
	results := Extract(t.Context(), f, nil)
	if results == nil {
		t.Fatal("Extract(nil urls) must return an empty slice, not nil -- a caller marshals this straight to JSON")
	}
	if len(results) != 0 {
		t.Fatalf("want 0 results, got %d", len(results))
	}
}
