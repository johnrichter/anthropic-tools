package specs

import (
	"regexp"
	"strings"
)

var (
	trailingParen = regexp.MustCompile(`\s*\([^()]*\)\s*$`)
	nonSlugRun    = regexp.MustCompile(`[^a-z0-9]+`)
)

// resolveModelID returns displayName's canonical API model ID: the
// overview-confirmed ID when known, or a deterministic slug of displayName
// when it names a model the overview comparison table does not list
// (typically one retired before this fetch's overview snapshot). confirmed
// reports which case applied, so a caller carries that provenance forward
// rather than treating every ID as equally certain.
func resolveModelID(displayName string, confirmedIDs map[string]string) (id string, confirmed bool) {
	if id, ok := confirmedIDs[displayName]; ok {
		return id, true
	}
	return slugify(displayName), false
}

// slugify derives a model-ID-shaped slug from a display name, dropping any
// trailing parenthetical annotation ("(limited availability)") first so it
// never leaks into the id.
func slugify(displayName string) string {
	name := trailingParen.ReplaceAllString(displayName, "")
	name = strings.ToLower(strings.TrimSpace(name))
	name = nonSlugRun.ReplaceAllString(name, "-")
	return strings.Trim(name, "-")
}
