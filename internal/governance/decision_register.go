package governance

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

const ActiveDecisionsPath = "missing-decisions.yaml"
const ArchivedDecisionsPath = "implemented-decisions.yaml"

// DecisionRecord models the actual reviewed schema-1 record, not a work point.
// Classification and stored status are verbatim text: architectural and
// decided-implementation-pending must not be rejected by an invented enum.
// Unknown fields fail explicitly instead of being silently dropped.
// Contract: governance/governance-schema-v2.md §7;
// governance/yamlstatus-v2-register-audit.md — Decision register.
type DecisionRecord struct {
	ID   DecisionID `yaml:"id" json:"id" gov:"required"`
	Area string     `yaml:"area" json:"area" gov:"required"`
	// Version is optional authored decision metadata, not point target/version
	// inheritance and not evidence that an active decision is closed.
	Version        *string  `yaml:"version,omitempty" json:"version,omitempty"`
	Rulebooks      []string `yaml:"rulebooks" json:"rulebooks" gov:"required"`
	Description    string   `yaml:"description" json:"description" gov:"required"`
	Classification string   `yaml:"classification" json:"classification" gov:"required"`
	Status         string   `yaml:"status" json:"status" gov:"required"`
}

type DecisionClassification struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}
type DecisionRegisterSnapshot struct {
	File                string                   `json:"file"`
	SchemaVersion       int                      `json:"schema_version"`
	Updated             *string                  `json:"updated,omitempty"`
	LastID              *DecisionID              `json:"last_id,omitempty"`
	Purpose             *string                  `json:"purpose,omitempty"`
	ClassificationScale []DecisionClassification `json:"classification_scale,omitempty"`
	Decisions           []DecisionRecord         `json:"decisions"`
	Source              []byte                   `json:"-"`
}

type DecisionRegister struct {
	data    DecisionRegisterSnapshot
	idLines []int
}

func (register *DecisionRegister) Snapshot() DecisionRegisterSnapshot {
	return cloneRecord(register.data)
}

// DecisionIdentities is the deliberately narrow compatibility projection used
// by the existing -md wording audit. It accepts historical minimal records and
// does not infer schema, closure, archive membership or implementation state.
// The full register reader separately requires the actual schema-1 contract.
// Contract: governance/governance-schema-v2.md §7; cmd/yamlstatus/IDEAS.md §5.
func DecisionIdentities(file string, source []byte) ([]DecisionID, error) {
	document, err := ParseYAML(file, source)
	if err != nil {
		return nil, err
	}
	if document.Root.Kind != yaml.MappingNode {
		return nil, nodeError(file, document.Root, "decisions", "decisions must be a list")
	}
	return decisionIdentities(file, mappingNodeValue(document.Root, "decisions"))
}
func decisionIdentities(file string, list *yaml.Node) ([]DecisionID, error) {
	if list == nil || list.Kind != yaml.SequenceNode {
		return nil, nodeError(file, list, "decisions", "decisions must be a list")
	}
	result := []DecisionID{}
	seen := map[DecisionID]bool{}
	for _, record := range list.Content {
		id := mappingNodeValue(record, "id")
		if record.Kind != yaml.MappingNode || id == nil || id.Kind != yaml.ScalarNode || id.ShortTag() != "!!str" || !decisionPattern.MatchString(id.Value) {
			return nil, nodeError(file, record, "id", "invalid decision ID")
		}
		identity := DecisionID(id.Value)
		if seen[identity] {
			return nil, nodeError(file, id, "id", fmt.Sprintf("duplicate decision ID %s", identity))
		}
		seen[identity] = true
		result = append(result, identity)
	}
	return result, nil
}

