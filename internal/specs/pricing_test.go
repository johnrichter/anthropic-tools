package specs

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// TestParsePricingTables_UnparseableCellIsBlankAndFlagged is the never-
// fabricate contract at the pricing-table level: a cell this package cannot
// read as a rate (e.g. a "Contact us" cell some legacy row uses) comes back
// nil, with its field name recorded rather than a guessed number.
func TestParsePricingTables_UnparseableCellIsBlankAndFlagged(t *testing.T) {
	const fixture = `<table>
<tr><th>Model</th><th>Base Input Tokens</th><th>Output Tokens</th></tr>
<tr><td>Claude Test</td><td>Contact us</td><td>$15 / MTok</td></tr>
</table>`
	root, err := html.Parse(strings.NewReader(fixture))
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	rows := parsePricingTables(root)
	if len(rows) != 1 {
		t.Fatalf("want 1 row, got %d", len(rows))
	}
	row := rows[0]

	if row.table.Input != nil {
		t.Errorf("unparseable input cell must stay nil, got %v", *row.table.Input)
	}
	if row.table.Output == nil || *row.table.Output != 15 {
		t.Errorf("parseable output cell must still be read, got %v", row.table.Output)
	}
	want := "price.list.input"
	var found bool
	for _, m := range row.missing {
		if m == want {
			found = true
		}
	}
	if !found {
		t.Errorf("missing list %v does not flag %q", row.missing, want)
	}
}

func TestParsePricingTables_RealFixtureHasDualCacheRates(t *testing.T) {
	root := mustParseFixture(t, "testdata/pricing.html")
	rows := parsePricingTables(root)
	if len(rows) == 0 {
		t.Fatal("no pricing rows parsed from real fixture")
	}
	var sawBoth bool
	for _, row := range rows {
		if row.table.CacheWrite5m != nil && row.table.CacheWrite1h != nil {
			sawBoth = true
			break
		}
	}
	if !sawBoth {
		t.Error("no row carried both 5m and 1h cache-write rates")
	}
}

func mustParseFixture(t *testing.T, path string) *html.Node {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	root, err := html.Parse(f)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return root
}
