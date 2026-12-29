package governance

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

type DecisionChangeRequest struct {
	Operation string
	ID        DecisionID
	Record    DecisionRecord
}
type DecisionChangePreview struct {
	Operation string            `json:"operation"`
	ID        DecisionID        `json:"id"`
	Record    DecisionRecord    `json:"record"`
	Unchanged bool              `json:"unchanged"`
	Changes   []WorkspaceChange `json:"-"`
	Originals []WorkspaceChange `json:"-"`
}

// PreviewDecisionChange permits full-record add or active-only edit. Identity is
// immutable on edit; add requires an explicit ID beyond the existing high-water
// mark and every known identity/marker. Missing last_id is never guessed from
// gaps or present records. No archived history is rewritten or implicitly closed.
// Contract: governance/governance-schema-v2.md §7; V2-03 register audit.
func (registers *DecisionRegisters) PreviewDecisionChange(request DecisionChangeRequest) (DecisionChangePreview, error) {
	if registers.Coverage() != DecisionRegistersOnly {
		return DecisionChangePreview{}, fmt.Errorf("validated decision registers are required")
	}
	if request.Operation != "add" && request.Operation != "edit" {
		return DecisionChangePreview{}, fmt.Errorf("expected add or edit")
	}
	if request.ID != request.Record.ID {
		return DecisionChangePreview{}, fmt.Errorf("decision identity is immutable; request and record IDs must agree")
	}
	var node yaml.Node
	if err := node.Encode(cloneRecord(request.Record)); err != nil {
		return DecisionChangePreview{}, err
	}
	record, err := decodeRecord[DecisionRecord](ActiveDecisionsPath, &node, "decision")
	if err != nil {
		return DecisionChangePreview{}, err
	}
	lookup, err := registers.Lookup(request.ID)
	if err != nil {
		return DecisionChangePreview{}, err
	}
	if request.Operation == "add" {
		if lookup.Membership != DecisionUnknown {
			return DecisionChangePreview{}, fmt.Errorf("decision %s already exists in %s", request.ID, lookup.File)
		}
		if err := registers.validateNewDecisionID(request.ID); err != nil {
			return DecisionChangePreview{}, err
		}
	} else if lookup.Membership != DecisionActive {
		return DecisionChangePreview{}, fmt.Errorf("edit requires an active decision; %s is %s", request.ID, lookup.Membership)
	}
	preview := DecisionChangePreview{Operation: request.Operation, ID: request.ID, Record: record, Changes: []WorkspaceChange{}, Originals: []WorkspaceChange{}}
	if request.Operation == "edit" && reflect.DeepEqual(record, *lookup.Record) {
		preview.Unchanged = true
		return preview, nil
	}
	document, err := ParseYAML(ActiveDecisionsPath, registers.active.data.Source)
	if err != nil {
		return DecisionChangePreview{}, err
	}
	expected := registers.active.Snapshot()
	list := mappingNodeValue(document.Root, "decisions")
	if request.Operation == "add" {
		list.Content = append(list.Content, &node)
		list.Style = 0
		last := mappingNodeValue(document.Root, "last_id")
		last.Value = string(request.ID)
		id := request.ID
		expected.LastID = &id
		expected.Decisions = append(expected.Decisions, record)
	} else {
		for i, old := range expected.Decisions {
			if old.ID == request.ID {
				mergeDecisionEdit(list.Content[i], &node, old, record)
				expected.Decisions[i] = record
				break
			}
		}
	}
	encoded, err := encodeYAMLDocument(document.Root)
	if err != nil {
		return DecisionChangePreview{}, err
	}
	var archive []byte
	if registers.archive != nil {
		archive = registers.archive.data.Source
	}
	after, err := parseDecisionRegisters(encoded, archive, registers.archive != nil)
	if err != nil {
		return DecisionChangePreview{}, err
	}
	if err := registers.validateDecisionChange(after, expected); err != nil {
		return DecisionChangePreview{}, err
	}
	preview.Originals = []WorkspaceChange{{Path: ActiveDecisionsPath, Data: append([]byte{}, registers.active.data.Source...)}}
	preview.Changes = []WorkspaceChange{{Path: ActiveDecisionsPath, Data: encoded}}
	return preview, nil
}

