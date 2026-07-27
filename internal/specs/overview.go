package specs

import (
	"strings"

	"golang.org/x/net/html"
)

// apiIDRowLabel is the models-overview comparison table's row naming each
// column's canonical API model ID.
const apiIDRowLabel = "Claude API ID"

// parseConfirmedIDs reads every models-overview comparison table (current and
// legacy models each have their own) and returns the display name -> API ID
// mapping from each table's "Claude API ID" row.
func parseConfirmedIDs(root *html.Node) map[string]string {
	ids := map[string]string{}
	for _, t := range extractTables(root) {
		if len(t) == 0 || !isOverviewHeader(t[0]) {
			continue
		}
		names := t[0][1:]
		for _, row := range t[1:] {
			if len(row) == 0 || !strings.EqualFold(strings.TrimSpace(row[0]), apiIDRowLabel) {
				continue
			}
			for i, name := range names {
				if i+1 < len(row) && strings.TrimSpace(row[i+1]) != "" {
					ids[strings.TrimSpace(name)] = strings.TrimSpace(row[i+1])
				}
			}
		}
	}
	return ids
}

// isOverviewHeader reports whether header is a models-overview comparison
// table's transposed header row (feature name, then one column per model).
func isOverviewHeader(header []string) bool {
	return len(header) > 1 && strings.EqualFold(strings.TrimSpace(header[0]), "Feature")
}
