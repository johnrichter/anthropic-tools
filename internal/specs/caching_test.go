package specs

import "testing"

func TestParseMinCacheablePrefixes_RealFixture(t *testing.T) {
	root := mustParseFixture(t, "testdata/caching.html")
	prefixes := parseMinCacheablePrefixes(root)
	if len(prefixes) == 0 {
		t.Fatal("no minimum cacheable prefixes parsed from real caching fixture")
	}
}

func TestSplitModelList_ParentheticalDoesNotBreakList(t *testing.T) {
	const s = "Claude Opus 4 (retired, except on Bedrock and Google Cloud), and Claude Sonnet 4 (retired, except on Bedrock and Google Cloud)"

	got := splitModelList(s)

	want := []string{"Claude Opus 4", "Claude Sonnet 4"}
	if len(got) != len(want) {
		t.Fatalf("want %d items, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d: want %q, got %q", i, want[i], got[i])
		}
	}
}

func TestSplitModelList_TwoItemsNoOxfordComma(t *testing.T) {
	got := splitModelList("Claude Opus 4 and Claude Sonnet 4")
	want := []string{"Claude Opus 4", "Claude Sonnet 4"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("want %v, got %v", want, got)
	}
}
