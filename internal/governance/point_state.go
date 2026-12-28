package governance

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// VerificationInput records an actual check, not a command to execute. The
// operation supplies its real UTC date; absence of Command means a manual check.
type VerificationInput struct {
	Command *string
	Result  string
}
type PointChangeRequest struct {
	Operation, Target   string
	Legacy, Integration bool
	Evidence            *VerificationInput
	Successful          bool
	Now                 time.Time
	Edit                *PointFieldEdit
	Comment             *AuthoredCommentInput
	Note                *Note
}
type RecordedVerification struct {
	Command *string `json:"command,omitempty"`
	Result  string  `json:"result"`
	Date    string  `json:"date"`
}
type PointChangePreview struct {
	Operation           string                `json:"operation"`
	Target              string                `json:"target"`
	Integration         bool                  `json:"integration"`
	File                string                `json:"file"`
	From                string                `json:"from,omitempty"`
	To                  string                `json:"to,omitempty"`
	Unchanged           bool                  `json:"unchanged"`
	Verification        *RecordedVerification `json:"verification,omitempty"`
	Record              json.RawMessage       `json:"record,omitempty"`
	EffectiveTarget     string                `json:"effective_target,omitempty"`
	EffectiveReferences *EffectiveReferences  `json:"effective_references,omitempty"`
	Changes             []WorkspaceChange     `json:"-"`
	Originals           []WorkspaceChange     `json:"-"`
}

