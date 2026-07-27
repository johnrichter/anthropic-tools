// Package rostercurrency compares Anthropic's currently published model set (as internal/specs
// discovers it) against the model roster (ai-shared-lib's schemas/model-roster/model-roster.json)
// read at a pinned git ref, and for every vendor-confirmed model the roster has no row for,
// builds a PROPOSED row valid against the roster's own JSON Schema.
//
// A field this package cannot source from a published page -- most notably cross_family_rank,
// the cross-family ordering rank -- is emitted as its schema-legal "not sourced" value (null, or
// an empty list where null is not an option) and never guessed. That state is designed to
// resolve to the roster's own "roster-stale" outcome in every downstream consumer, not to a
// plausible-looking default.
//
// This package never writes to the roster itself. Its two writes are a proposed-row report,
// for a human to review before manually committing to ai-shared-lib/schemas/, and a
// roster-stale finding opened in a feedback register naming that refresh action.
package rostercurrency
