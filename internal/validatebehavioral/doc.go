// Package validatebehavioral wires the validate-behavioral CLI onto ai-shared-lib's
// plugin-behavioral package: plugin-validation's Phase 3, the metered behavioral matrix, run end
// to end against a caller-authored case file.
//
// This binary re-runs Phase 2's deterministic-conformance checks (ai-shared-lib's plugin-conform)
// inline and calls its own Calibrate before anything metered runs, carrying the result straight
// into plugin_behavioral.Options.Calibration -- the two phases stay independent packages, wired
// together only here, the same layering plugin-behavioral's own doc.go describes.
//
// It emits exactly one clikit record to stdout and exits with that record's code, the same
// contract every anthropic-tools CLI follows; cobra's own usage/error printing is silenced so it
// never competes with that one record. A behavioral case's own honored/violated/inconclusive
// verdict is never what decides this command's exit code -- those verdicts are probabilistic and
// reported as data, not a build-acceptance bar; only a harness-level refusal (calibration
// blocked, no live opt-in, the plugin inactive, an unpinned Claude Code version) is a failure this
// command's own exit code reflects.
package validatebehavioral
