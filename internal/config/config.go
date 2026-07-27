// Package config loads anthropic-tools' settings through koanf, layered
// flag > env > file > default. It is load-only: nothing here writes a config
// file back.
package config

import (
	"fmt"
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
