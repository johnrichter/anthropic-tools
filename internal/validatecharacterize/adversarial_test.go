package validatecharacterize

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/johnrichter/claude-shared-tooling/go/characterize"
	"github.com/johnrichter/claude-shared-tooling/go/clikit"
)

// fixturePluginFiles seeds a minimal, real Claude Code plugin under dir: one command file whose
// lines a fake probe's reply cites, so a citation this CLI resolves is a citation into an actual
// file, not a name it merely trusts.
func fixturePluginFiles(t *testing.T, dir string) {
	t.Helper()
	pluginJSON := `{"name":"fixture-plugin","version":"0.1.0","description":"CLI adversarial fixture -- not a real plugin."}`
	helloMD := "---\ndescription: Say a short greeting back to the user by name.\n---\n\n# /hello\n\nPrints a one-line greeting to the user who invoked it.\n"
	mustWrite(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), pluginJSON)
	mustWrite(t, filepath.Join(dir, "commands", "hello.md"), helloMD)
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// candidateReply is one probe reply: a real, resolvable surface (the /hello command, with a weak
// spot on the same file) plus a candidate surface whose citation names a file the fixture never
// ships (simulating an obscure claim this engine cannot verify) and one genuine
// could-not-determine gap straight from the model.
const candidateReply = `{
  "surfaces": [
    {
      "type": "command",
      "name": "hello",
      "trigger": "Invoked via the /hello slash command, per commands/hello.md's own description frontmatter.",
      "citation": {"path": "fixture-repo/fixture-plugin/commands/hello.md", "lines": [1, 3], "excerpt": "description: Say a short greeting back to the user by name."},
      "weak_spots": [
        {
          "description": "The greeting has no argument parsing, so it cannot actually address the user by name despite the description promising that.",
          "basis": "The command body (lines 5-7) prints a fixed one-line greeting with no placeholder or argument reference.",
          "citation": {"path": "fixture-repo/fixture-plugin/commands/hello.md", "lines": [5, 7]},
          "severity": "low"
        }
      ]
    },
    {
      "type": "mcp-server",
      "name": "obscure-server",
      "trigger": "Presumed to expose tools automatically once configured, per typical MCP server behavior.",
      "citation": {"path": "fixture-repo/fixture-plugin/mcp/obscure.json", "lines": [1, 5]}
    }
  ],
  "could_not_determine": [
    {
      "area": "statusline surface presence",
      "reason": "The fixture ships no statusline configuration file of any kind, so nothing can be characterized about a statusline surface either way.",
      "attempted_citation": {"path": "fixture-repo/fixture-plugin/.claude-plugin/plugin.json"}
    }
  ]
}`

// writeFakeClaude drops an executable script named "claude" into dir that ignores its arguments
// and always replies with the probe-result JSON this test built -- exactly what
// `claude -p --output-format json` would emit, without spending anything real or requiring a live
// binary.
func writeFakeClaude(t *testing.T, dir string, sessionID string, costUSD float64, isError bool, resultText string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake-claude fixture is a POSIX shell script")
	}
	reply := map[string]any{
		"session_id":     sessionID,
		"total_cost_usd": costUSD,
		"is_error":       isError,
		"result":         resultText,
	}
	raw, err := json.Marshal(reply)
	if err != nil {
		t.Fatalf("marshal fake claude reply: %v", err)
	}
	replyPath := filepath.Join(dir, "reply.json")
	mustWrite(t, replyPath, string(raw))

	script := "#!/bin/sh\ncat " + replyPath + "\n"
	scriptPath := filepath.Join(dir, "claude")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude script: %v", err)
	}
}

// runCLI executes validate-characterize's own command tree in-process with args, returning
// captured stdout and the ExecuteC error.
func runCLI(t *testing.T, args []string) (string, error) {
	t.Helper()
	cmd := newRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	_, err := cmd.ExecuteC()
	return out.String(), err
}

