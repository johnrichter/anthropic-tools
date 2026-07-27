package rostercurrency

import (
	"regexp"
	"strconv"
	"strings"
)

// modelIDPattern matches model-roster.schema.json's $defs/modelId: a family segment then one or
// more numeric generation segments (claude-opus-5, claude-sonnet-4-6).
var modelIDPattern = regexp.MustCompile(`^claude-([a-z][a-z0-9]*)((?:-[0-9]{1,3})+)$`)

// windowSelectorSuffix is the roster contract's one documented context-window opt-in marker on a
// full model ID (claude-sonnet-5[1m]).
const windowSelectorSuffix = "[1m]"

// snapshotSuffix matches a vendor dated full ID's trailing "-YYYYMMDD" (claude-haiku-4-5-20251001).
var snapshotSuffix = regexp.MustCompile(`-([0-9]{4})([0-9]{2})([0-9]{2})$`)

// normalizeID reduces a vendor-listed model ID to the bare pinned form the roster keys its rows
// by: strip a trailing [1m] window selector, then a trailing -YYYYMMDD snapshot date. Per the
// roster contract, neither marker ever appears in a row key.
func normalizeID(id string) string {
	id = strings.TrimSuffix(id, windowSelectorSuffix)
	return snapshotSuffix.ReplaceAllString(id, "")
}

// snapshotDate extracts a YYYY-MM-DD release date from id's trailing -YYYYMMDD snapshot suffix,
// the vendor's own dated full ID -- the one way this check sources release_date, since
// internal/specs' discovery feed carries no separate release-date field. ok is false when id
// carries no such suffix.
func snapshotDate(id string) (date string, ok bool) {
	m := snapshotSuffix.FindStringSubmatch(strings.TrimSuffix(id, windowSelectorSuffix))
	if m == nil {
		return "", false
	}
	return m[1] + "-" + m[2] + "-" + m[3], true
}

// parseID splits a normalized model ID into the family and generation the roster schema requires
// a row's own family/generation fields to agree with. ok is false when id is not shaped like the
// schema's modelId pattern -- this check never proposes a row keyed by an id it cannot parse.
func parseID(id string) (family string, generation []int, ok bool) {
	m := modelIDPattern.FindStringSubmatch(id)
	if m == nil {
		return "", nil, false
	}
	parts := strings.Split(strings.TrimPrefix(m[2], "-"), "-")
	generation = make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return "", nil, false
		}
		generation[i] = n
	}
	return m[1], generation, true
}
