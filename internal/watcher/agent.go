package watcher

import (
	"path/filepath"
	"strings"
)

// agentPrefix and agentSuffix are the filename decoration
// transcript.ClaudeCodeJSONL.DiscoverSubagentTranscripts matches on
// (agent-*.jsonl) around the agent's own name.
const (
	agentPrefix = "agent-"
	agentSuffix = ".jsonl"
)

// agentName recovers the spawned agent's name from a discovered subagent
// transcript's filename -- the file's own naming convention is the only
// identity a subagent transcript carries, so this is the caller-supplied
// fact TranscriptMeta.Agent requires, never a guess from file content.
func agentName(subagentPath string) string {
	base := filepath.Base(subagentPath)
	base = strings.TrimSuffix(base, agentSuffix)
	base = strings.TrimPrefix(base, agentPrefix)
	return base
}