func decodeResult(t *testing.T, stdout string) clikit.Result {
	t.Helper()
	var r clikit.Result
	if err := json.Unmarshal([]byte(stdout), &r); err != nil {
		t.Fatalf("stdout did not decode as one clikit.Result: %v\nstdout: %s", err, stdout)
	}
	return r
}

// TestAdversarialHappyPath_CitesRealSurfaceFlagsObscureAsGap drives the full CLI surface end to
// end: a planted, real surface lands in the written manifest cited to its actual file; an
// obscure, unverifiable candidate surface is redirected into could_not_determine rather than
// fabricated; the written manifest validates against the embedded schema; the emitted record is a
// single, well-formed clikit success record.
func TestAdversarialHappyPath_CitesRealSurfaceFlagsObscureAsGap(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	fixturePluginFiles(t, pluginDir)

	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeClaude(t, binDir, "sess-cli-1", 0.02, false, candidateReply)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	out := filepath.Join(tmp, "manifest.json")
	stdout, err := runCLI(t, []string{
		"--plugin-dir", pluginDir,
		"--plugin-path", "fixture-repo/fixture-plugin",
		"--plugin-name", "fixture-plugin",
		"--model", "claude-sonnet-5",
		"--max-budget-usd", "1.00",
		"--out", out,
	})
	if err != nil {
		t.Fatalf("ExecuteC: %v\nstdout: %s", err, stdout)
	}

	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusSuccess || res.ExitCode != 0 {
		t.Fatalf("result = %+v, want success/0", res)
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read written manifest: %v", err)
	}
	var manifest characterize.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode written manifest: %v", err)
	}
	diags, err := manifest.Validate()
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(diags) != 0 {
		t.Errorf("written manifest failed its own schema: %v", diags)
	}

	if len(manifest.Surfaces) != 1 {
		t.Fatalf("Surfaces = %d, want 1 (the planted /hello command): %+v", len(manifest.Surfaces), manifest.Surfaces)
	}
	surface := manifest.Surfaces[0]
	if surface.Citation.Path != "fixture-repo/fixture-plugin/commands/hello.md" {
		t.Errorf("surface citation = %q, want the real hello.md path", surface.Citation.Path)
	}
	for _, s := range manifest.Surfaces {
		if s.Type == characterize.SurfaceMCPServer {
			t.Fatalf("the obscure mcp-server candidate was fabricated as a surface: %+v", s)
		}
	}
	var sawObscureGap bool
	for _, g := range manifest.CouldNotDetermine {
		if g.Area == "candidate surface: obscure-server" {
			sawObscureGap = true
		}
	}
	if !sawObscureGap {
		t.Errorf("could_not_determine = %+v, want the obscure candidate folded in as a gap", manifest.CouldNotDetermine)
	}
}

// TestAdversarialMissingRequiredFlags checks every required flag is enforced with a usage record
// before any probe runs -- no fake claude script is even placed on PATH.
func TestAdversarialMissingRequiredFlags(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	fixturePluginFiles(t, pluginDir)

	base := map[string]string{
		"--plugin-dir":     pluginDir,
		"--plugin-path":    "fixture-repo/fixture-plugin",
		"--plugin-name":    "fixture-plugin",
		"--model":          "claude-sonnet-5",
		"--max-budget-usd": "1.00",
	}
	for _, omit := range []string{"--plugin-dir", "--plugin-path", "--plugin-name", "--model", "--max-budget-usd"} {
		t.Run(omit, func(t *testing.T) {
			var args []string
			for k, v := range base {
				if k == omit {
					continue
				}
				args = append(args, k, v)
			}
			stdout, err := runCLI(t, args)
			if err == nil {
				t.Fatalf("ExecuteC succeeded with %s omitted, want a usage rejection\nstdout: %s", omit, stdout)
			}
			res := decodeResult(t, stdout)
			if res.Status != clikit.StatusUsage {
				t.Errorf("%s omitted: status = %q, want usage\nstdout: %s", omit, res.Status, stdout)
			}
		})
	}
}

