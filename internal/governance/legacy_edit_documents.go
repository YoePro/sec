package governance

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

var legacyScalarFields = map[string]string{"area": "Area", "name": "Name", "feature": "Feature", "summary": "Summary"}
var legacyReferenceFields = map[string]string{"rules": "Rules", "code": "Code", "tests": "Tests"}

// planLegacyDocuments permits only closed integration prose/reference edits,
// empty integration creation, semantic-preserving formatting and explicit path
// replacement in canonical references. History, hard IDs and prose are never
// recursively rewritten as if they were paths.
// Contract: governance/governance-schema-v2.md §§4,9–10.
func planLegacyDocuments(ctx context.Context, before *WorkspaceDiscovery, query *WorkspaceVersionQuery, request LegacyEditRequest, ledgerName string) (LegacyEditPreview, error) {
	preview := LegacyEditPreview{Operation: request.Operation}
	candidate := cloneRecord(before.data)
	selected := map[string]bool{}
	for _, file := range request.Files {
		if problem := v2FragmentPathProblem(file); problem != "" && file != "index.yaml" {
			return preview, fmt.Errorf("fmt file: %s", problem)
		}
		selected[file] = true
	}
	if request.Operation == "new" {
		if problem := v2FragmentPathProblem(request.Fragment); problem != "" {
			return preview, fmt.Errorf("new file: %s", problem)
		}
		if request.Status != "planned" || strings.TrimSpace(request.Summary) == "" {
			return preview, fmt.Errorf("v2 new creates an empty integration with -summary and -status planned; status is derived from its points")
		}
		if _, found := query.integrity.origins.identities.Integration(request.ID); found {
			return preview, fmt.Errorf("integration %q already exists", request.ID)
		}
	}
	if request.Operation == "repath" {
		if len(request.Paths) == 0 {
			return preview, fmt.Errorf("repath requires OLD=NEW")
		}
		for old, newPath := range request.Paths {
			if strings.TrimSpace(old) == "" || strings.TrimSpace(newPath) == "" || old == newPath {
				return preview, fmt.Errorf("invalid repath pair %q", old)
			}
		}
	}
	touched := false
	for i, fragment := range query.data.Fragments {
		file := fragment.Registration.Path
		delete(selected, file)
		doc, err := ParseYAML(file, before.data.Fragments[i].Source)
		if err != nil {
			return preview, err
		}
		expected := cloneRecord(fragment.Unfiltered)
		dirty := request.Operation == "fmt" && (len(request.Files) == 0 || containsLegacyFile(request.Files, file))
		if request.Operation == "new" && file == request.Fragment {
			value := Integration{ID: request.ID, Summary: &request.Summary, Implemented: []WorkPoint{}, Partial: []WorkPoint{}, Remaining: []WorkPoint{}}
			node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			setPointText(node, "id", request.ID, false)
			setPointText(node, "summary", request.Summary, false)
			for _, state := range []string{"implemented", "partial", "remaining"} {
				replacePointField(node, state, &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"})
			}
			integrations := mappingNodeValue(doc.Root, "integrations")
			integrations.Content = append(integrations.Content, node)
			integrations.Style = 0
			expected.Integrations = append(expected.Integrations, value)
			expected.Header.IntegrationCount++
			dirty, touched = true, true
		}
		for j := range fragment.Unfiltered.Integrations {
			model := &expected.Integrations[j]
			node := mappingNodeValue(doc.Root, "integrations").Content[j]
			if request.Operation == "repath" {
				if legacyRepathRecord(model, node, request.Paths) {
					dirty = true
					touched = true
				}
				for _, state := range []string{"implemented", "partial", "remaining"} {
					points := statePointList(model, state)
					nodes := mappingNodeValue(node, state)
					for k := range *points {
						if legacyRepathRecord(&(*points)[k], nodes.Content[k], request.Paths) {
							dirty = true
							touched = true
						}
					}
				}
			} else if model.ID == request.ID && request.Operation != "new" && request.Operation != "fmt" {
				if err := legacyIntegrationField(model, node, request); err != nil {
					return preview, err
				}
				dirty, touched = true, true
			}
		}
		if !dirty {
			continue
		}
		data, err := encodeYAMLDocument(doc.Root)
		if err != nil {
			return preview, err
		}
		parsed, err := ParseV2Fragment(file, data, &Index{data: before.data.Index})
		if err != nil {
			return preview, err
		}
		if !reflect.DeepEqual(parsed.Snapshot(), expected) {
			return preview, fmt.Errorf("legacy adapter changed unrelated data in %s", file)
		}
		if !bytes.Equal(data, doc.Source) {
			candidate.Fragments[i].Source = data
			preview.Changes = append(preview.Changes, WorkspaceChange{Path: path.Join(ledgerName, file), Data: data})
			preview.Originals = append(preview.Originals, WorkspaceChange{Path: path.Join(ledgerName, file), Data: bytes.Clone(doc.Source)})
		}
	}
	if request.Operation == "fmt" && (len(request.Files) == 0 || selected["index.yaml"]) {
		delete(selected, "index.yaml")
		doc, err := ParseYAML("index.yaml", before.data.IndexSource)
		if err != nil {
			return preview, err
		}
		registrations := mappingNodeValue(doc.Root, "fragments")
		for i, registration := range before.data.Index.Fragments {
			counter := mappingNodeValue(registrations.Content[i], "next_point_id")
			counter.Tag, counter.Value, counter.Style = "!!int", registration.NextPointID.String(), 0
		}
		data, err := encodeYAMLDocument(doc.Root)
		if err != nil {
			return preview, err
		}
		parsed, err := ParseV2Index("index.yaml", data)
		if err != nil {
			return preview, err
		}
		if !reflect.DeepEqual(parsed.Snapshot(), before.data.Index) {
			return preview, fmt.Errorf("format changed index values")
		}
		if !bytes.Equal(data, before.data.IndexSource) {
			candidate.IndexSource = data
			preview.Changes = append(preview.Changes, WorkspaceChange{Path: path.Join(ledgerName, "index.yaml"), Data: data})
			preview.Originals = append(preview.Originals, WorkspaceChange{Path: path.Join(ledgerName, "index.yaml"), Data: bytes.Clone(before.data.IndexSource)})
		}
	}
	if len(selected) > 0 {
		return preview, fmt.Errorf("fmt only accepts index.yaml and registered fragments; unknown selections: %v", request.Files)
	}
	if request.Operation == "new" && !touched {
		return preview, fmt.Errorf("new destination %q is not a registered fragment", request.Fragment)
	}
	if request.Operation == "repath" && !touched {
		return preview, fmt.Errorf("no canonical rules/code/tests references match the old paths")
	}
	after, err := ValidateWorkspaceIntegrity(ctx, &WorkspaceDiscovery{data: candidate})
	if err != nil {
		return preview, err
	}
	if err := ValidateOriginTransition(ctx, query.integrity.origins, after.origins); err != nil {
		return preview, err
	}
	return preview, ctx.Err()
}
func containsLegacyFile(files []string, file string) bool {
	for _, candidate := range files {
		if candidate == file {
			return true
		}
	}
	return false
}

func legacyIntegrationField(model *Integration, node *yaml.Node, request LegacyEditRequest) error {
	if request.Operation == "set" {
		field, ok := legacyScalarFields[request.Field]
		if !ok {
			return legacyFieldError(request.Field)
		}
		value := request.Value
		reflect.ValueOf(model).Elem().FieldByName(field).Set(reflect.ValueOf(&value))
		setPointText(node, request.Field, value, false)
		return nil
	}
	field, ok := legacyReferenceFields[request.Field]
	if !ok {
		return legacyFieldError(request.Field)
	}
	value := reflect.ValueOf(model).Elem().FieldByName(field)
	refs := append([]string(nil), value.Interface().([]string)...)
	source := mappingNodeValue(node, request.Field)
	if request.Operation == "add" {
		for _, ref := range refs {
			if ref == request.Value {
				return fmt.Errorf("%s.%s already contains this item", request.ID, request.Field)
			}
		}
		if strings.TrimSpace(request.Value) == "" {
			return fmt.Errorf("reference must be nonempty")
		}
		at := request.Position
		if at == 0 {
			at = len(refs) + 1
		}
		if at < 1 || at > len(refs)+1 {
			return fmt.Errorf("reference insertion position %d is out of range", at)
		}
		refs = append(refs, "")
		copy(refs[at:], refs[at-1:])
		refs[at-1] = request.Value
		if source == nil {
			source = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			replacePointField(node, request.Field, source)
		}
		source.Content = append(source.Content, nil)
		copy(source.Content[at:], source.Content[at-1:])
		source.Content[at-1] = pointText(request.Value)
		source.Style = 0
	} else if request.Operation == "remove" || request.Operation == "move" {
		index, err := legacySelector(len(refs), request.Selector, func(i int) bool { return refs[i] == request.Selector })
		if err != nil {
			return err
		}
		if request.Operation == "move" {
			if request.Field == request.Destination {
				return fmt.Errorf("source and destination are identical")
			}
			if _, allowed := legacyReferenceFields[request.Destination]; !allowed {
				return legacyFieldError(request.Destination)
			}
			dest := request
			dest.Operation, dest.Field, dest.Value, dest.Position = "add", request.Destination, refs[index], 0
			if err := legacyIntegrationField(model, node, dest); err != nil {
				return err
			}
		}
		refs = append(refs[:index], refs[index+1:]...)
		source.Content = append(source.Content[:index], source.Content[index+1:]...)
	} else {
		return fmt.Errorf("unsupported legacy editing operation %q", request.Operation)
	}
	if refs == nil {
		refs = []string{}
	}
	value.Set(reflect.ValueOf(refs))
	return nil
}

// legacyRepathRecord edits only declared reference lists. Original strings and
// attached comments survive when not replaced; duplicate targets are coalesced.
// Contract: governance/governance-schema-v2.md §§4.2–4.4,9.
func legacyRepathRecord(record any, node *yaml.Node, mapping map[string]string) bool {
	changed := false
	for key, field := range legacyReferenceFields {
		value := reflect.ValueOf(record).Elem().FieldByName(field)
		refs := value.Interface().([]string)
		source := mappingNodeValue(node, key)
		if source == nil {
			continue
		}
		present := map[string]bool{}
		for _, ref := range refs {
			present[ref] = true
		}
		kept := make([]string, 0, len(refs))
		nodes := make([]*yaml.Node, 0, len(refs))
		local := false
		for i, ref := range refs {
			child := source.Content[i]
			if replacement, ok := mapping[ref]; ok {
				local = true
				// Chained mappings are simultaneous, never recursively applied.
				if present[replacement] {
					if _, alsoMoves := mapping[replacement]; !alsoMoves {
						continue
					}
				}
				duplicate := false
				for _, existing := range kept {
					if existing == replacement {
						duplicate = true
						break
					}
				}
				if duplicate {
					continue
				}
				ref = replacement
				child.Value = replacement
			}
			kept = append(kept, ref)
			nodes = append(nodes, child)
		}
		if local {
			value.Set(reflect.ValueOf(kept))
			source.Content = nodes
			changed = true
		}
	}
	return changed
}
