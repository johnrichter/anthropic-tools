package watcher

import (
	"fmt"
	"path/filepath"
	"sort"
)

// discoverMainTranscripts returns every main-session transcript under root,
// sorted for a stable scan order. Claude Code's own layout is exactly two
// levels deep here -- <root>/<scope>/<sessionID>.jsonl -- so a session's
// subagent transcripts (nested a level or more below that, per
// transcript.ClaudeCodeJSONL.DiscoverSubagentTranscripts) are never matched
// by this glob and never double-counted as a main session of their own.
func discoverMainTranscripts(root string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("watcher: scan transcripts root %s: %w", root, err)
	}
	sort.Strings(matches)
	return matches, nil
}
