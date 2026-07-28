package validatebehavioral

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	pluginbehavioral "github.com/johnrichter/claude-shared-tooling/go/plugin-behavioral"
	"github.com/johnrichter/claude-shared-tooling/go/transcript"
)

// caseSpec is one case's on-disk declaration in a --cases file, mapped onto
// pluginbehavioral.Case through this command's two built-in classifier archetypes:
// pluginbehavioral.ToolInvoked for kind=probe, pluginbehavioral.FileExists + DispatchObserved for
// kind=agentic. A bespoke classifier beyond these two archetypes is out of this command's scope
// -- a caller needing one drives ai-shared-lib's plugin-behavioral package directly instead of
// this CLI.
type caseSpec struct {
	ID                          string `json:"id"`
	Kind                        string `json:"kind"`
	GuardsAgainstOverTriggering bool   `json:"guards_against_over_triggering"`

	// kind=probe
	Prompt         string   `json:"prompt,omitempty"`
	ForbiddenTerms []string `json:"forbidden_terms,omitempty"`
	WantToolName   string   `json:"want_tool_name,omitempty"`

	// kind=agentic
	MechanismFile    string `json:"mechanism_file,omitempty"`
	WantSubagentType string `json:"want_subagent_type,omitempty"`
	TranscriptsRoot  string `json:"transcripts_root,omitempty"`
	TranscriptsScope string `json:"transcripts_scope,omitempty"`
	SessionID        string `json:"session_id,omitempty"`
}

type caseFile struct {
	Cases []caseSpec `json:"cases"`
}

// loadCases reads path as a caseFile and converts every entry to a pluginbehavioral.Case. An
// agentic case's mechanism_file resolves relative to pluginDir when it is not already absolute --
// the same convention every other --plugin-dir-relative input in this CLI family follows.
func loadCases(path, pluginDir string) ([]pluginbehavioral.Case, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read cases file %q: %w", path, err)
	}
	var cf caseFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		return nil, fmt.Errorf("cases file %q is not well-formed JSON: %w", path, err)
	}

	cases := make([]pluginbehavioral.Case, 0, len(cf.Cases))
	for i, spec := range cf.Cases {
		c, err := spec.toCase(pluginDir)
		if err != nil {
			return nil, fmt.Errorf("cases file %q, entry [%d]: %w", path, i, err)
		}
		cases = append(cases, c)
	}
	return cases, nil
}

func (spec caseSpec) toCase(pluginDir string) (pluginbehavioral.Case, error) {
	if strings.TrimSpace(spec.ID) == "" {
		return pluginbehavioral.Case{}, fmt.Errorf("id is required")
	}

	base := pluginbehavioral.Case{
		ID:                          spec.ID,
		GuardsAgainstOverTriggering: spec.GuardsAgainstOverTriggering,
	}

	switch spec.Kind {
	case "probe":
		if strings.TrimSpace(spec.Prompt) == "" {
			return pluginbehavioral.Case{}, fmt.Errorf("case %q: prompt is required for kind=probe", spec.ID)
		}
		if strings.TrimSpace(spec.WantToolName) == "" {
			return pluginbehavioral.Case{}, fmt.Errorf("case %q: want_tool_name is required for kind=probe", spec.ID)
		}
		base.Kind = pluginbehavioral.KindProbe
		base.Prompt = spec.Prompt
		base.ForbiddenTerms = spec.ForbiddenTerms
		base.Classify = pluginbehavioral.ToolInvoked(spec.WantToolName)
		return base, nil

	case "agentic":
		if strings.TrimSpace(spec.MechanismFile) == "" {
			return pluginbehavioral.Case{}, fmt.Errorf("case %q: mechanism_file is required for kind=agentic", spec.ID)
		}
		if strings.TrimSpace(spec.WantSubagentType) == "" {
			return pluginbehavioral.Case{}, fmt.Errorf("case %q: want_subagent_type is required for kind=agentic", spec.ID)
		}
		if strings.TrimSpace(spec.SessionID) == "" {
			return pluginbehavioral.Case{}, fmt.Errorf("case %q: session_id is required for kind=agentic", spec.ID)
		}
		mechanismPath := spec.MechanismFile
		if !filepath.IsAbs(mechanismPath) {
			mechanismPath = filepath.Join(pluginDir, mechanismPath)
		}
		wantSubagentType := spec.WantSubagentType
		base.Kind = pluginbehavioral.KindAgentic
		base.Mechanism = pluginbehavioral.FileExists(mechanismPath)
		base.TranscriptSource = transcript.ClaudeCodeJSONL{}
		base.TranscriptsRoot = spec.TranscriptsRoot
		base.TranscriptsScope = spec.TranscriptsScope
		base.SessionID = spec.SessionID
		base.Observe = func(source transcript.TranscriptSource, root, scope, sessionID string) (pluginbehavioral.ClassifierResult, error) {
			return pluginbehavioral.DispatchObserved(source, root, scope, sessionID, wantSubagentType)
		}
		return base, nil

	default:
		return pluginbehavioral.Case{}, fmt.Errorf("case %q: kind %q must be \"probe\" or \"agentic\"", spec.ID, spec.Kind)
	}
}
