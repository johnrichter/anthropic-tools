package cliout

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"

	"github.com/johnrichter/anthropic-tools/internal/specs"
)

func TestOneLine_CollapsesMultilineAndTrims(t *testing.T) {
	got := OneLine("line one\nline   two\t\tline three\n")
	want := "line one line two line three"
	if got != want {
		t.Errorf("OneLine = %q, want %q", got, want)
	}
}

func TestOneLine_EmptyBecomesUnspecified(t *testing.T) {
	if got := OneLine(""); got != "unspecified error" {
		t.Errorf("OneLine(\"\") = %q, want %q", got, "unspecified error")
	}
	if got := OneLine("   \n\t "); got != "unspecified error" {
		t.Errorf("OneLine(whitespace) = %q, want %q", got, "unspecified error")
	}
}

func TestOneLine_TruncatesOverlongMessage(t *testing.T) {
	long := strings.Repeat("a", maxLine+500)
	got := OneLine(long)
	if len(got) != maxLine {
		t.Fatalf("OneLine did not bound length: got %d, want %d", len(got), maxLine)
	}
	if !strings.HasSuffix(got, "...") {
		t.Errorf("truncated message must end with an ellipsis marker, got suffix %q", got[len(got)-10:])
	}
}

func TestFailure_DateExists_IsConflictWithActionableTriage(t *testing.T) {
	result, err := Failure([]string{"anthropic", "specs", "rate-history", "append"}, "rate_history_append", specs.ErrDateExists)
	if err != nil {
		t.Fatalf("Failure: %v", err)
	}
	if result.Status != clikit.StatusConflict {
		t.Fatalf("status = %v, want %v", result.Status, clikit.StatusConflict)
	}
	if result.ExitCode != 41 {
		t.Fatalf("exit code = %d, want 41", result.ExitCode)
	}
}

func TestFailure_PricingTableNotFound_IsPreconditionUnmet(t *testing.T) {
	result, err := Failure([]string{"anthropic", "specs", "fetch"}, "specs_fetch", specs.ErrPricingTableNotFound)
	if err != nil {
		t.Fatalf("Failure: %v", err)
	}
	if result.Status != clikit.StatusPreconditionUnmet {
		t.Fatalf("status = %v, want %v", result.Status, clikit.StatusPreconditionUnmet)
	}
}

func TestFailure_HTTPStatus_ClassifiesByCode(t *testing.T) {
	cases := []struct {
		code int
		want clikit.Status
	}{
		{404, clikit.StatusNotFound},
		{401, clikit.StatusPermission},
		{403, clikit.StatusPermission},
		{429, clikit.StatusTransient},
		{500, clikit.StatusTransient},
		{503, clikit.StatusTransient},
		{418, clikit.StatusUsage}, // an unmapped status this tool has no specific handling for
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%d", c.code), func(t *testing.T) {
			err := &specs.HTTPStatusError{URL: "https://x.test", StatusCode: c.code}
			result, buildErr := Failure([]string{"anthropic", "specs", "fetch"}, "specs_fetch", err)
			if buildErr != nil {
				t.Fatalf("Failure: %v", buildErr)
			}
			if result.Status != c.want {
				t.Errorf("HTTP %d: status = %v, want %v", c.code, result.Status, c.want)
			}
		})
	}
}

func TestFailure_NetworkError_IsTransient(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://x.test", Err: errors.New("connection refused")}
	result, buildErr := Failure([]string{"anthropic", "specs", "fetch"}, "specs_fetch", err)
	if buildErr != nil {
		t.Fatalf("Failure: %v", buildErr)
	}
	if result.Status != clikit.StatusTransient {
		t.Fatalf("status = %v, want %v", result.Status, clikit.StatusTransient)
	}
}

func TestFailure_UnrecognizedError_IsInternal(t *testing.T) {
	result, err := Failure([]string{"anthropic", "specs", "fetch"}, "specs_fetch", errors.New("something this classifier has never seen"))
	if err != nil {
		t.Fatalf("Failure: %v", err)
	}
	if result.Status != clikit.StatusInternal {
		t.Fatalf("status = %v, want %v", result.Status, clikit.StatusInternal)
	}
	if result.ExitCode != 90 {
		t.Fatalf("exit code = %d, want 90", result.ExitCode)
	}
}

func TestFailure_NotFoundWrapper_IsNotFound(t *testing.T) {
	err := NotFound(errors.New("no specs document at path"))
	result, buildErr := Failure([]string{"anthropic", "specs", "rate-history", "append"}, "rate_history_append", err)
	if buildErr != nil {
		t.Fatalf("Failure: %v", buildErr)
	}
	if result.Status != clikit.StatusNotFound {
		t.Fatalf("status = %v, want %v", result.Status, clikit.StatusNotFound)
	}
	if result.ExitCode != 40 {
		t.Fatalf("exit code = %d, want 40", result.ExitCode)
	}
}

func TestUsage_BuildsUsageRecordWithHelpTriage(t *testing.T) {
	result, err := Usage([]string{"anthropic", "news", "discover"}, "news_discover", "one of --sitemap-url or --feed-url is required")
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if result.Status != clikit.StatusUsage {
		t.Fatalf("status = %v, want %v", result.Status, clikit.StatusUsage)
	}
	if result.ExitCode != 50 {
		t.Fatalf("exit code = %d, want 50", result.ExitCode)
	}
}

func TestCodeSuffix_NormalizesAndCollapsesSeparators(t *testing.T) {
	cases := map[string]string{
		"rate_history_append": "rate_history_append",
		"Specs Fetch!!":       "specs_fetch",
		"--weird--input--":    "weird_input",
		"":                    "unspecified",
		"   ":                 "unspecified",
	}
	for in, want := range cases {
		if got := codeSuffix(in); got != want {
			t.Errorf("codeSuffix(%q) = %q, want %q", in, got, want)
		}
	}
}
