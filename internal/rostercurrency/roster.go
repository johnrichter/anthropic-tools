package rostercurrency

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// RosterPathInRepo is model-roster.json's fixed location inside an ai-shared-lib checkout.
const RosterPathInRepo = "schemas/model-roster/model-roster.json"

// SupportedRosterSchemaVersion is the model-roster schema MAJOR this check was built against. A
// pinned roster declaring a newer version is refused rather than read with semantics this check
// has never seen -- the same forward-refusal every roster consumer applies.
const SupportedRosterSchemaVersion = 1

// pinnedRosterDocument is the minimal slice of model-roster.json's shape this check reads: just
// enough to know which row keys exist and whether the schema version is one it understands.
type pinnedRosterDocument struct {
	SchemaVersion int                        `json:"_schema_version"`
	Models        map[string]json.RawMessage `json:"models"`
}

// PinnedRosterIDs reads model-roster.json as committed at ref inside the ai-shared-lib checkout
// at repoPath, and returns the set of model IDs it declares as roster rows.
//
// ref must resolve to an exact commit or tag in repoPath. A ref git cannot resolve, a checkout
// missing the roster file at that ref, malformed JSON, or a roster declaring a schema version
// newer than SupportedRosterSchemaVersion all fail loud with a descriptive error -- none of them
// fall back to the working tree, an empty roster, or a silent pass.
func PinnedRosterIDs(ctx context.Context, repoPath, ref string) (map[string]bool, error) {
	spec := ref + ":" + RosterPathInRepo
	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "show", spec)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("rostercurrency: roster ref %q is unresolvable in %s (%s): %s", ref, repoPath, RosterPathInRepo, detail)
	}

	var doc pinnedRosterDocument
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("rostercurrency: parse roster at %s: %w", spec, err)
	}
	if doc.SchemaVersion > SupportedRosterSchemaVersion {
		return nil, fmt.Errorf("rostercurrency: roster at %s declares _schema_version %d, newer than the %d this check understands", spec, doc.SchemaVersion, SupportedRosterSchemaVersion)
	}
	if len(doc.Models) == 0 {
		return nil, fmt.Errorf("rostercurrency: roster at %s has no models", spec)
	}

	ids := make(map[string]bool, len(doc.Models))
	for id := range doc.Models {
		ids[id] = true
	}
	return ids, nil
}