// TestAdversarialZeroBudgetRejectedAsUsage checks --max-budget-usd<=0 is refused as a usage error
// -- a metered run must never be allowed to declare no ceiling.
func TestAdversarialZeroBudgetRejectedAsUsage(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	fixturePluginFiles(t, pluginDir)

	stdout, err := runCLI(t, []string{
		"--plugin-dir", pluginDir,
		"--plugin-path", "fixture-repo/fixture-plugin",
		"--plugin-name", "fixture-plugin",
		"--model", "claude-sonnet-5",
		"--max-budget-usd", "0",
	})
	if err == nil {
		t.Fatalf("ExecuteC succeeded with --max-budget-usd=0\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusUsage {
		t.Errorf("status = %q, want usage\nstdout: %s", res.Status, stdout)
	}
}

// TestAdversarialPluginDirUnresolvable checks a --plugin-dir that does not resolve to a real
// directory is rejected as precondition_unmet before any probe runs.
func TestAdversarialPluginDirUnresolvable(t *testing.T) {
	tmp := t.TempDir()
	stdout, err := runCLI(t, []string{
		"--plugin-dir", filepath.Join(tmp, "does-not-exist"),
		"--plugin-path", "fixture-repo/fixture-plugin",
		"--plugin-name", "fixture-plugin",
		"--model", "claude-sonnet-5",
		"--max-budget-usd", "1.00",
	})
	if err == nil {
		t.Fatalf("ExecuteC succeeded with an unresolvable --plugin-dir\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusPreconditionUnmet {
		t.Errorf("status = %q, want precondition_unmet\nstdout: %s", res.Status, stdout)
	}
}

// TestAdversarialBudgetCeilingExceeded_ManifestStillWritten checks the caveats path: a probe
// whose real spend exceeds --max-budget-usd still gets its manifest written to --out (the spend
// already happened), reported as a caveats record, never a bare failure that would let the spend
// vanish from the record.
func TestAdversarialBudgetCeilingExceeded_ManifestStillWritten(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	fixturePluginFiles(t, pluginDir)

	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeClaude(t, binDir, "sess-cli-2", 5.00, false, candidateReply)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	out := filepath.Join(tmp, "manifest.json")
	stdout, err := runCLI(t, []string{
		"--plugin-dir", pluginDir,
		"--plugin-path", "fixture-repo/fixture-plugin",
		"--plugin-name", "fixture-plugin",
		"--model", "claude-sonnet-5",
		"--max-budget-usd", "1.00",
		"--out", out,
	})
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusCaveats {
		t.Fatalf("status = %q, want caveats (over-budget)\nstdout: %s\nExecuteC err: %v", res.Status, stdout, err)
	}
	if err == nil {
		t.Errorf("ExecuteC err = nil, want the non-zero caveats exit surfaced as an error")
	}
	if _, statErr := os.Stat(out); statErr != nil {
		t.Errorf("manifest was not written to --out despite the caveats (already-spent) path: %v", statErr)
	}
}

// TestAdversarialProbeReportsIsError checks a probe that reports is_error itself is surfaced as a
// generic failure, never silently treated as a clean run with an empty manifest.
func TestAdversarialProbeReportsIsError(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	fixturePluginFiles(t, pluginDir)

	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeClaude(t, binDir, "sess-cli-3", 0.01, true, "")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	stdout, err := runCLI(t, []string{
		"--plugin-dir", pluginDir,
		"--plugin-path", "fixture-repo/fixture-plugin",
		"--plugin-name", "fixture-plugin",
		"--model", "claude-sonnet-5",
		"--max-budget-usd", "1.00",
		"--out", filepath.Join(tmp, "manifest.json"),
	})
	if err == nil {
		t.Fatalf("ExecuteC succeeded despite the probe reporting is_error\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status == clikit.StatusSuccess {
		t.Errorf("status = success, want a failure class for a probe that reported is_error\nstdout: %s", stdout)
	}
	if _, statErr := os.Stat(filepath.Join(tmp, "manifest.json")); statErr == nil {
		t.Errorf("a manifest was written despite the probe's own run failing")
	}
}

// TestAdversarialMalformedProbeReply checks a probe reply that is not the expected JSON shape at
// all is surfaced as a failure, not a silently empty or fabricated manifest.
func TestAdversarialMalformedProbeReply(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	fixturePluginFiles(t, pluginDir)

	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeClaude(t, binDir, "sess-cli-4", 0.01, false, "not json at all")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	stdout, err := runCLI(t, []string{
		"--plugin-dir", pluginDir,
		"--plugin-path", "fixture-repo/fixture-plugin",
		"--plugin-name", "fixture-plugin",
		"--model", "claude-sonnet-5",
		"--max-budget-usd", "1.00",
		"--out", filepath.Join(tmp, "manifest.json"),
	})
	if err == nil {
		t.Fatalf("ExecuteC succeeded despite a malformed (non-JSON) probe reply\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status == clikit.StatusSuccess {
		t.Errorf("status = success, want a failure class for a malformed probe reply\nstdout: %s", stdout)
	}
}

// TestAdversarialNoSurfacesReply checks a plugin with genuinely no surfaces reports an empty,
// schema-valid manifest -- not a fabricated placeholder surface and not an error.
func TestAdversarialNoSurfacesReply(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	fixturePluginFiles(t, pluginDir)

	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeClaude(t, binDir, "sess-cli-5", 0.01, false, `{"surfaces": [], "could_not_determine": []}`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	out := filepath.Join(tmp, "manifest.json")
	stdout, err := runCLI(t, []string{
		"--plugin-dir", pluginDir,
		"--plugin-path", "fixture-repo/fixture-plugin",
		"--plugin-name", "fixture-plugin",
		"--model", "claude-sonnet-5",
		"--max-budget-usd", "1.00",
		"--out", out,
	})
	if err != nil {
		t.Fatalf("ExecuteC: %v\nstdout: %s", err, stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusSuccess {
		t.Fatalf("status = %q, want success for a genuinely empty (but valid) reply\nstdout: %s", res.Status, stdout)
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read written manifest: %v", err)
	}
	var manifest characterize.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode written manifest: %v", err)
	}
	if manifest.Surfaces == nil || len(manifest.Surfaces) != 0 {
		t.Errorf("Surfaces = %v, want a present-but-empty slice", manifest.Surfaces)
	}
	diags, err := manifest.Validate()
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(diags) != 0 {
		t.Errorf("empty-surfaces manifest failed its own schema: %v", diags)
	}
}

// TestAdversarialAmbientModelPinHonoredThroughCLI checks the CLI surface still carries the first
// prior-art property end to end: CHARACTERIZE_MODEL_PIN overrides --model, and the manifest this
// CLI writes records the model that actually ran.
func TestAdversarialAmbientModelPinHonoredThroughCLI(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	fixturePluginFiles(t, pluginDir)

	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeClaude(t, binDir, "sess-cli-6", 0.01, false, `{"surfaces": [], "could_not_determine": []}`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(characterize.ModelPinEnv, "claude-haiku-4-5")

	out := filepath.Join(tmp, "manifest.json")
	stdout, err := runCLI(t, []string{
		"--plugin-dir", pluginDir,
		"--plugin-path", "fixture-repo/fixture-plugin",
		"--plugin-name", "fixture-plugin",
		"--model", "claude-sonnet-5",
		"--max-budget-usd", "1.00",
		"--out", out,
	})
	if err != nil {
		t.Fatalf("ExecuteC: %v\nstdout: %s", err, stdout)
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read written manifest: %v", err)
	}
	var manifest characterize.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode written manifest: %v", err)
	}
	if manifest.Generator == nil || manifest.Generator.Model != "claude-haiku-4-5" {
		t.Errorf("manifest.Generator = %+v, want model claude-haiku-4-5 (the ambient pin), never the requested claude-sonnet-5", manifest.Generator)
	}
}
