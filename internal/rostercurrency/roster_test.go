package rostercurrency

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// initTestRosterRepo builds a throwaway git checkout at dir, commits
// model-roster.json shaped per rosterJSON at tag, and returns the resolved
// tag name -- a hermetic stand-in for a real ai-shared-lib checkout so this
// test never depends on that sibling repo's own history.
func initTestRosterRepo(t *testing.T, rosterJSON string, tag string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.CommandContext(context.Background(), "git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test.invalid",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test.invalid",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	rosterDir := filepath.Join(dir, "schemas", "model-roster")
	if err := os.MkdirAll(rosterDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rosterDir, "model-roster.json"), []byte(rosterJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "test roster")
	if tag != "" {
		run("tag", tag)
	}
	return dir
}

const validRosterJSON = `{
  "_schema_version": 1,
  "models": { "claude-sonnet-5": { "family": "sonnet" } }
}`

func TestPinnedRosterIDs_ValidRef(t *testing.T) {
	dir := initTestRosterRepo(t, validRosterJSON, "schemas/model-roster/v1.0.0")
	ids, err := PinnedRosterIDs(context.Background(), dir, "schemas/model-roster/v1.0.0")
	if err != nil {
		t.Fatalf("PinnedRosterIDs: %v", err)
	}
	if !ids["claude-sonnet-5"] {
		t.Errorf("ids = %v, want claude-sonnet-5", ids)
	}
}

func TestPinnedRosterIDs_UnresolvableRefFailsLoud(t *testing.T) {
	dir := initTestRosterRepo(t, validRosterJSON, "schemas/model-roster/v1.0.0")
	_, err := PinnedRosterIDs(context.Background(), dir, "schemas/model-roster/v9.9.9-does-not-exist")
	if err == nil {
		t.Fatal("PinnedRosterIDs: want error for an unresolvable ref, got nil")
	}
}

func TestPinnedRosterIDs_NewerSchemaVersionRefused(t *testing.T) {
	dir := initTestRosterRepo(t, `{"_schema_version": 99, "models": {"claude-sonnet-5": {}}}`, "v1")
	_, err := PinnedRosterIDs(context.Background(), dir, "v1")
	if err == nil {
		t.Fatal("PinnedRosterIDs: want error for a roster schema version newer than this check understands, got nil")
	}
}

func TestPinnedRosterIDs_EmptyRosterFailsLoud(t *testing.T) {
	dir := initTestRosterRepo(t, `{"_schema_version": 1, "models": {}}`, "v1")
	_, err := PinnedRosterIDs(context.Background(), dir, "v1")
	if err == nil {
		t.Fatal("PinnedRosterIDs: want error for a roster with no models, got nil")
	}
}

func TestPinnedRosterIDs_MalformedJSONFailsLoud(t *testing.T) {
	dir := initTestRosterRepo(t, `not json at all`, "v1")
	_, err := PinnedRosterIDs(context.Background(), dir, "v1")
	if err == nil {
		t.Fatal("PinnedRosterIDs: want error for malformed roster JSON, got nil")
	}
}

func TestPinnedRosterIDs_UnresolvableRepoFailsLoud(t *testing.T) {
	_, err := PinnedRosterIDs(context.Background(), filepath.Join(t.TempDir(), "does-not-exist"), "v1")
	if err == nil {
		t.Fatal("PinnedRosterIDs: want error for a repo path that is not a git checkout, got nil")
	}
}
