// Package validatecompliance wires the validate-compliance CLI onto ai-shared-lib's compliance
// package: the measurement half of the invariant registry's rung-4 advisories.
//
// `measure` feeds an already-run mechanism check's declared-vs-actual results into the registry,
// writing every touched entry's measured rate and status back, and hands a below-floor rate off
// to release-transaction's pause hook as a release-pause-register entry plus a feedback-register
// defect naming the owner. `check-unmeasured` asks the same question at an owner's release: any
// rung-4 entry still declared-unmeasured there opens its own defect, never a pass.
//
// A below-floor or still-unmeasured finding is this command's own successful, complete output --
// never a reason to fail its own exit code. Grading a probabilistic compliance rate at build time
// is exactly what rung 4 is not for; the gate that actually refuses anything is release-
// transaction's, reading the pause register this command writes, at the owner's next release.
// Only a harness-level failure (an unreadable registry, a malformed or single-shot results
// document, an I/O failure) is a failure this command's own exit code reflects.
//
// It emits exactly one clikit record to stdout and exits with that record's code, the same
// contract every anthropic-tools CLI follows; cobra's own usage/error printing is silenced so it
// never competes with that one record.
package validatecompliance
