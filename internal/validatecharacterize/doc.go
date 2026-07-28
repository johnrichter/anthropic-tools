// Package validatecharacterize wires the validate-characterize CLI onto ai-shared-lib's
// characterize package: an agent-driven, metered read of one plugin's own files that produces a
// capability manifest, then a check of that manifest against the same schema a downstream
// consumer validates against, in one invocation.
//
// It emits exactly one clikit record to stdout and exits with that record's code, the same
// contract every anthropic-tools CLI follows; cobra's own usage/error printing is silenced so it
// never competes with that one record.
package validatecharacterize
