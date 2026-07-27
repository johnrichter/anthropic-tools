package cliout

import (
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
)

// WatchTool is the watch daemon's own name: command[0] of every record it
// emits. Distinct from Tool because this repo ships two binaries sharing
// this package's record-building conventions.
const WatchTool = "watch"

// WatchUsage builds a class-50 result for a watch invocation this command
// rejects before attempting anything.
func WatchUsage(command []string, subsystem, message string) (*clikit.Result, error) {
	diag, err := clikit.NewError(
		"usage."+codeSuffix(subsystem)+".invalid_invocation",
		OneLine(message),
		clikit.Manual("run `"+WatchTool+" "+strings.Join(command[1:], " ")+" --help` for valid flags and usage"),
		nil,
	)
	if err != nil {
		return nil, err
	}
	return clikit.NewUsage(command, nil, []clikit.Diagnostic{diag}, nil)
}

// WatchFailure builds the record for an error a watch command could not
// complete through. subsystem names the layer that raised it.
func WatchFailure(command []string, subsystem string, err error) (*clikit.Result, error) {
	status, code, triage := classifyWatch(command, subsystem, err)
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

// classifyWatch picks the outcome class, diagnostic code and triage for an
// error a watch command's own logic raised. It covers the failure shapes
// this binary actually produces (missing transcript root, a store it cannot
// open, a stale or absent daemon) rather than the vendor-fetch taxonomy
// classify (cliout.go) builds for the anthropic surface.
func classifyWatch(command []string, subsystem string, err error) (clikit.Status, string, clikit.Triage) {
	if errors.Is(err, errNotFound) || errors.Is(err, os.ErrNotExist) {
		return clikit.StatusNotFound,
			"not_found." + codeSuffix(subsystem) + ".missing",
			clikit.Manual("check the configured path exists, then re-run")
	}
	if errors.Is(err, errAlreadyRunning) {
		return clikit.StatusConflict,
			"conflict." + codeSuffix(subsystem) + ".already_running",
			clikit.Manual("watch is already running; run `" + WatchTool + " status` to see its pid, or `" + WatchTool + " stop` first")
	}
	if errors.Is(err, errNotRunning) {
		return clikit.StatusPreconditionUnmet,
			"precondition_unmet." + codeSuffix(subsystem) + ".not_running",
			clikit.Manual("run `" + WatchTool + " start` first")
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

// errAlreadyRunning marks an error as "a live watch daemon is already
// running" -- WatchFailure reports it as a conflict rather than internal.
var errAlreadyRunning = errors.New("watch: already running")

// errNotRunning marks an error as "no watch daemon is running" -- WatchFailure
// reports it as a precondition-unmet rather than internal.
var errNotRunning = errors.New("watch: not running")

// AlreadyRunning wraps err so WatchFailure reports it as a running-instance
// conflict.
func AlreadyRunning(err error) error { return errors.Join(errAlreadyRunning, err) }

// NotRunning wraps err so WatchFailure reports it as no-instance-running.
func NotRunning(err error) error { return errors.Join(errNotRunning, err) }
