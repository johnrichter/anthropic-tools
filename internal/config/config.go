// Package config loads anthropic-tools' settings through koanf, layered
// flag > env > file > default. It is load-only: nothing here writes a config
// file back.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/posflag"
	"github.com/knadh/koanf/v2"
	"github.com/spf13/pflag"
)

// EnvPrefix namespaces every environment variable this CLI reads. It is
// distinct from ANTHROPIC_* (the vendor SDK's own namespace) so the two never
// collide.
const EnvPrefix = "ANTHROPIC_TOOLS_"

// DefaultTimeout bounds every outbound fetch this CLI makes.
const DefaultTimeout = 30 * time.Second

// Default source URLs, confirmed live at authoring time. A flag or config
// entry overrides any of these without touching the others.
const (
	DefaultPricingURL  = "https://platform.claude.com/docs/en/about-claude/pricing"
	DefaultOverviewURL = "https://platform.claude.com/docs/en/about-claude/models/overview"
	DefaultCachingURL  = "https://platform.claude.com/docs/en/build-with-claude/prompt-caching"
	DefaultBatchURL    = "https://platform.claude.com/docs/en/build-with-claude/batch-processing"
)

// Default output paths, relative to the working directory.
const (
	DefaultSpecsOut    = "anthropic-specifications.json"
	DefaultRateHistory = "anthropic-rate-history.json"
)

// Settings is one invocation's resolved configuration.
type Settings struct {
	// SpecsOut is the specs/pricing document a fetch writes to and a
	// rate-history append reads from by default.
	SpecsOut string `koanf:"specs_out"`
	// RateHistory is the append-only dated rate ledger.
	RateHistory string `koanf:"rate_history"`
	// PricingURL, OverviewURL, CachingURL and BatchURL are the vendor pages a
	// specs fetch reads.
	PricingURL  string `koanf:"pricing_url"`
	OverviewURL string `koanf:"overview_url"`
	CachingURL  string `koanf:"caching_url"`
	BatchURL    string `koanf:"batch_url"`
	// Timeout bounds each outbound fetch.
	Timeout time.Duration `koanf:"timeout"`
}

var defaults = map[string]any{
	"specs_out":    DefaultSpecsOut,
	"rate_history": DefaultRateHistory,
	"pricing_url":  DefaultPricingURL,
	"overview_url": DefaultOverviewURL,
	"caching_url":  DefaultCachingURL,
	"batch_url":    DefaultBatchURL,
	"timeout":      DefaultTimeout,
}

// Load resolves settings from, in ascending priority: the built-in defaults,
// configFile when non-empty, the ANTHROPIC_TOOLS_* environment, and finally
// flags.
func Load(flags *pflag.FlagSet, configFile string) (*Settings, error) {
	k := koanf.New(".")
	if err := load(k, confmap.Provider(defaults, "."), nil, "defaults"); err != nil {
		return nil, err
	}
	if configFile != "" {
		if err := load(k, file.Provider(configFile), yaml.Parser(), configFile); err != nil {
			return nil, err
		}
	}
	if err := load(k, env.Provider(EnvPrefix, ".", envKey), nil, "environment"); err != nil {
		return nil, err
	}
	if err := load(k, flagProvider(flags, k), nil, "flags"); err != nil {
		return nil, err
	}
	var s Settings
	if err := k.Unmarshal("", &s); err != nil {
		return nil, fmt.Errorf("config: unmarshal: %w", err)
	}
	if s.Timeout <= 0 {
		s.Timeout = DefaultTimeout
	}
	return &s, nil
}

func load(k *koanf.Koanf, p koanf.Provider, pa koanf.Parser, source string) error {
	if err := k.Load(p, pa); err != nil {
		return fmt.Errorf("config: load %s: %w", source, err)
	}
	return nil
}