// ParseDecisionRegister preserves the complete reviewed fields and original
// bytes. Unknown records, dates and last_id are never fabricated, normalized
// from prose, or renumbered from a current maximum. No enum is derived from
// classification_scale: the actual register contains architectural without it.
// Contract: governance/governance-schema-v2.md §7; V2-03 register audit.
func ParseDecisionRegister(file string, source []byte) (*DecisionRegister, error) {
	document, err := ParseYAML(file, source)
	if err != nil {
		return nil, err
	}
	fields, err := closedObject(file, document.Root, "", []string{"schema_version", "updated", "last_id", "purpose", "classification_scale", "decisions"}, []string{"schema_version", "decisions"})
	if err != nil {
		return nil, err
	}
	version := fields["schema_version"]
	var number int
	if version.Kind != yaml.ScalarNode || version.ShortTag() != "!!int" || version.Decode(&number) != nil || number != 1 {
		return nil, nodeError(file, version, "schema_version", "decision register requires integer schema_version 1")
	}
	if _, err := decisionIdentities(file, fields["decisions"]); err != nil {
		return nil, err
	}
	decisions, err := decodeRecord[[]DecisionRecord](file, fields["decisions"], "decisions")
	if err != nil {
		return nil, err
	}
	data := DecisionRegisterSnapshot{File: file, SchemaVersion: 1, Decisions: decisions, Source: append([]byte{}, source...)}
	if node := fields["updated"]; node != nil {
		value, err := readDate(file, node, "updated")
		if err != nil {
			return nil, err
		}
		text := value.String()
		data.Updated = &text
	}
	if node := fields["last_id"]; node != nil {
		id, err := decodeRecord[DecisionID](file, node, "last_id")
		if err != nil {
			return nil, err
		}
		data.LastID = &id
	}
	if node := fields["purpose"]; node != nil {
		value, err := readText(file, node, "purpose", true)
		if err != nil {
			return nil, err
		}
		data.Purpose = &value
	}
	if node := fields["classification_scale"]; node != nil {
		if node.Kind != yaml.MappingNode {
			return nil, nodeError(file, node, "classification_scale", "must be a mapping of text classifications to text meanings")
		}
		data.ClassificationScale = []DecisionClassification{}
		for i := 0; i < len(node.Content); i += 2 {
			name, err := readText(file, node.Content[i], "classification_scale", true)
			if err != nil {
				return nil, err
			}
			description, err := readText(file, node.Content[i+1], "classification_scale."+name, true)
			if err != nil {
				return nil, err
			}
			data.ClassificationScale = append(data.ClassificationScale, DecisionClassification{Name: name, Description: description})
		}
	}
	lines := make([]int, len(decisions))
	for i, record := range fields["decisions"].Content {
		lines[i] = mappingNodeValue(record, "id").Line
	}
	return &DecisionRegister{data: data, idLines: lines}, nil
}

// DecisionRegisters retains register membership independently of stored status.
// Missing archive is explicit missing history, never evidence of closure.
type DecisionRegisters struct{ active, archive *DecisionRegister }
type DecisionRegistersSnapshot struct {
	Active         DecisionRegisterSnapshot  `json:"active"`
	Archive        *DecisionRegisterSnapshot `json:"archive"`
	ArchivePresent bool                      `json:"archive_present"`
}

func (registers *DecisionRegisters) Snapshot() DecisionRegistersSnapshot {
	result := DecisionRegistersSnapshot{Active: registers.active.Snapshot(), ArchivePresent: registers.archive != nil}
	if registers.archive != nil {
		archive := registers.archive.Snapshot()
		result.Archive = &archive
	}
	return result
}
func parseDecisionRegisters(active, archive []byte, archivePresent bool) (*DecisionRegisters, error) {
	first, err := ParseDecisionRegister(ActiveDecisionsPath, active)
	if err != nil {
		return nil, err
	}
	result := &DecisionRegisters{active: first}
	if !archivePresent {
		return result, nil
	}
	second, err := ParseDecisionRegister(ArchivedDecisionsPath, archive)
	if err != nil {
		return nil, err
	}
	result.archive = second
	seen := map[DecisionID]int{}
	for i, record := range first.data.Decisions {
		seen[record.ID] = first.idLines[i]
	}
	for i, record := range second.data.Decisions {
		if line, exists := seen[record.ID]; exists {
			return nil, &Diagnostic{File: ArchivedDecisionsPath, Line: second.idLines[i], Field: fmt.Sprintf("decisions[%d].id", i+1), Message: fmt.Sprintf("decision ID %s also exists in %s:%d", record.ID, ActiveDecisionsPath, line)}
		}
	}
	return result, nil
}

const DecisionRegistersOnly Coverage = "decision-registers-only"

// Coverage identifies the paired schema/identity boundary, not closure or readiness.
func (registers *DecisionRegisters) Coverage() Coverage {
	if registers == nil || registers.active == nil {
		return ""
	}
	return DecisionRegistersOnly
}
