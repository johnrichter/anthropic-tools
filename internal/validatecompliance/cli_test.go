package validatecompliance

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
)

// runCLI executes validate-compliance's own command tree in-process with args, returning
// captured stdout and the ExecuteC error -- the same in-process seam every sibling CLI's test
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

const testRegistry = `{
  "schema": "invariant-registry@1.0.0",
  "discovery": {"roots": [{"repo": "marketplace", "strategy": "claude-plugin-hooks", "globs": ["x"], "in_scope_owners": ["example-plugin"]}]},
  "gates": {},
  "invariants": [
    {
      "id": "example-cli.dispatch.commit-per-task",
      "statement": "a completed task is committed before the next dispatch, so no finished work sits only in a working tree",
      "rung": 4,
      "fail_direction": "open",
      "blast_radius": "an ignored advisory leaves work uncommitted but recoverable",
      "owner": "example-cli",
      "status": "shipped",
      "reason_lower_rung": "no tool call carries a completeness judgment over a model's own dispatch behavior",
      "compliance_floors": {"claude-sonnet-5": null},
      "measurement_status": "declared-unmeasured",
      "register_entry_id": "rp-example-commit-per-task"
    }
  ]
}
`

// TestMeasureCalibratesAndNeverFailsOnItsOwnFinding drives `measure` end to end over a single
// null-floor entry: this run's own rate sets the floor, and the CLI reports success -- not a
// failure -- even though the finding is exactly the kind of probabilistic verdict a build-time
// gate must not grade.
func TestMeasureCalibratesAndNeverFailsOnItsOwnFinding(t *testing.T) {
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "invariant-registry.json")
	resultsPath := filepath.Join(dir, "results.json")
	mustWrite(t, registryPath, testRegistry)
	mustWrite(t, resultsPath, `{
		"schema": "compliance-measurement-input/v1",
		"results": [{
			"invariant_id": "example-cli.dispatch.commit-per-task",
			"model": "claude-sonnet-5",
			"mechanism": "dispatch-log-classifier",
			"trials": [{"honored": true}, {"honored": true}, {"honored": false}, {"honored": true}]
		}]
	}`)

	stdout, err := runCLI(t, []string{
		"measure",
		"--registry", registryPath,
		"--results", resultsPath,
		"--pause-register", filepath.Join(dir, "release-pause-register.json"),
		"--feedback-register", filepath.Join(dir, "feedback.json"),
	})
	if err != nil {
		t.Fatalf("ExecuteC: %v\nstdout: %s", err, stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusSuccess || res.ExitCode != 0 {
		t.Fatalf("result = status %q exit %d, want success/0\nstdout: %s", res.Status, res.ExitCode, stdout)
	}

	raw, readErr := os.ReadFile(registryPath)
	if readErr != nil {
		t.Fatalf("read back registry: %v", readErr)
	}
	if !bytes.Contains(raw, []byte(`"measurement_status": "measured"`)) {
		t.Fatalf("registry was not written back as measured:\n%s", raw)
	}
}

// TestCheckUnmeasuredOpensDefectAndStaysSuccess is the acceptance-criterion-4 CLI proof: an
// entry still declared-unmeasured at its owner's release opens a defect and a declared-unmeasured
// pause row, and the check itself still reports success -- unmeasured is surfaced, never treated
// as a failure of this command.
func TestCheckUnmeasuredOpensDefectAndStaysSuccess(t *testing.T) {
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "invariant-registry.json")
	pausePath := filepath.Join(dir, "release-pause-register.json")
	feedbackPath := filepath.Join(dir, "feedback.json")
	mustWrite(t, registryPath, testRegistry)

	stdout, err := runCLI(t, []string{
		"check-unmeasured",
		"--registry", registryPath,
		"--owner", "example-cli",
		"--pause-register", pausePath,
		"--feedback-register", feedbackPath,
	})
	if err != nil {
		t.Fatalf("ExecuteC: %v\nstdout: %s", err, stdout)
	}
	res := decodeResult(t, stdout)
	if res.Status != clikit.StatusSuccess || res.ExitCode != 0 {
		t.Fatalf("result = status %q exit %d, want success/0\nstdout: %s", res.Status, res.ExitCode, stdout)
	}

	pauseRaw, readErr := os.ReadFile(pausePath)
	if readErr != nil {
		t.Fatalf("read back pause register: %v", readErr)
	}
	if !bytes.Contains(pauseRaw, []byte(`"status": "declared-unmeasured"`)) {
		t.Fatalf("pause register was not written as declared-unmeasured:\n%s", pauseRaw)
	}
	if bytes.Contains(pauseRaw, []byte(`"status": "open"`)) {
		t.Fatalf("an unmeasured entry must never be recorded as open:\n%s", pauseRaw)
	}

	fbRaw, readErr := os.ReadFile(feedbackPath)
	if readErr != nil {
		t.Fatalf("read back feedback register: %v", readErr)
	}
	if !bytes.Contains(fbRaw, []byte("compliance-unmeasured-at-release")) {
		t.Fatalf("feedback register does not name the unmeasured-at-release defect:\n%s", fbRaw)
	}
}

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
