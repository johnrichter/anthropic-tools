// Package watcher is the collector half of anthropic-tools' session
// cost-watcher: it discovers a machine's canonical Claude Code transcripts,
// drives ai-shared-lib's cost package to price and ledger every new turn,
// and records the per-turn dimensions that package's own schema does not
// carry (service tier, duration, time-correlated skill attribution) into a
// companion table in the same store file. It never queries the store back
// out -- reading it is the cost package's and any downstream consumer's
// job, not this one's.
//
// A session's transcripts are discovered, never guessed: the main log at
// <root>/<scope>/<sessionID>.jsonl and every subagents/agent-*.jsonl under
// it, exactly as transcript.ClaudeCodeJSONL resolves and discovers them.
// Attribution follows straight from that discovery -- which file a turn
// came from -- so it needs no marker transcript.Turn itself doesn't carry.
package watcher
