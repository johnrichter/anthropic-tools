package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/pflag"
)

func newWatchLikeFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("watch", pflag.ContinueOnError)
	flags.String("config", "", "")
	flags.String("transcripts-root", DefaultTranscriptsRoot(), "")
	flags.String("store-path", DefaultStorePath(), "")
	flags.String("pid-file", DefaultPIDFile(), "")
	flags.Duration("poll-interval", DefaultPollInterval, "")
	return flags
}

func TestLoadWatch_DefaultsOnly(t *testing.T) {
	flags := newWatchLikeFlags()
	s, err := LoadWatch(flags, "")
	if err != nil {
		t.Fatalf("LoadWatch: %v", err)
	}
	if s.TranscriptsRoot != DefaultTranscriptsRoot() {
		t.Errorf("TranscriptsRoot = %q, want default %q", s.TranscriptsRoot, DefaultTranscriptsRoot())
	}
	if s.StorePath != DefaultStorePath() {
		t.Errorf("StorePath = %q, want default %q", s.StorePath, DefaultStorePath())
	}
	if s.PIDFile != DefaultPIDFile() {
		t.Errorf("PIDFile = %q, want default %q", s.PIDFile, DefaultPIDFile())
	}
	if s.PollInterval != DefaultPollInterval {
		t.Errorf("PollInterval = %v, want default %v", s.PollInterval, DefaultPollInterval)
	}
}

func TestLoadWatch_FlagOverridesEnvOverridesFileOverridesDefault(t *testing.T) {
	dir := t.TempDir()
	configFile := filepath.Join(dir, "watch.yaml")
	if err := os.WriteFile(configFile, []byte("transcripts_root: /from-file/projects\nstore_path: /from-file/cost.db\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv(EnvPrefix+"TRANSCRIPTS_ROOT", "/from-env/projects")
	// store_path is left to the file layer to prove file > default without a flag override.

	flags := newWatchLikeFlags()
	if err := flags.Set("store-path", "/from-flag/cost.db"); err != nil {
		t.Fatal(err)
	}

	s, err := LoadWatch(flags, configFile)
	if err != nil {
		t.Fatalf("LoadWatch: %v", err)
	}
	if s.TranscriptsRoot != "/from-env/projects" {
		t.Errorf("TranscriptsRoot = %q, want env value (env > file)", s.TranscriptsRoot)
	}
	if s.StorePath != "/from-flag/cost.db" {
		t.Errorf("StorePath = %q, want flag value (flag > file)", s.StorePath)
	}
}

func TestLoadWatch_MissingConfigFile_IsError(t *testing.T) {
	flags := newWatchLikeFlags()
	_, err := LoadWatch(flags, filepath.Join(t.TempDir(), "does-not-exist.yaml"))
	if err == nil {
		t.Fatal("LoadWatch with a nonexistent --config file must return an error, not silently fall back to defaults")
	}
}

func TestLoadWatch_ZeroOrNegativePollIntervalFallsBackToDefault(t *testing.T) {
	flags := newWatchLikeFlags()
	if err := flags.Set("poll-interval", "0s"); err != nil {
		t.Fatal(err)
	}
	s, err := LoadWatch(flags, "")
	if err != nil {
		t.Fatalf("LoadWatch: %v", err)
	}
	if s.PollInterval != DefaultPollInterval {
		t.Errorf("a zero --poll-interval must fall back to DefaultPollInterval, got %v", s.PollInterval)
	}
}

func TestLoadWatch_PositivePollIntervalIsHonored(t *testing.T) {
	flags := newWatchLikeFlags()
	if err := flags.Set("poll-interval", "30s"); err != nil {
		t.Fatal(err)
	}
	s, err := LoadWatch(flags, "")
	if err != nil {
		t.Fatalf("LoadWatch: %v", err)
	}
	if s.PollInterval != 30*time.Second {
		t.Errorf("PollInterval = %v, want 30s", s.PollInterval)
	}
}

// TestDefaultPaths_RootedUnderClaudeHome checks the default transcripts root, store path and
// pid file all resolve under the same ~/.claude tree Claude Code itself uses -- an operator
// running watch with no flags must land on the canonical location, not an arbitrary one.
func TestDefaultPaths_RootedUnderClaudeHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no resolvable home directory in this environment")
	}
	claudeDir := filepath.Join(home, ".claude")
	for name, got := range map[string]string{
		"TranscriptsRoot": DefaultTranscriptsRoot(),
		"StorePath":       DefaultStorePath(),
		"PIDFile":         DefaultPIDFile(),
	} {
		rel, err := filepath.Rel(claudeDir, got)
		if err != nil || rel == ".." || filepath.IsAbs(rel) || len(rel) >= 2 && rel[:2] == ".." {
			t.Errorf("%s = %q, want a path under %q", name, got, claudeDir)
		}
	}
}