// previewPointChange moves the existing node between canonical lists and appends
// evidence only at its explicitly selected scope. Current successful completion
// requires a fresh point-specific result and an explicit caller attestation;
// free-form result wording and historical evidence are never inferred as proof.
// Contract: governance/governance-schema-v2.md §§4.2–4.4,6,9–10.
func previewPointChange(ctx context.Context, before *WorkspaceDiscovery, request PointChangeRequest) (PointChangePreview, error) {
	integrity, err := ValidateWorkspaceIntegrity(ctx, before)
	if err != nil {
		return PointChangePreview{}, err
	}
	if request.Operation != "show" && (request.Now.IsZero() || request.Now.UTC().Year() < 1 || request.Now.UTC().Year() > 9999) {
		return PointChangePreview{}, fmt.Errorf("actual operation clock is required")
	}
	targetState := map[string]string{"mark-done": "implemented", "mark-partial": "partial", "reopen": "remaining"}[request.Operation]
	if targetState == "" && request.Operation != "verify" && request.Operation != "show" && !pointMetadataOperation(request.Operation) {
		return PointChangePreview{}, fmt.Errorf("unknown point operation %q", request.Operation)
	}
	if request.Integration && (request.Legacy || (request.Operation != "verify" && request.Operation != "comment" && request.Operation != "note")) {
		return PointChangePreview{}, fmt.Errorf("integration targets support verify only, without legacy lookup")
	}
	identities := integrity.origins.identities
	var location IdentityLocation
	var found bool
	target := request.Target
	if request.Integration {
		location, found = identities.Integration(target)
	} else if request.Legacy {
		var id PointID
		id, location, found = identities.Legacy(target)
		target = id.String()
	} else {
		var id PointID
		id, err = ParsePointID(target)
		if err != nil {
			return PointChangePreview{}, err
		}
		location, found = identities.Point(id)
	}
	if !found {
		return PointChangePreview{}, fmt.Errorf("unknown %s target %q", request.Operation, request.Target)
	}
	var source []byte
	for _, fragment := range before.data.Fragments {
		if fragment.Registration.Path == location.File {
			source = fragment.Source
			break
		}
	}
	fragment, err := ParseV2Fragment(location.File, source, &Index{data: before.data.Index})
	if err != nil {
		return PointChangePreview{}, err
	}
	expected := fragment.Snapshot()
	doc, err := ParseYAML(location.File, source)
	if err != nil {
		return PointChangePreview{}, err
	}
	var model *Integration
	var owner *yaml.Node
	for i := range expected.Integrations {
		if expected.Integrations[i].ID == location.IntegrationID {
			model = &expected.Integrations[i]
			owner = mappingNodeValue(doc.Root, "integrations").Content[i]
			break
		}
	}
	preview := PointChangePreview{Operation: request.Operation, Target: target, Integration: request.Integration, File: location.File, From: location.List, To: targetState, Changes: []WorkspaceChange{}, Originals: []WorkspaceChange{}}
	node := owner
	var point *WorkPoint
	if !request.Integration {
		node = mappingNodeValue(owner, location.List).Content[location.PointIndex-1]
		point = &(*statePointList(model, location.List))[location.PointIndex-1]
	}
	if request.Operation == "show" {
		if request.Edit != nil || request.Comment != nil || request.Note != nil || request.Evidence != nil || request.Successful {
			return PointChangePreview{}, fmt.Errorf("show is read-only")
		}
		normalizePointDisplayDates(node)
		var record map[string]any
		if err := node.Decode(&record); err != nil {
			return PointChangePreview{}, err
		}
		preview.Record, err = json.Marshal(record)
		if err != nil {
			return PointChangePreview{}, err
		}
		target, err := ResolveEffectiveTarget(*point, *model, expected.Header, &Index{data: before.data.Index})
		if err != nil {
			return PointChangePreview{}, err
		}
		preview.EffectiveTarget = target.Version.String()
		refs, err := ResolveEffectiveReferences(*point, *model)
		if err != nil {
			return PointChangePreview{}, err
		}
		preview.EffectiveReferences = &refs
		preview.Unchanged = true
		return preview, nil
	}
	if pointMetadataOperation(request.Operation) {
		return previewPointMetadata(ctx, before, request, preview, expected, doc, model, owner, node, point, location)
	}
	if request.Edit != nil || request.Comment != nil || request.Note != nil {
		return PointChangePreview{}, fmt.Errorf("unexpected authoring payload for %s", request.Operation)
	}
	if targetState != "" && location.List == targetState {
		if request.Evidence != nil || request.Successful {
			return PointChangePreview{}, fmt.Errorf("point is already %s; use verify to append evidence", targetState)
		}
		preview.Unchanged = true
		return preview, nil
	}
	if request.Operation == "verify" {
		if request.Evidence == nil || request.Successful {
			return PointChangePreview{}, fmt.Errorf("verify requires an actual result; success attestation belongs to mark-done")
		}
	} else if request.Operation == "mark-done" {
		if request.Evidence == nil || !request.Successful {
			return PointChangePreview{}, fmt.Errorf("mark-done requires fresh successful point-specific evidence and explicit success attestation; historical or integration evidence is insufficient")
		}
	} else if request.Evidence != nil || request.Successful {
		return PointChangePreview{}, fmt.Errorf("use verify separately to record evidence before %s", request.Operation)
	}
	if request.Evidence != nil {
		if strings.TrimSpace(request.Evidence.Result) == "" {
			return PointChangePreview{}, fmt.Errorf("verification result must describe an actual check")
		}
		if request.Evidence.Command != nil && strings.TrimSpace(*request.Evidence.Command) == "" {
			return PointChangePreview{}, fmt.Errorf("omit command for manual verification; an explicit command must be nonempty")
		}
		date := Date{text: request.Now.UTC().Format("2006-01-02")}
		verification := Verification{Command: clonePointer(request.Evidence.Command), Result: request.Evidence.Result, Date: &date}
		preview.Verification = &RecordedVerification{Command: clonePointer(verification.Command), Result: verification.Result, Date: date.String()}
		appendVerificationNode(node, verification)
		if point != nil {
			point.Verifications = append(point.Verifications, verification)
		} else {
			model.Verifications = append(model.Verifications, verification)
		}
	}
	if targetState != "" {
		if request.Operation == "mark-done" {
			date := Date{text: request.Now.UTC().Format("2006-01-02")}
			point.Completed = &date
			setPointText(node, "completed", date.String(), true)
		}
		value := *point
		from := statePointList(model, location.List)
		*from = append((*from)[:location.PointIndex-1], (*from)[location.PointIndex:]...)
		to := statePointList(model, targetState)
		*to = append(*to, value)
		oldList := mappingNodeValue(owner, location.List)
		oldList.Content = append(oldList.Content[:location.PointIndex-1], oldList.Content[location.PointIndex:]...)
		newList := mappingNodeValue(owner, targetState)
		newList.Content = append(newList.Content, node)
		newList.Style = 0
	}
	data, err := encodeYAMLDocument(doc.Root)
	if err != nil {
		return PointChangePreview{}, err
	}
	parsed, err := ParseV2Fragment(location.File, data, &Index{data: before.data.Index})
	if err != nil {
		return PointChangePreview{}, err
	}
	if !reflect.DeepEqual(parsed.Snapshot(), expected) {
		return PointChangePreview{}, fmt.Errorf("point mutation changed unrelated data")
	}
	preview.Originals = []WorkspaceChange{{Path: location.File, Data: append([]byte{}, source...)}}
	preview.Changes = []WorkspaceChange{{Path: location.File, Data: data}}
	return preview, ctx.Err()
}
func statePointList(integration *Integration, state string) *[]WorkPoint {
	switch state {
	case "implemented":
		return &integration.Implemented
	case "partial":
		return &integration.Partial
	default:
		return &integration.Remaining
	}
}
func pointText(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}
func setPointText(node *yaml.Node, key, value string, quoted bool) {
	target := mappingNodeValue(node, key)
	if target == nil {
		target = pointText(value)
		node.Content = append(node.Content, pointText(key), target)
	}
	target.Value = value
	target.Tag = "!!str"
	if quoted {
		target.Style = yaml.DoubleQuotedStyle
	}
}
func appendVerificationNode(owner *yaml.Node, verification Verification) {
	list := mappingNodeValue(owner, "verifications")
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		owner.Content = append(owner.Content, pointText("verifications"), list)
	}
	record := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if verification.Command != nil {
		setPointText(record, "command", *verification.Command, false)
	}
	setPointText(record, "result", verification.Result, false)
	setPointText(record, "date", verification.Date.String(), true)
	list.Content = append(list.Content, record)
	list.Style = 0
}

// normalizePointDisplayDates keeps closed-model date values as calendar strings
// in the JSON view, including source dates written with YAML timestamp tags.
func normalizePointDisplayDates(node *yaml.Node) {
	if node.Tag == "!!timestamp" {
		node.Tag = "!!str"
	}
	for _, child := range node.Content {
		normalizePointDisplayDates(child)
	}
}