func decisionNumber(id DecisionID) string {
	value := strings.TrimLeft(strings.TrimPrefix(string(id), "MD-"), "0")
	if value == "" {
		return "0"
	}
	return value
}
func decisionNumberGreater(a, b DecisionID) bool {
	left, right := decisionNumber(a), decisionNumber(b)
	if len(left) != len(right) {
		return len(left) > len(right)
	}
	return left > right
}
func (registers *DecisionRegisters) validateNewDecisionID(id DecisionID) error {
	if registers.active.data.LastID == nil {
		return fmt.Errorf("add requires the reviewed active last_id high-water mark; it is not inferred from present IDs")
	}
	for _, source := range []*DecisionRegister{registers.active, registers.archive} {
		if source == nil {
			continue
		}
		if source.data.LastID != nil && !decisionNumberGreater(id, *source.data.LastID) {
			return fmt.Errorf("new decision %s must advance existing last_id %s; IDs/gaps are not recycled", id, *source.data.LastID)
		}
		for _, record := range source.data.Decisions {
			if !decisionNumberGreater(id, record.ID) {
				return fmt.Errorf("new decision %s must exceed known identity %s", id, record.ID)
			}
		}
	}
	return nil
}

// mergeDecisionEdit preserves existing nodes/comments/styles for unchanged
// fields. Changed fields retain attached field comments and matching reference
// nodes; removing a reference remains an explicit authored edit.
func mergeDecisionEdit(target, replacement *yaml.Node, before, after DecisionRecord) {
	oldValues := map[string]any{"id": before.ID, "area": before.Area, "version": before.Version, "rulebooks": before.Rulebooks, "description": before.Description, "classification": before.Classification, "status": before.Status}
	newValues := map[string]any{"id": after.ID, "area": after.Area, "version": after.Version, "rulebooks": after.Rulebooks, "description": after.Description, "classification": after.Classification, "status": after.Status}
	for i := 0; i < len(target.Content); i += 2 {
		key := target.Content[i].Value
		if reflect.DeepEqual(oldValues[key], newValues[key]) {
			continue
		}
		old, value := target.Content[i+1], mappingNodeValue(replacement, key)
		if value == nil { // An optional authored version was explicitly removed.
			target.Content = append(target.Content[:i], target.Content[i+2:]...)
			i -= 2
			continue
		}
		value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
		if key == "rulebooks" {
			used := map[int]bool{}
			for j, ref := range value.Content {
				for k, previous := range old.Content {
					if !used[k] && previous.Value == ref.Value {
						value.Content[j] = previous
						used[k] = true
						break
					}
				}
			}
		}
		target.Content[i+1] = value
	}
	if before.Version == nil && after.Version != nil {
		replacePointField(target, "version", mappingNodeValue(replacement, "version"))
	}
}

func (before *DecisionRegisters) validateDecisionChange(after *DecisionRegisters, expected DecisionRegisterSnapshot) error {
	actual := after.active.Snapshot()
	expected.Source = nil
	actual.Source = nil
	if !reflect.DeepEqual(expected, actual) {
		return fmt.Errorf("decision edit changed unrelated active data")
	}
	if (before.archive == nil) != (after.archive == nil) {
		return fmt.Errorf("decision edit changed archive presence")
	}
	if before.archive != nil && !reflect.DeepEqual(before.archive.Snapshot(), after.archive.Snapshot()) {
		return fmt.Errorf("decision edit changed archive data")
	}
	return nil
}

// StageDecisionChange publishes only the planned active delta while both
// register fingerprints remain protected by the same transaction protocol used
// for archival. Contract: governance/governance-schema-v2.md §§7,9–10.
func (lease *WorkspaceLease) StageDecisionChange(ctx context.Context, request DecisionChangeRequest) (*StagedWorkspace, DecisionChangePreview, error) {
	before, originals, err := lease.decisionWriteSnapshot(ctx, ActiveDecisionsPath)
	if err != nil {
		return nil, DecisionChangePreview{}, err
	}
	preview, err := before.PreviewDecisionChange(request)
	if err != nil {
		return nil, DecisionChangePreview{}, err
	}
	if preview.Unchanged {
		return nil, preview, nil
	}
	planned, err := parseDecisionRegisters(preview.Changes[0].Data, originals[ArchivedDecisionsPath].data, originals[ArchivedDecisionsPath].exists)
	if err != nil {
		return nil, DecisionChangePreview{}, err
	}
	expected := planned.active.Snapshot()
	stage, err := lease.stageDecisionChanges(ctx, originals, preview.Changes, func(after *DecisionRegisters) error { return before.validateDecisionChange(after, expected) })
	if err != nil {
		return nil, DecisionChangePreview{}, err
	}
	return stage, cloneRecord(preview), nil
}