// envKey maps ANTHROPIC_TOOLS_SPECS_OUT to the koanf key specs_out, and drops
// any variable outside the prefix.
func envKey(s string) string {
	if !strings.HasPrefix(s, EnvPrefix) {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(s, EnvPrefix))
}

// flagProvider reads flags into koanf keys using each flag's own typed value,
// translating hyphenated CLI names to the underscored keys the env and file
// layers share.
func flagProvider(flags *pflag.FlagSet, k *koanf.Koanf) *posflag.Posflag {
	return posflag.ProviderWithFlag(flags, ".", k, func(f *pflag.Flag) (string, any) {
		return strings.ReplaceAll(f.Name, "-", "_"), posflag.FlagVal(flags, f)
	})
}

// DefaultPollInterval bounds how often watch scans the transcript root for
// new or appended sessions.
const DefaultPollInterval = 5 * time.Second

// claudeHome resolves the directory Claude Code and this tool both use for
// their own state, falling back to the working directory when the user's
// home cannot be resolved (e.g. a minimal container) rather than failing
// outright -- watch still runs, just rooted where it was invoked.
func claudeHome() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".claude"
	}
	return filepath.Join(home, ".claude")
}

// DefaultTranscriptsRoot is Claude Code's own canonical session-log root:
// one subdirectory per project/workspace slug, one JSONL file per session.
func DefaultTranscriptsRoot() string { return filepath.Join(claudeHome(), "projects") }

// DefaultStorePath is the SQLite file watch writes cost events and its own
// supplementary per-turn dimensions to.
func DefaultStorePath() string { return filepath.Join(claudeHome(), "cost", "cost.db") }

// DefaultPIDFile tracks the live watch daemon's process id, so start/stop/
// status agree on a single running instance without a separate supervisor.
func DefaultPIDFile() string { return filepath.Join(claudeHome(), "cost", "watch.pid") }

// WatchSettings is one watch invocation's resolved configuration.
type WatchSettings struct {
	// TranscriptsRoot is the canonical Claude Code session-log root watch
	// scans: <root>/<scope>/<sessionID>.jsonl, plus each session's
	// subagents/agent-*.jsonl.
	TranscriptsRoot string `koanf:"transcripts_root"`
	// StorePath is the cost store watch writes to (opened by ai-shared-lib's
	// cost package, plus watch's own supplementary dimensions table).
	StorePath string `koanf:"store_path"`
	// PIDFile tracks the running daemon's process id.
	PIDFile string `koanf:"pid_file"`
	// PollInterval bounds how often a running watch rescans for new or
	// appended transcripts.
	PollInterval time.Duration `koanf:"poll_interval"`
}

var watchDefaults = map[string]any{
	"transcripts_root": DefaultTranscriptsRoot(),
	"store_path":       DefaultStorePath(),
	"pid_file":         DefaultPIDFile(),
	"poll_interval":    DefaultPollInterval,
}

// LoadWatch resolves watch's settings the same way Load does for the
// anthropic surface: ascending priority over defaults, configFile, the
// ANTHROPIC_TOOLS_* environment, and finally flags.
func LoadWatch(flags *pflag.FlagSet, configFile string) (*WatchSettings, error) {
	k := koanf.New(".")
	if err := load(k, confmap.Provider(watchDefaults, "."), nil, "defaults"); err != nil {
		return nil, err
	}
	if configFile != "" {
		if err := load(k, file.Provider(configFile), yaml.Parser(), configFile); err != nil {
			return nil, err
		}
	}
	if err := load(k, env.Provider(EnvPrefix, ".", envKey), nil, "environment"); err != nil {
		return nil, err
	}
	if err := load(k, flagProvider(flags, k), nil, "flags"); err != nil {
		return nil, err
	}
	var s WatchSettings
	if err := k.Unmarshal("", &s); err != nil {
		return nil, fmt.Errorf("config: unmarshal: %w", err)
	}
	if s.PollInterval <= 0 {
		s.PollInterval = DefaultPollInterval
	}
	return &s, nil
}
