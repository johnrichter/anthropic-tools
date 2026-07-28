// Package validateconform wires the validate-conform CLI onto ai-shared-lib's plugin-conform
// package: plugin-validation's Phase 2, the $0 no-model deterministic-conformance checks, run
// end to end and reported as this binary's own mandatory calibration-first gate -- a plugin that
// does not pass it must never reach Phase 3's metered behavioral matrix.
//
// It emits exactly one clikit record to stdout and exits with that record's code, the same
// contract every anthropic-tools CLI follows; cobra's own usage/error printing is silenced so it
// never competes with that one record.
package validateconform
