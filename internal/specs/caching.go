package specs

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// minCacheableItem matches a "minimum cacheable prompt length" list item:
// a token count followed by the models it applies to, e.g.
// "1,024 tokens for Claude Opus 4.8, Claude Sonnet 5, and Claude Opus 4".
var minCacheableItem = regexp.MustCompile(`^([0-9][0-9,]*)\s*tokens?\s+for\s+(.+)$`)

// parseMinCacheablePrefixes reads the prompt-caching page's per-model minimum
// cacheable prompt length list and returns display name -> token count. A
// list item this package cannot parse contributes nothing rather than a
// guess; the caller's per-model Missing list is what surfaces the gap.
func parseMinCacheablePrefixes(root *html.Node) map[string]int {
	out := map[string]int{}
	for _, item := range findListItems(root) {
		m := minCacheableItem.FindStringSubmatch(item)
		if m == nil {
			continue
		}
		tokens, err := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
		if err != nil {
			continue
		}
		for _, name := range splitModelList(m[2]) {
			out[name] = tokens
		}
	}
	return out
}

// splitModelList splits a prose list of model names ("A, B, and C", or
// "A and B") on its top-level commas and " and ", ignoring separators inside
// a parenthetical annotation such as "(retired, except on Bedrock)" so that
// annotation is never mistaken for a list boundary. Each item has a trailing
// parenthetical stripped and is trimmed of leading conjunctions.
func splitModelList(s string) []string {
	var items []string
	depth := 0
	start := 0
	flush := func(end int) {
		item := strings.TrimSpace(s[start:end])
		item = strings.TrimPrefix(item, "and ")
		item = trailingParen.ReplaceAllString(item, "")
		item = strings.TrimSpace(item)
		if item != "" {
			items = append(items, item)
		}
	}
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				flush(i)
				start = i + 1
			}
		}
	}
	flush(len(s))
	// A two-item list with no comma ("A and B") reaches here as one item
	// still joined by " and " at depth 0; split it once more.
	if len(items) == 1 {
		if before, after, ok := splitTopLevelAnd(items[0]); ok {
			return []string{before, after}
		}
	}
	return items
}

// splitTopLevelAnd splits s on its first " and " that sits outside any
// parenthetical.
func splitTopLevelAnd(s string) (before, after string, ok bool) {
	depth := 0
	for i := 0; i+5 <= len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		if depth == 0 && s[i:i+5] == " and " {
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+5:]), true
		}
	}
	return "", "", false
}
