package governance

import (
	"bytes"

	"gopkg.in/yaml.v3"
)

// encodeYAMLDocument is the shared source-tree encoder for staged mutations.
// Typed semantic preservation is independently checked on the actual candidate.
// Contract: governance/governance-schema-v2.md §§2.1,7,10.
func encodeYAMLDocument(root *yaml.Node) ([]byte, error) {
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(root); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
