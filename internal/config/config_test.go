package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/pflag"
)

func newRootLikeFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("anthropic", pflag.ContinueOnError)
	flags.String("config", "", "")
	flags.String("specs-out", DefaultSpecsOut, "")
	flags.String("rate-history", DefaultRateHistory, "")
	flags.String("pricing-url", DefaultPricingURL, "")
	flags.String("overview-url", DefaultOverviewURL, "")
	flags.String("caching-url", DefaultCachingURL, "")
	flags.String("batch-url", DefaultBatchURL, "")
	flags.Duration("timeout", DefaultTimeout, "")
	return flags
}

func TestLoad_DefaultsOnly(t *testing.T) {
	flags := newRootLikeFlags()
	s, err := Load(flags, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.SpecsOut != DefaultSpecsOut {
		t.Errorf("SpecsOut = %q, want default %q", s.SpecsOut, DefaultSpecsOut)
	}
	if s.PricingURL != DefaultPricingURL {
		t.Errorf("PricingURL = %q, want default %q", s.PricingURL, DefaultPricingURL)
	}
	if s.Timeout != DefaultTimeout {
		t.Errorf("Timeout = %v, want default %v", s.Timeout, DefaultTimeout)
	}
}

func TestLoad_FlagOverridesEnvOverridesFileOverridesDefault(t *testing.T) {
	dir := t.TempDir()
	configFile := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("specs_out: from-file.json\npricing_url: https://file.test/pricing\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv(EnvPrefix+"SPECS_OUT", "from-env.json")
	// pricing_url is left to the file layer to prove file > default without
	// env or flag interference.

	flags := newRootLikeFlags()
	if err := flags.Set("specs-out", "from-flag.json"); err != nil {
		t.Fatal(err)
	}

	s, err := Load(flags, configFile)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.SpecsOut != "from-flag.json" {
		t.Errorf("SpecsOut = %q, want flag value to win over env and file", s.SpecsOut)
	}
	if s.PricingURL != "https://file.test/pricing" {
		t.Errorf("PricingURL = %q, want file value to win over default", s.PricingURL)
	}
}

func TestLoad_EnvOverridesFileAndDefault(t *testing.T) {
	dir := t.TempDir()
	configFile := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("rate_history: from-file-history.json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvPrefix+"RATE_HISTORY", "from-env-history.json")

	flags := newRootLikeFlags()
	s, err := Load(flags, configFile)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.RateHistory != "from-env-history.json" {
		t.Errorf("RateHistory = %q, want env value to win over file", s.RateHistory)
	}
}

func TestLoad_EnvOutsidePrefixIsIgnored(t *testing.T) {
	t.Setenv("SPECS_OUT", "leaked.json") // no ANTHROPIC_TOOLS_ prefix
	flags := newRootLikeFlags()
	s, err := Load(flags, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.SpecsOut != DefaultSpecsOut {
		t.Errorf("an unprefixed env var must never influence settings; got SpecsOut=%q", s.SpecsOut)
	}
}

func TestLoad_MissingConfigFile_IsError(t *testing.T) {
	flags := newRootLikeFlags()
	_, err := Load(flags, filepath.Join(t.TempDir(), "does-not-exist.yaml"))
	if err == nil {
		t.Fatal("Load with a nonexistent --config file must return an error, not silently fall back to defaults")
	}
}

func TestLoad_ZeroOrNegativeTimeoutFallsBackToDefault(t *testing.T) {
	flags := newRootLikeFlags()
	if err := flags.Set("timeout", "0s"); err != nil {
		t.Fatal(err)
	}
	s, err := Load(flags, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.Timeout != DefaultTimeout {
		t.Errorf("a zero --timeout must fall back to DefaultTimeout, got %v", s.Timeout)
	}
}

func TestLoad_PositiveTimeoutIsHonored(t *testing.T) {
	flags := newRootLikeFlags()
	if err := flags.Set("timeout", "45s"); err != nil {
		t.Fatal(err)
	}
	s, err := Load(flags, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.Timeout != 45*time.Second {
		t.Errorf("Timeout = %v, want 45s", s.Timeout)
	}
}
