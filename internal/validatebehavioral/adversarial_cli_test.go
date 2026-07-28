package validatebehavioral

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
)

// Independent adversarial pass by test-engineer verification, on top of cli_test.go's own suite.
// fakeClaudeProbeOnPATH-based scenarios below never contact a real model: the stub answers
// --version, or (for probe scenarios) a canned JSON result with a fixed cost -- exercising this
// command's real argument-building, environment-fidelity and budget-enforcement wiring without
// spending anything real or requiring a real Claude Code install.

// fakeClaudeProbeOnPATH writes a `claude` stub that answers --version with version and any other
// invocation (a probe's -p ... --output-format json) with a canned JSON result reporting costUSD,
// then prepends its directory to PATH for the test's duration.
func fakeClaudeProbeOnPATH(t *testing.T, version string, costUSD float64) {
	t.Helper()
	bin := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "--version" ]; then echo "%s"; exit 0; fi
echo '{"session_id":"sess-fake","total_cost_usd":%.4f,"is_error":false,"result":"ok"}'
exit 0
`, version, costUSD)
	path := filepath.Join(bin, "claude")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestCLIEnvironmentFidelityFailsLoudWhenPluginInactive proves this exact acceptance criterion
// through the real command tree: a plugin absent from --tracked-settings' enabledPlugins fails
// loud as a precondition_unmet record, never a silent pass or a generic failure.
func TestCLIEnvironmentFidelityFailsLoudWhenPluginInactive(t *testing.T) {
	fakeClaudeProbeOnPATH(t, "2.1.217", 0.01)
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	mustWrite(t, settingsPath, `{"enabledPlugins":{"other-plugin@other-marketplace":true}}`)

	casesPath := filepath.Join(t.TempDir(), "cases.json")
	mustWrite(t, casesPath, `{"cases":[{"id":"c1","kind":"probe","prompt":"say hi","want_tool_name":"Bash"}]}`)

	args := requiredArgs(t, casesPath)
	args[7] = settingsPath
	args = append(args, "--live")

	stdout, err := runCLI(t, args)
	if err == nil {
		t.Fatalf("expected the environment-fidelity assertion to fail loud\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusPreconditionUnmet {
		t.Fatalf("result = status %q, want precondition_unmet\nstdout: %s", res.Status, stdout)
	}
	if len(res.Errors) == 0 || res.Errors[0].Code != "precondition_unmet.validate_behavioral.not_ready" {
		t.Fatalf("expected the not_ready diagnostic, got %+v", res.Errors)
	}
}

// TestCLICCVersionMismatchFailsLoud proves the pinned-CC-version acceptance criterion end to end:
// a --cc-version that does not match the (fake, stubbed) installed version is refused as a
// precondition, never graded as if the version pin did not matter.
func TestCLICCVersionMismatchFailsLoud(t *testing.T) {
	fakeClaudeProbeOnPATH(t, "9.9.999", 0.01)
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	mustWrite(t, settingsPath, `{"enabledPlugins":{"example-plugin@example-marketplace":true}}`)
	casesPath := filepath.Join(t.TempDir(), "cases.json")
	mustWrite(t, casesPath, `{"cases":[{"id":"c1","kind":"probe","prompt":"say hi","want_tool_name":"Bash"}]}`)

	args := requiredArgs(t, casesPath)
	args[7] = settingsPath
	args = append(args, "--live")

	stdout, err := runCLI(t, args)
	if err == nil {
		t.Fatalf("expected the CC-version pin to fail loud\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusPreconditionUnmet {
		t.Fatalf("result = status %q, want precondition_unmet\nstdout: %s", res.Status, stdout)
	}
}

// TestCLILeakyProbeCaseNeverInvokesClaude is the leakage-lint acceptance proof through the real
// command tree with --live set: a case whose own prompt names its forbidden term is graded
// without the probe subprocess ever running -- proven here by a claude stub that fails loudly if
// invoked for anything but --version.
func TestCLILeakyProbeCaseNeverInvokesClaude(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.217"; exit 0; fi
echo "the probe must never be invoked for a leaky case" >&2
exit 1
`
	claudePath := filepath.Join(bin, "claude")
	if err := os.WriteFile(claudePath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	mustWrite(t, settingsPath, `{"enabledPlugins":{"example-plugin@example-marketplace":true}}`)
	casesPath := filepath.Join(t.TempDir(), "cases.json")
	mustWrite(t, casesPath, `{"cases":[{"id":"c1","kind":"probe","prompt":"please use the daily-briefing skill","forbidden_terms":["daily-briefing"],"want_tool_name":"Bash"}]}`)

	args := requiredArgs(t, casesPath)
	args[7] = settingsPath
	args = append(args, "--live", "--out", filepath.Join(t.TempDir(), "report.json"))

	stdout, err := runCLI(t, args)
	if err != nil {
		t.Fatalf("ExecuteC: %v (the leaky case must be graded without ever invoking the probe subprocess, so the run should still succeed)\nstdout: %s", err, stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusSuccess {
		t.Fatalf("result = status %q, want success\nstdout: %s", res.Status, stdout)
	}
	if res.Data["violated_count"] != float64(1) || res.Data["honored_count"] != float64(0) {
		t.Fatalf("data = %+v, want violated_count=1 honored_count=0 (leakage lint fails safe)", res.Data)
	}
}

// TestCLIHardTotalCeilingAbortsLiveMatrix proves the hard-total-ceiling acceptance criterion
// through the real command tree, live end to end against a cost-emitting fake claude: 3 trials at
// a fixed real cost each, with a total ceiling too small to cover all 3, must abort before the
// 3rd and report Aborted=true.
func TestCLIHardTotalCeilingAbortsLiveMatrix(t *testing.T) {
	fakeClaudeProbeOnPATH(t, "2.1.217", 0.10)
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	mustWrite(t, settingsPath, `{"enabledPlugins":{"example-plugin@example-marketplace":true}}`)
	casesPath := filepath.Join(t.TempDir(), "cases.json")
	mustWrite(t, casesPath, `{"cases":[{"id":"c1","kind":"probe","prompt":"say hi","want_tool_name":"Bash"}]}`)
	outPath := filepath.Join(t.TempDir(), "report.json")

	args := requiredArgs(t, casesPath)
	args[7] = settingsPath
	args[13] = "3" // --trials 3 (positional index of the "3" value in requiredArgs' --trials pair)
	args = append(args, "--live", "--total-budget-usd", "0.15", "--out", outPath)

	stdout, err := runCLI(t, args)
	if err != nil {
		t.Fatalf("ExecuteC: %v (a budget abort is reported as data, not a command failure)\nstdout: %s", err, stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusSuccess {
		t.Fatalf("result = status %q, want success\nstdout: %s", res.Status, stdout)
	}
	if res.Data["aborted"] != true {
		t.Fatalf("data = %+v, want aborted=true (0.10 + 0.10 > 0.15 ceiling)", res.Data)
	}
	if res.Data["case_count"] != float64(2) {
		t.Fatalf("data = %+v, want case_count=2 (stopped before the 3rd trial)", res.Data)
	}
}
