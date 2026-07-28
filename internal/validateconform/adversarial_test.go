package validateconform

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
)

// mustWrite creates parent dirs and writes a fixture file.
func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// runCLI executes validate-conform's own command tree in-process with args, returning captured
// stdout and the ExecuteC error -- the same in-process seam every sibling CLI's adversarial test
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

// TestCLIValidPluginCalibrates drives the whole CLI over a clean plugin: one command with a real
// description, no hooks/rules/manifest defect -- and asserts the emitted record is a single
// success at exit 0 marking the plugin calibrated.
func TestCLIValidPluginCalibrates(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "commands", "hello.md"),
		"---\ndescription: Say a short greeting back to the user by name.\n---\n\n# /hello\n")

	stdout, err := runCLI(t, []string{"--plugin-dir", dir, "--plugin-name", "clean-plugin"})
	if err != nil {
		t.Fatalf("ExecuteC: %v\nstdout: %s", err, stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusSuccess || res.ExitCode != 0 {
		t.Fatalf("result = status %q exit %d, want success/0\nstdout: %s", res.Status, res.ExitCode, stdout)
	}
}

// TestCLIInvalidPluginBlocksCalibration is the acceptance-criterion-2/3 wiring proof: a plugin
// with a planted empty description surfaces to the caller as a gate_negative record at exit 20,
// whose governing diagnostic leads the errors list and states the metered matrix MUST NOT run.
// This is the block a Phase-3 caller keys off, exercised end to end through the CLI.
func TestCLIInvalidPluginBlocksCalibration(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "commands", "hello.md"),
		"---\ndescription: \"\"\n---\n\n# /hello\n")

	stdout, err := runCLI(t, []string{"--plugin-dir", dir, "--plugin-name", "planted-invalid"})
	if err == nil {
		t.Fatalf("expected a non-nil ExecuteC error carrying the gate exit code\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusGateNegative || res.ExitCode != 20 {
		t.Fatalf("result = status %q exit %d, want gate_negative/20\nstdout: %s", res.Status, res.ExitCode, stdout)
	}
	if len(res.Errors) == 0 || res.Errors[0].Code != "gate_negative.validate_conform.calibration_blocked" {
		t.Fatalf("expected the calibration_blocked diagnostic to lead the errors list, got %+v", res.Errors)
	}
	if !bytes.Contains([]byte(res.Errors[0].Message), []byte("MUST NOT run")) {
		t.Fatalf("governing diagnostic must state the matrix MUST NOT run, got %q", res.Errors[0].Message)
	}
	var sawUnderlying bool
	for _, d := range res.Errors[1:] {
		if d.Code == "gate_negative.plugin_conform.frontmatter_description_missing" {
			sawUnderlying = true
		}
	}
	if !sawUnderlying {
		t.Fatalf("expected the underlying per-check finding beneath the gate diagnostic, got %+v", res.Errors)
	}
}

// TestCLIRequiredFlags proves the required-flag and cross-flag guards reject an invalid invocation
// with a usage record before any check runs.
func TestCLIRequiredFlags(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"missing plugin-dir", []string{"--plugin-name", "x"}},
		{"missing plugin-name", []string{"--plugin-dir", t.TempDir()}},
		{"add-dir without tracked-settings", []string{"--plugin-dir", t.TempDir(), "--plugin-name", "x", "--require-add-dir", "/kb/one"}},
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

// TestCLINonexistentPluginDir proves a --plugin-dir that resolves to nothing is a precondition_unmet
// record, distinct from a usage rejection: the invocation was well-formed, the state it needs was
// not in place.
func TestCLINonexistentPluginDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	stdout, err := runCLI(t, []string{"--plugin-dir", missing, "--plugin-name", "x"})
	if err == nil {
		t.Fatalf("expected a precondition error\nstdout: %s", stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusPreconditionUnmet {
		t.Fatalf("result = status %q, want precondition_unmet\nstdout: %s", res.Status, stdout)
	}
}
