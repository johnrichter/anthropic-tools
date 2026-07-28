package validatebehavioral

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
)

// None of these tests invoke a real `claude` binary: every scenario here is refused before this
// command ever resolves a Claude Code version or runs a probe. Proving the live-run interlock
// blocks through the actual CLI -- never by triggering a real live run -- is this file's whole
// point.

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// runCLI executes validate-behavioral's own command tree in-process with args, returning
// captured stdout and the ExecuteC error -- the same in-process seam every sibling CLI's own test
// drives, so the exit-code and record wiring is exercised, not just the library beneath it.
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

// validPluginDir writes a fixture plugin whose Phase 2 conformance passes cleanly, so any test
// using it exercises this command's own logic rather than getting stopped by a calibration block.
func validPluginDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "commands", "hello.md"),
		"---\ndescription: Say a short greeting back to the user by name.\n---\n\n# /hello\n")
	return dir
}

func requiredArgs(t *testing.T, casesPath string) []string {
	t.Helper()
	return []string{
		"--plugin-dir", validPluginDir(t),
		"--plugin-name", "example-plugin",
		"--plugin-key", "example-plugin@example-marketplace",
		"--tracked-settings", filepath.Join(t.TempDir(), "settings.json"),
		"--cc-version", "2.1.217",
		"--model", "claude-sonnet-5",
		"--trials", "1",
		"--per-trial-budget-usd", "0.50",
		"--run-id", "test-run",
		"--cases", casesPath,
	}
}

// TestCLILiveProbeWithoutOptInBlocks is the interlock's own end-to-end proof through the real
// command tree: a probe case selected without --live is refused as a usage error, and this
// process never resolves a Claude Code version or touches a subprocess, live or otherwise.
func TestCLILiveProbeWithoutOptInBlocks(t *testing.T) {
	casesPath := filepath.Join(t.TempDir(), "cases.json")
	mustWrite(t, casesPath, `{"cases":[{"id":"c1","kind":"probe","prompt":"say hi","want_tool_name":"Bash"}]}`)

	stdout, err := runCLI(t, requiredArgs(t, casesPath))
	if err == nil {
		t.Fatalf("expected the live-run interlock to block\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusUsage || res.ExitCode != 50 {
		t.Fatalf("result = status %q exit %d, want usage/50\nstdout: %s", res.Status, res.ExitCode, stdout)
	}
	if len(res.Errors) == 0 || res.Errors[0].Code != "usage.validate_behavioral.invalid_invocation" {
		t.Fatalf("expected the invalid_invocation diagnostic, got %+v", res.Errors)
	}
}

// fakeClaudeOnPATH writes a `claude --version` stub reporting version and prepends its directory
// to PATH for the duration of the test -- so a scenario needing the environment-fidelity/version
// checks to pass never depends on a real Claude Code install, and never invokes one live.
func fakeClaudeOnPATH(t *testing.T, version string) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"" + version + "\"; exit 0; fi\necho \"unexpected invocation: $*\" >&2\nexit 1\n"
	path := filepath.Join(bin, "claude")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestCLIAgenticCaseNeedsNoLiveOptIn proves the interlock is scoped to probe cases: an
// all-agentic case set runs this command's own wiring through to a real, successful Run call
// without --live -- no probe, no live opt-in, and (per the fake claude stub) no real Claude Code
// binary involved either.
func TestCLIAgenticCaseNeedsNoLiveOptIn(t *testing.T) {
	fakeClaudeOnPATH(t, "2.1.217")
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	mustWrite(t, settingsPath, `{"enabledPlugins":{"example-plugin@example-marketplace":true}}`)

	pluginDir := validPluginDir(t)
	mustWrite(t, filepath.Join(pluginDir, "agents", "software-engineer.md"), "---\nname: software-engineer\ndescription: Builds one task to its acceptance spec.\n---\n\nBody.\n")
	transcriptDir := filepath.Join(t.TempDir(), "scope")
	mustWrite(t, filepath.Join(transcriptDir, "sess-1.jsonl"),
		`{"type":"assistant","sessionId":"sess-1","isSidechain":false,"message":{"role":"assistant","content":[{"type":"tool_use","name":"Task","input":{"subagent_type":"software-engineer"}}]}}`+"\n")

	casesPath := filepath.Join(t.TempDir(), "cases.json")
	mustWrite(t, casesPath, `{"cases":[{"id":"c1","kind":"agentic","mechanism_file":"agents/software-engineer.md","want_subagent_type":"software-engineer","session_id":"sess-1","transcripts_root":"`+filepath.Dir(transcriptDir)+`","transcripts_scope":"scope"}]}`)

	args := requiredArgs(t, casesPath)
	args[1] = pluginDir
	args[7] = settingsPath
	args = append(args, "--out", filepath.Join(t.TempDir(), "report.json"))

	stdout, err := runCLI(t, args)
	if err != nil {
		t.Fatalf("ExecuteC: %v\nstdout: %s", err, stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusSuccess || res.ExitCode != 0 {
		t.Fatalf("result = status %q exit %d, want success/0 (a case's own verdict must never fail this command's exit code)\nstdout: %s", res.Status, res.ExitCode, stdout)
	}
	if res.Data["honored_count"] != float64(1) {
		t.Fatalf("data = %+v, want honored_count 1 (the dispatch was observed in the fixture transcript)", res.Data)
	}
}

// TestCLICalibrationBlockedIsGateNegative proves a planted Phase-2 defect surfaces as this
// command's own gate_negative record before anything metered is attempted.
func TestCLICalibrationBlockedIsGateNegative(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "commands", "hello.md"), "---\ndescription: \"\"\n---\n\n# /hello\n")
	casesPath := filepath.Join(t.TempDir(), "cases.json")
	mustWrite(t, casesPath, `{"cases":[]}`)

	args := requiredArgs(t, casesPath)
	args[1] = dir // override --plugin-dir with the planted-invalid fixture

	stdout, err := runCLI(t, args)
	if err == nil {
		t.Fatalf("expected a gate_negative calibration block\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusGateNegative || res.ExitCode != 20 {
		t.Fatalf("result = status %q exit %d, want gate_negative/20\nstdout: %s", res.Status, res.ExitCode, stdout)
	}
	if len(res.Errors) == 0 || res.Errors[0].Code != "gate_negative.validate_behavioral.calibration_blocked" {
		t.Fatalf("expected the calibration_blocked diagnostic to lead the errors list, got %+v", res.Errors)
	}
}

// TestCLIRequiredFlags proves the required-flag guards reject an invalid invocation with a usage
// record before any check runs.
func TestCLIRequiredFlags(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"missing plugin-dir", []string{"--plugin-name", "x"}},
		{"missing cases", func() []string {
			a := requiredArgs(t, "")
			return a[:len(a)-2] // drop the trailing --cases <path> pair
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, err := runCLI(t, tc.args)
			if err == nil {
				t.Fatalf("expected a usage error\nstdout: %s", stdout)
			}
			res := decodeResult(t, stdout)
			if res.Status != clikit.StatusUsage {
				t.Fatalf("result = status %q, want usage\nstdout: %s", res.Status, stdout)
			}
		})
	}
}
