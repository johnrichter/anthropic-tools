package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	"github.com/johnrichter/claude-shared-tooling/go/webfetch"

	"github.com/johnrichter/anthropic-tools/internal/cliout"
	"github.com/johnrichter/anthropic-tools/internal/news"
)

func newNewsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "news",
		Short: "Discover Anthropic news items and extract their article metadata",
	}
	cmd.AddCommand(newNewsDiscoverCmd(), newNewsExtractCmd())
	return cmd
}

func newNewsDiscoverCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "discover",
		Short: "List news item URLs from a sitemap or a feed",
		Long: `Lists candidate news URLs, from exactly one source: --sitemap-url (optionally
narrowed by --path-prefix/--since/--until) or --feed-url. Every URL and field
this command could not recover is reported, never guessed -- see each
result's own missing list.`,
		Example: `  anthropic news discover --sitemap-url https://www.anthropic.com/sitemap.xml --path-prefix /news --since 2026-07-01
  anthropic news discover --feed-url https://www.anthropic.com/rss.xml`,
		Args: cobra.NoArgs,
		RunE: runNewsDiscover,
	}
	cmd.Flags().String("sitemap-url", "", "sitemap URL to discover news from")
	cmd.Flags().String("feed-url", "", "RSS/Atom feed URL to discover news from")
	cmd.Flags().String("path-prefix", "", "sitemap mode: keep only URLs whose path starts with this prefix")
	cmd.Flags().String("since", "", "sitemap mode: keep only entries at or after this time (RFC3339 or YYYY-MM-DD)")
	cmd.Flags().String("until", "", "sitemap mode: keep only entries at or before this time (RFC3339 or YYYY-MM-DD)")
	return cmd
}

func runNewsDiscover(cmd *cobra.Command, _ []string) error {
	const subsystem = "news_discover"
	cfg, err := loadConfig(cmd)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	sitemapURL, _ := cmd.Flags().GetString("sitemap-url")
	feedURL, _ := cmd.Flags().GetString("feed-url")
	switch {
	case sitemapURL == "" && feedURL == "":
		return usage(cmd, subsystem, "one of --sitemap-url or --feed-url is required")
	case sitemapURL != "" && feedURL != "":
		return usage(cmd, subsystem, "--sitemap-url and --feed-url are mutually exclusive")
	}

	fetcher := webfetch.NewFetcher(cfg.Timeout)

	if feedURL != "" {
		entries, err := news.DiscoverFeed(cmd.Context(), fetcher, feedURL)
		if err != nil {
			return fail(cmd, subsystem, err)
		}
		result, err := clikit.NewSuccess(commandPath(cmd), map[string]any{
			"source":  feedURL,
			"entries": entries,
			"count":   len(entries),
		})
		if err != nil {
			return err
		}
		return finish(cmd, result)
	}

	pathPrefix, _ := cmd.Flags().GetString("path-prefix")
	since, err := parseTimeFlag(cmd, "since")
	if err != nil {
		return usage(cmd, subsystem, err.Error())
	}
	until, err := parseTimeFlag(cmd, "until")
	if err != nil {
		return usage(cmd, subsystem, err.Error())
	}
	sitemapResult, err := news.DiscoverSitemap(cmd.Context(), fetcher, sitemapURL, webfetch.SitemapWindow{
		PathPrefix: pathPrefix,
		Since:      since,
		Until:      until,
	})
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	result, err := clikit.NewSuccess(commandPath(cmd), map[string]any{
		"source":  sitemapURL,
		"entries": sitemapResult.Entries,
		"count":   len(sitemapResult.Entries),
		"skipped": sitemapResult.Skipped,
	})
	if err != nil {
		return err
	}
	return finish(cmd, result)
}

// parseTimeFlag reads flagName as RFC3339 or a bare YYYY-MM-DD date. An
// unset flag returns the zero time (no bound).
func parseTimeFlag(cmd *cobra.Command, flagName string) (time.Time, error) {
	raw, _ := cmd.Flags().GetString(flagName)
	if raw == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--%s must be RFC3339 or YYYY-MM-DD, got %q", flagName, raw)
}

func newNewsExtractCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "extract <url> [url...]",
		Short: "Extract article metadata (title, description, author, published date) for one or more URLs",
		Long: `Extracts each page's own <title>/<meta> tags verbatim -- nothing here is
inferred. One URL's failure or missing field does not stop the others: each
result carries its own error or missing list.`,
		Example: `  anthropic news extract https://www.anthropic.com/news/some-post
  anthropic news extract https://www.anthropic.com/news/a https://www.anthropic.com/news/b`,
		Args: cobra.MinimumNArgs(1),
		RunE: runNewsExtract,
	}
}

func runNewsExtract(cmd *cobra.Command, args []string) error {
	const subsystem = "news_extract"
	cfg, err := loadConfig(cmd)
	if err != nil {
		return fail(cmd, subsystem, err)
	}
	fetcher := webfetch.NewFetcher(cfg.Timeout)
	results := news.Extract(cmd.Context(), fetcher, args)

	failed := 0
	for _, r := range results {
		if r.Error != "" {
			failed++
		}
	}
	data := map[string]any{"results": results, "count": len(results)}
	if failed == 0 {
		result, err := clikit.NewSuccess(commandPath(cmd), data)
		if err != nil {
			return err
		}
		return finish(cmd, result)
	}
	if failed == len(results) {
		return fail(cmd, subsystem, fmt.Errorf("all %d url(s) failed to extract; see each result's error", failed))
	}
	caveat, err := clikit.NewCaveat(
		"caveats.news_extract.partial_failure",
		fmt.Sprintf("%d of %d url(s) failed to extract; see each result's error", failed, len(results)),
		clikit.Manual("check the failing url(s) directly, then re-run `"+cliout.Tool+" news extract` for just those"),
		nil,
	)
	if err != nil {
		return err
	}
	result, err := clikit.NewCaveats(commandPath(cmd), data, []clikit.Diagnostic{caveat})
	if err != nil {
		return err
	}
	return finish(cmd, result)
}
