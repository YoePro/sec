package governance

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

type PointFieldEdit struct {
	Field string
	Value []byte
	Unset bool
}
type AuthoredCommentInput struct{ Author, Text string }

var pointEditableFields = map[string]string{"description": "Description", "priority": "Priority", "expectation": "Expectation", "rules": "Rules", "code": "Code", "tests": "Tests", "bugs": "Bugs", "depends_on": "DependsOn", "blocked_by_decisions": "BlockedByDecisions"}

func pointMetadataOperation(operation string) bool {
	return operation == "edit" || operation == "comment" || operation == "note" || operation == "remove"
}

// previewPointMetadata changes only the named, closed authorable field or
// explicitly requested annotation. IDs, state, versions, dates and verification
// cannot be patched through edit. Removal validates all hard incoming edges.
// Contract: governance/governance-schema-v2.md §§4.2–4.4,6.3,7,9–10.
func previewPointMetadata(ctx context.Context, before *WorkspaceDiscovery, request PointChangeRequest, preview PointChangePreview, expected FragmentSnapshot, doc *SyntaxDocument, model *Integration, owner, node *yaml.Node, point *WorkPoint, location IdentityLocation) (PointChangePreview, error) {
	if request.Evidence != nil || request.Successful {
		return PointChangePreview{}, fmt.Errorf("authoring cannot bypass verification/state operations")
	}
	original := cloneRecord(expected)
	switch request.Operation {
	case "edit":
		if point == nil || request.Edit == nil || request.Comment != nil || request.Note != nil {
			return PointChangePreview{}, fmt.Errorf("edit requires exactly one point field change")
		}
		field := request.Edit.Field
		goField, allowed := pointEditableFields[field]
		if !allowed {
			return PointChangePreview{}, fmt.Errorf("field %q is not authorable; identity, state, versions, dates and verification require their controlled operations", field)
		}
		if request.Edit.Unset {
			if field == "description" || len(request.Edit.Value) != 0 {
				return PointChangePreview{}, fmt.Errorf("cannot unset description or combine unset with a value")
			}
			removePointField(node, field)
		} else {
			value, err := ParseYAML("point-field.yaml", request.Edit.Value)
			if err != nil {
				return PointChangePreview{}, err
			}
			replacePointField(node, field, value.Root)
		}
		parsed, err := decodeRecord[WorkPoint](location.File, node, location.Field)
		if err != nil {
			return PointChangePreview{}, err
		}
		if strings.TrimSpace(parsed.Description) == "" {
			return PointChangePreview{}, fmt.Errorf("point description must be nonempty")
		}
		reflect.ValueOf(point).Elem().FieldByName(goField).Set(reflect.ValueOf(parsed).FieldByName(goField))
	case "comment":
		if request.Comment == nil || request.Edit != nil || request.Note != nil {
			return PointChangePreview{}, fmt.Errorf("comment requires explicit author/text only")
		}
		if strings.TrimSpace(request.Comment.Author) == "" || strings.TrimSpace(request.Comment.Text) == "" {
			return PointChangePreview{}, fmt.Errorf("comment author and text must be nonempty; no identity is invented")
		}
		value := Comment{Date: Date{text: request.Now.UTC().Format("2006-01-02")}, Author: request.Comment.Author, Text: request.Comment.Text}
		record := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setPointText(record, "date", value.Date.String(), true)
		setPointText(record, "author", value.Author, false)
		setPointText(record, "text", value.Text, false)
		appendPointRecord(node, "comments", record)
		if point != nil {
			point.Comments = append(point.Comments, value)
		} else {
			model.Comments = append(model.Comments, value)
		}
	case "note":
		if request.Note == nil || request.Edit != nil || request.Comment != nil {
			return PointChangePreview{}, fmt.Errorf("note requires a structured kind/text only")
		}
		var record yaml.Node
		if err := record.Encode(request.Note); err != nil {
			return PointChangePreview{}, err
		}
		value, err := decodeRecord[Note](location.File, &record, "notes")
		if err != nil {
			return PointChangePreview{}, err
		}
		appendPointRecord(node, "notes", &record)
		if point != nil {
			point.Notes = append(point.Notes, value)
		} else {
			model.Notes = append(model.Notes, value)
		}
	case "remove":
		if point == nil || request.Edit != nil || request.Comment != nil || request.Note != nil {
			return PointChangePreview{}, fmt.Errorf("remove requires a point target and no authoring payload")
		}
		list := statePointList(model, location.List)
		*list = append((*list)[:location.PointIndex-1], (*list)[location.PointIndex:]...)
		nodes := mappingNodeValue(owner, location.List)
		nodes.Content = append(nodes.Content[:location.PointIndex-1], nodes.Content[location.PointIndex:]...)
		preview.To = "removed"
	}
	if reflect.DeepEqual(original, expected) {
		preview.Unchanged = true
		return preview, nil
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
		return PointChangePreview{}, fmt.Errorf("authoring changed unrelated point or integration data")
	}
	candidate := cloneRecord(before.data)
	for i := range candidate.Fragments {
		if candidate.Fragments[i].Registration.Path == location.File {
			candidate.Fragments[i].Source = data
		}
	}
	if _, err := ValidateWorkspaceIntegrity(ctx, &WorkspaceDiscovery{data: candidate}); err != nil {
		return PointChangePreview{}, err
	}
	preview.Originals = []WorkspaceChange{{Path: location.File, Data: append([]byte{}, doc.Source...)}}
	preview.Changes = []WorkspaceChange{{Path: location.File, Data: data}}
	return preview, ctx.Err()
}
func removePointField(node *yaml.Node, key string) {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content = append(node.Content[:i], node.Content[i+2:]...)
			return
		}
	}
}
func replacePointField(node *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			old := node.Content[i+1]
			value.HeadComment = old.HeadComment
			value.LineComment = old.LineComment
			value.FootComment = old.FootComment
			node.Content[i+1] = value
			return
		}
	}
	node.Content = append(node.Content, pointText(key), value)
}
func appendPointRecord(node *yaml.Node, key string, record *yaml.Node) {
	list := mappingNodeValue(node, key)
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		node.Content = append(node.Content, pointText(key), list)
	}
	list.Content = append(list.Content, record)
	list.Style = 0
}
