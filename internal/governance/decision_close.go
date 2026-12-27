package governance

import (
	"fmt"
	"reflect"

	"gopkg.in/yaml.v3"
)

// DecisionClosureRequest carries explicit operator review confirmations, not
// machine-inferred proof or compiler-completion assertions. The tool cannot
// establish normative correctness by searching prose or a stored status word.
// Contract: governance/governance-schema-v2.md §7.
type DecisionClosureRequest struct {
	ID                          DecisionID
	NormativeResolutionReviewed bool
	DocumentationSynchronized   bool
}

type DecisionClosurePreview struct {
	ID              DecisionID        `json:"id"`
	AlreadyArchived bool              `json:"already_archived"`
	Record          DecisionRecord    `json:"record"`
	Changes         []WorkspaceChange `json:"-"`
	Originals       []WorkspaceChange `json:"-"`
}

// PreviewDecisionClosure moves the complete source node in memory, retaining
// payload, status, references and comments. Only register membership changes;
// existing headers/high-water marks/dates stay verbatim in value. A missing
// archive may be created with this one known resolved record; no lost history
// is reconstructed. Actual writes require exclusive staging and publication.
// Contract: governance/governance-schema-v2.md §§7,9–10.
func (registers *DecisionRegisters) PreviewDecisionClosure(request DecisionClosureRequest) (DecisionClosurePreview, error) {
	if !request.NormativeResolutionReviewed || !request.DocumentationSynchronized {
		return DecisionClosurePreview{}, fmt.Errorf("closing a decision requires explicit review of normative resolution and synchronized owning rulebooks/governance")
	}
	lookup, err := registers.Lookup(request.ID)
	if err != nil {
		return DecisionClosurePreview{}, err
	}
	if lookup.Membership == DecisionUnknown {
		return DecisionClosurePreview{}, fmt.Errorf("decision %s is unknown; no archive record is invented", request.ID)
	}
	preview := DecisionClosurePreview{ID: request.ID, AlreadyArchived: lookup.Membership == DecisionArchived, Record: cloneRecord(*lookup.Record), Changes: []WorkspaceChange{}}
	if preview.AlreadyArchived {
		return preview, nil
	}
	active, err := ParseYAML(ActiveDecisionsPath, registers.active.data.Source)
	if err != nil {
		return DecisionClosurePreview{}, err
	}
	archiveSource := []byte(emptyDecisionArchive)
	if registers.archive != nil {
		archiveSource = registers.archive.data.Source
	}
	preview.Originals = []WorkspaceChange{{Path: ActiveDecisionsPath, Data: append([]byte{}, registers.active.data.Source...)}, {Path: ArchivedDecisionsPath}}
	if registers.archive != nil {
		preview.Originals[1].Data = append([]byte{}, registers.archive.data.Source...)
	}
	archive, err := ParseYAML(ArchivedDecisionsPath, archiveSource)
	if err != nil {
		return DecisionClosurePreview{}, err
	}
	from, to := mappingNodeValue(active.Root, "decisions"), mappingNodeValue(archive.Root, "decisions")
	var moved *yaml.Node
	for i, record := range from.Content {
		if mappingNodeValue(record, "id").Value == string(request.ID) {
			moved = record
			from.Content = append(from.Content[:i], from.Content[i+1:]...)
			break
		}
	}
	if moved == nil {
		return DecisionClosurePreview{}, fmt.Errorf("active source does not contain decision %s", request.ID)
	}
	to.Content = append(to.Content, moved)
	to.Style = 0
	for _, document := range []*SyntaxDocument{active, archive} {
		encoded, err := encodeYAMLDocument(document.Root)
		if err != nil {
			return DecisionClosurePreview{}, err
		}
		preview.Changes = append(preview.Changes, WorkspaceChange{Path: document.Path, Data: encoded})
	}
	after, err := parseDecisionRegisters(preview.Changes[0].Data, preview.Changes[1].Data, true)
	if err != nil {
		return DecisionClosurePreview{}, err
	}
	if err := registers.validateDecisionClosure(after, request.ID); err != nil {
		return DecisionClosurePreview{}, err
	}
	return preview, nil
}

// validateDecisionClosure independently checks the exact typed delta after
// serialization: remove one full record from active, append that identical
// record to the archive, preserve every other value and each list order.
// Contract: governance/governance-schema-v2.md §7, §10(3)–(5).
func (before *DecisionRegisters) validateDecisionClosure(after *DecisionRegisters, id DecisionID) error {
	expectedActive := before.active.Snapshot()
	index := -1
	for i, record := range expectedActive.Decisions {
		if record.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("closure source identity missing")
	}
	record := cloneRecord(expectedActive.Decisions[index])
	expectedActive.Decisions = append(expectedActive.Decisions[:index], expectedActive.Decisions[index+1:]...)
	archiveSource := []byte(emptyDecisionArchive)
	if before.archive != nil {
		archiveSource = before.archive.data.Source
	}
	archive, err := ParseDecisionRegister(ArchivedDecisionsPath, archiveSource)
	if err != nil {
		return err
	}
	expectedArchive := archive.Snapshot()
	expectedArchive.Decisions = append(expectedArchive.Decisions, record)
	actualActive, actualArchive := after.active.Snapshot(), after.archive.Snapshot()
	expectedActive.Source = nil
	expectedArchive.Source = nil
	actualActive.Source = nil
	actualArchive.Source = nil
	if !reflect.DeepEqual(expectedActive, actualActive) || !reflect.DeepEqual(expectedArchive, actualArchive) {
		return fmt.Errorf("closure changed a record, register metadata or unrelated decision")
	}
	return nil
}
