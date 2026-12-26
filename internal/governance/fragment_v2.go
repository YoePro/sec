package governance

import (
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

// FragmentHeader is a typed header snapshot. Integration bodies are explicitly
// outside this validation stage; no scope, prefix or counter is guessed for
// standalone input, and no global validation is implied by header success.
// Contract: governance/governance-schema-v2.md §§2.2,3.3,6.1,9.
type FragmentHeader struct {
	SchemaVersion          SchemaVersion
	SchemaInherited        bool
	Area, Purpose          string
	TargetVersion          *Version
	EffectiveTargetVersion *Version
	IntegrationCount       int
}

func (header *FragmentHeader) Coverage() Coverage {
	if header == nil {
		return ""
	}
	return FragmentHeaderOnly
}

// ParseV2FragmentHeader enforces the closed root and explicit/index-inherited
// schema and target defaults. A v1 fragment must still use its own v1 adapter.
// Contract: governance/governance-schema-v2.md §§2.2,3.3,6.1,9.
func ParseV2FragmentHeader(file string, source []byte, index *Index) (*FragmentHeader, error) {
	doc, err := loadV2Fragment(file, source, index)
	if err != nil {
		return nil, err
	}
	return parseV2FragmentHeader(doc, index)
}

func loadV2Fragment(file string, source []byte, index *Index) (*Document, error) {
	context := SchemaVersion(0)
	if index != nil {
		if index.data.SchemaVersion != SchemaV2 || index.data.DefaultTargetVersion.text == "" {
			return nil, nodeError(file, nil, "index", "requires a locally validated v2 index context")
		}
		context = index.data.SchemaVersion
	}
	doc, err := LoadDocument(file, source, FragmentDocument, context)
	if err != nil {
		return nil, err
	}
	if doc.Version != SchemaV2 {
		return nil, nodeError(file, doc.Syntax.Root, "schema_version", "this local model requires schema version 2; v1 needs its compatible adapter")
	}
	return doc, nil
}

func parseV2FragmentHeader(doc *Document, index *Index) (*FragmentHeader, error) {
	file := doc.Syntax.Path
	fields, err := closedObject(file, doc.Syntax.Root, "", []string{"schema_version", "area", "purpose", "target_version", "integrations"}, []string{"area", "purpose", "integrations"})
	if err != nil {
		return nil, err
	}
	header := &FragmentHeader{SchemaVersion: SchemaV2, SchemaInherited: doc.InheritedVersion}
	if header.Area, err = readText(file, fields["area"], "area", true); err != nil {
		return nil, err
	}
	if header.Purpose, err = readText(file, fields["purpose"], "purpose", true); err != nil {
		return nil, err
	}
	if node := fields["target_version"]; node != nil {
		version, err := readVersion(file, node, "target_version")
		if err != nil {
			return nil, err
		}
		header.TargetVersion = &version
	}
	target, targetErr := ResolveEffectiveTarget(WorkPoint{}, Integration{}, *header, index)
	if targetErr == nil {
		header.EffectiveTargetVersion = clonePointer(&target.Version)
	} else if !errors.Is(targetErr, ErrTargetUnavailable) {
		return nil, targetErr
	}
	list := fields["integrations"]
	if list.Kind != yaml.SequenceNode || list.ShortTag() != "!!seq" {
		return nil, nodeError(file, list, "integrations", "must be a sequence of integrations")
	}
	for i, node := range list.Content {
		if node.Kind != yaml.MappingNode {
			return nil, nodeError(file, node, fmt.Sprintf("integrations[%d]", i+1), "each integration must be a mapping")
		}
	}
	header.IntegrationCount = len(list.Content)
	return header, nil
}
