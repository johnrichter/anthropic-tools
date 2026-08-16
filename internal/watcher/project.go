package watcher

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// maxProjectScanLines bounds how far resolveProject reads looking for a
// cwd -- real Claude Code transcripts carry it on effectively every line,
// so this is a generous ceiling against a pathological file, not a tuned
// sample size.
const maxProjectScanLines = 200

// ccCwdLine is the slice of a Claude Code transcript line transcript.Turn
// does not carry: the working directory the session ran from. Attribution
// stays this package's own concern, the same way cost's toolnames.go reads
// tool_use blocks Turn omits.
type ccCwdLine struct {
	Cwd string `json:"cwd"`
}

// resolveProject labels which project mainPath's session belongs to.
// It prefers the session's own recorded working directory (read directly
// off the raw transcript, since transcript.Turn does not carry it) as the
// most specific, human-legible label; a transcript whose first lines carry
// no cwd at all (or fail to parse as JSON) falls back to its scope
// directory -- the same slug transcript.ClaudeCodeJSONL.ResolvePath keys a
// session under -- which is always derivable from the path alone. Either
// way TranscriptMeta.Project is never left empty.
func resolveProject(mainPath string) (string, error) {
	f, err := os.Open(mainPath)
	if err != nil {
		return "", fmt.Errorf("watcher: open %s: %w", mainPath, err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for lines := 0; sc.Scan() && lines < maxProjectScanLines; lines++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var l ccCwdLine
		if err := json.Unmarshal(line, &l); err != nil {
			continue
		}
		if l.Cwd != "" {
			return l.Cwd, nil
		}
	}
	// sc.Err() is deliberately ignored past this point: a scan error still
	// leaves the always-available slug fallback below, and a transcript
	// this package cannot even scan cleanly will surface again as a full
	// ingest failure once transcript.Turns opens it in turn.
	return filepath.Base(filepath.Dir(mainPath)), nil
}
