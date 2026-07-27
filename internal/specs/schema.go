package specs

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/johnrichter/claude-shared-tooling/go/clikit"
	shschema "github.com/johnrichter/claude-shared-tooling/go/schema"
)

//go:embed schema/specs-document.schema.json
var documentSchemaJSON []byte

//go:embed schema/rate-history.schema.json
var rateHistorySchemaJSON []byte

var (
	documentSchema    *shschema.Schema
	rateHistorySchema *shschema.Schema
)

func init() {
	var err error
	documentSchema, err = shschema.Compile("anthropic-tools/specs-document", documentSchemaJSON)
	if err != nil {
		panic(fmt.Sprintf("specs: compile embedded specs-document schema: %v", err))
	}
	rateHistorySchema, err = shschema.Compile("anthropic-tools/rate-history", rateHistorySchemaJSON)
	if err != nil {
		panic(fmt.Sprintf("specs: compile embedded rate-history schema: %v", err))
	}
}

// ValidateDocument checks doc against the embedded specs-document schema.
func ValidateDocument(doc *Document) ([]clikit.Diagnostic, error) {
	generic, err := toGeneric(doc)
	if err != nil {
		return nil, err
	}
	return shschema.Validate(documentSchema, generic)
}

// ValidateRateHistory checks h against the embedded rate-history schema.
func ValidateRateHistory(h *RateHistory) ([]clikit.Diagnostic, error) {
	generic, err := toGeneric(h)
	if err != nil {
		return nil, err
	}
	return shschema.Validate(rateHistorySchema, generic)
}

// toGeneric round-trips v through JSON so the schema validator sees a plain
// decoded tree (map[string]any, []any, leaves) rather than a typed Go value.
func toGeneric(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("specs: encode for validation: %w", err)
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("specs: decode for validation: %w", err)
	}
	return generic, nil
}
