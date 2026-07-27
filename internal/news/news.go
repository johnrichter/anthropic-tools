// Package news discovers and extracts Anthropic news items by composing
// webfetch's sitemap, feed and article-metadata readers -- it adds no
// scraping of its own.
package news

import (
	"context"

	"github.com/johnrichter/claude-shared-tooling/go/webfetch"
)

// DiscoverFeed lists an RSS/Atom feed's entries.
func DiscoverFeed(ctx context.Context, f *webfetch.Fetcher, feedURL string) ([]webfetch.FeedEntry, error) {
	return f.FetchFeed(ctx, feedURL)
}

// DiscoverSitemap lists a sitemap's entries within window.
func DiscoverSitemap(ctx context.Context, f *webfetch.Fetcher, sitemapURL string, window webfetch.SitemapWindow) (webfetch.SitemapResult, error) {
	return f.FetchSitemap(ctx, sitemapURL, window)
}

// ExtractResult is one URL's article-metadata extraction outcome.
type ExtractResult struct {
	URL   string               `json:"url"`
	Meta  webfetch.ArticleMeta `json:"meta,omitempty"`
	Error string               `json:"error,omitempty"`
}

// Extract fetches article metadata for every url independently -- one url's
// failure does not stop the others from being attempted, and is reported
// alongside the ones that succeeded rather than aborting the whole request.
func Extract(ctx context.Context, f *webfetch.Fetcher, urls []string) []ExtractResult {
	results := make([]ExtractResult, 0, len(urls))
	for _, u := range urls {
		meta, err := f.FetchArticleMeta(ctx, u)
		if err != nil {
			results = append(results, ExtractResult{URL: u, Error: err.Error()})
			continue
		}
		results = append(results, ExtractResult{URL: u, Meta: meta})
	}
	return results
}
