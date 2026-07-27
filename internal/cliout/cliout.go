// Package cliout turns this CLI's outcomes into the one normalized record
// every command writes to stdout, and the exit code that pairs with it.
package cliout

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"

	"github.com/johnrichter/anthropic-tools/internal/specs"
)

// Tool is this CLI's own name: command[0] of every record.
const Tool = "anthropic"

// maxLine is the longest single-line message a diagnostic may carry.
const maxLine = 4096

// OneLine collapses a multi-line message into the single bounded line a
// diagnostic requires, so an underlying error's own formatting never
// invalidates the record carrying it.
func OneLine(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ")), " ")
	if s == "" {
		return "unspecified error"
	}
	if len(s) > maxLine {
		return s[:maxLine-3] + "..."
	}
	return s
}

// Usage builds a class-50 result for an invocation this command rejects
// before attempting anything -- a flag combination or value it does not
// accept.
func Usage(command []string, subsystem, message string) (*clikit.Result, error) {
	diag, err := clikit.NewError(
		"usage."+codeSuffix(subsystem)+".invalid_invocation",
		OneLine(message),
		clikit.Manual("run `"+Tool+" "+strings.Join(command[1:], " ")+" --help` for valid flags and usage"),
		nil,
	)
	if err != nil {
		return nil, err
	}
	return clikit.NewUsage(command, nil, []clikit.Diagnostic{diag}, nil)
}

// Failure builds the record for an error a command could not complete
// through. subsystem names the layer that raised it, so the diagnostic code
// says where to look.
func Failure(command []string, subsystem string, err error) (*clikit.Result, error) {
	status, code, triage := classify(command, subsystem, err)
	diag, buildErr := clikit.NewError(code, OneLine(err.Error()), triage, nil)
	if buildErr != nil {
		return nil, buildErr
	}
	errs := []clikit.Diagnostic{diag}
	switch status {
	case clikit.StatusPreconditionUnmet:
		return clikit.NewPreconditionUnmet(command, nil, errs, nil)
	case clikit.StatusNotFound:
		return clikit.NewNotFound(command, nil, errs, nil)
	case clikit.StatusConflict:
		return clikit.NewConflict(command, nil, errs, nil)
	case clikit.StatusTransient:
		return clikit.NewTransient(command, nil, errs, nil)
	case clikit.StatusPermission:
		return clikit.NewPermission(command, nil, errs, nil)
	case clikit.StatusUsage:
		return clikit.NewUsage(command, nil, errs, nil)
	default:
		return clikit.NewInternal(command, nil, errs, nil)
	}
}

// classify picks the outcome class, diagnostic code and triage for an error
// this command's own logic raised.
func classify(command []string, subsystem string, err error) (clikit.Status, string, clikit.Triage) {
	if errors.Is(err, errNotFound) {
		return clikit.StatusNotFound,
			"not_found." + codeSuffix(subsystem) + ".missing",
			clikit.Manual("create the named input first, then re-run")
	}
	if errors.Is(err, specs.ErrDateExists) {
		return clikit.StatusConflict,
			"conflict." + codeSuffix(subsystem) + ".date_exists",
			clikit.Manual("choose a different --as-of date; the rate history is append-only and never overwrites an existing entry")
	}
	if errors.Is(err, specs.ErrPricingTableNotFound) {
		return clikit.StatusPreconditionUnmet,
			"precondition_unmet." + codeSuffix(subsystem) + ".page_structure_changed",
			clikit.Manual("the pricing page no longer matches the table shape this tool parses; file an issue so the parser can be updated")
	}
	var httpErr *specs.HTTPStatusError
	if errors.As(err, &httpErr) {
		switch {
		case httpErr.StatusCode == http.StatusNotFound:
			return clikit.StatusNotFound,
				"not_found." + codeSuffix(subsystem) + ".page_not_found",
				clikit.Manual("the configured URL no longer resolves; pass the current page URL via the matching --*-url flag")
		case httpErr.StatusCode == http.StatusUnauthorized || httpErr.StatusCode == http.StatusForbidden:
			return clikit.StatusPermission,
				"permission." + codeSuffix(subsystem) + ".denied",
				clikit.Manual("access to the vendor page was refused; check network or proxy access and retry")
		case httpErr.StatusCode == http.StatusTooManyRequests || httpErr.StatusCode >= 500:
			return clikit.StatusTransient,
				"transient." + codeSuffix(subsystem) + ".upstream_unavailable",
				clikit.ReinvokeAfter(30, command...)
		default:
			return clikit.StatusUsage,
				"usage." + codeSuffix(subsystem) + ".unexpected_status",
				clikit.Manual("check the configured URL is correct")
		}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return clikit.StatusTransient,
			"transient." + codeSuffix(subsystem) + ".network",
			clikit.ReinvokeAfter(30, command...)
	}
	return clikit.StatusInternal,
		"internal." + codeSuffix(subsystem) + ".failed",
		clikit.Manual("re-run; if this persists, file an issue with the record above")
}

// NotFound wraps err so Failure reports it as not-found rather than internal.
func NotFound(err error) error { return fmt.Errorf("%w: %w", errNotFound, err) }

var errNotFound = errors.New("not found")

// codeSuffix renders a name as the lowercase, underscore-joined segment a
// diagnostic code allows.
func codeSuffix(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	for strings.Contains(out, "__") {
		out = strings.ReplaceAll(out, "__", "_")
	}
	if out == "" {
		return "unspecified"
	}
	return out
}
