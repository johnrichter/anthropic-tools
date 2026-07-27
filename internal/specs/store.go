package specs

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/johnrichter/claude-shared-tooling/go/fsx"
)

// filePerm is the permission a written document or rate-history file carries.
const filePerm = 0o644

// LoadDocument reads a specs document previously written by this package. A
// missing file is not an error: it returns (nil, nil), the expected shape of
// "no prior fetch to merge against".
func LoadDocument(path string) (*Document, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("specs: read %s: %w", path, err)
	}
	var doc Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("specs: parse %s: %w", path, err)
	}
	if doc.Model == nil {
		doc.Model = map[string]ModelEntry{}
	}
	return &doc, nil
}

// SaveDocument writes doc to path atomically, pretty-printed for reviewability.
func SaveDocument(path string, doc *Document) error {
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("specs: encode document: %w", err)
	}
	raw = append(raw, '\n')
	if err := fsx.WriteAtomic(path, raw, filePerm); err != nil {
		return fmt.Errorf("specs: write %s: %w", path, err)
	}
	return nil
}
