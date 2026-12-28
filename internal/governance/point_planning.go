package governance

import (
	"context"
	"fmt"
	"reflect"
	"sort"

	"gopkg.in/yaml.v3"
)

type PointPlanningRequest struct {
	Operation, Target, Scope, Destination string
	Legacy, Inherit                       bool
	Version                               *Version
}
type PointPlanningPreview struct {
	Operation     string            `json:"operation"`
	Target        string            `json:"target,omitempty"`
	Scope         string            `json:"scope,omitempty"`
	Destination   string            `json:"destination,omitempty"`
	Unchanged     bool              `json:"unchanged"`
	PinnedIDs     []string          `json:"pinned_ids"`
	AffectedFiles []string          `json:"affected_files"`
	Changes       []WorkspaceChange `json:"-"`
	Originals     []WorkspaceChange `json:"-"`
}
type planningDocument struct {
	model  FragmentSnapshot
	syntax *SyntaxDocument
	dirty  bool
}
type pointPlanningPlan struct {
	before      *WorkspaceDiscovery
	query       *WorkspaceVersionQuery
	index       IndexSnapshot
	indexSyntax *SyntaxDocument
	indexDirty  bool
	documents   map[string]*planningDocument
	preview     PointPlanningPreview
}

// planPointPlanning applies only explicit scheduling/default/move deltas. Existing
// effective versions remain exact identities except for the rescheduled point.
// IDs, state, history, relationships and issued-origin counters are preserved.
// Contract: governance/governance-schema-v2.md §§4.2–4.3,6.1,9–10.
func planPointPlanning(ctx context.Context, before *WorkspaceDiscovery, request PointPlanningRequest) (PointPlanningPreview, error) {
	query, err := FilterWorkspaceVersions(ctx, before, VersionFilter{})
	if err != nil {
		return PointPlanningPreview{}, err
	}
	if request.Operation != "move" && request.Operation != "reschedule" && request.Operation != "default" {
		return PointPlanningPreview{}, fmt.Errorf("unknown planning operation %q", request.Operation)
	}
	if request.Operation == "move" {
		if request.Inherit || request.Version != nil || request.Scope != "" || request.Destination == "" {
			return PointPlanningPreview{}, fmt.Errorf("move requires only a point and destination integration")
		}
	} else {
		if request.Inherit == (request.Version != nil) {
			return PointPlanningPreview{}, fmt.Errorf("choose exactly one explicit version or inherit")
		}
		if request.Version != nil {
			if _, err := ParseVersion(request.Version.String()); err != nil {
				return PointPlanningPreview{}, err
			}
		}
		if request.Destination != "" {
			return PointPlanningPreview{}, fmt.Errorf("destination belongs to move")
		}
	}
	if request.Operation != "default" && request.Scope != "" {
		return PointPlanningPreview{}, fmt.Errorf("scope belongs to default")
	}
	plan := &pointPlanningPlan{before: before, query: query, index: cloneRecord(before.data.Index), documents: map[string]*planningDocument{}, preview: PointPlanningPreview{Operation: request.Operation, Target: request.Target, Scope: request.Scope, Destination: request.Destination, PinnedIDs: []string{}, AffectedFiles: []string{}, Changes: []WorkspaceChange{}, Originals: []WorkspaceChange{}}}
	plan.indexSyntax, err = ParseYAML("index.yaml", before.data.IndexSource)
	if err != nil {
		return PointPlanningPreview{}, err
	}
	for _, fragment := range query.data.Fragments {
		var source []byte
		for _, input := range before.data.Fragments {
			if input.Registration.Path == fragment.Registration.Path {
				source = input.Source
			}
		}
		syntax, err := ParseYAML(fragment.Registration.Path, source)
		if err != nil {
			return PointPlanningPreview{}, err
		}
		plan.documents[fragment.Registration.Path] = &planningDocument{model: cloneRecord(fragment.Unfiltered), syntax: syntax}
	}
	if request.Operation == "default" {
		err = plan.changeDefault(request)
	} else {
		err = plan.changePoint(request)
	}
	if err != nil {
		return PointPlanningPreview{}, err
	}
	return plan.finish(ctx, request)
}
func (plan *pointPlanningPlan) pointLocation(target string, legacy bool) (PointID, IdentityLocation, error) {
	identities := plan.query.integrity.origins.identities
	if legacy {
		id, location, ok := identities.Legacy(target)
		if !ok {
			return PointID{}, IdentityLocation{}, fmt.Errorf("unknown legacy point %q", target)
		}
		return id, location, nil
	}
	id, err := ParsePointID(target)
	if err != nil {
		return PointID{}, IdentityLocation{}, err
	}
	location, ok := identities.Point(id)
	if !ok {
		return PointID{}, IdentityLocation{}, fmt.Errorf("unknown canonical point %s", target)
	}
	return id, location, nil
}
func (plan *pointPlanningPlan) owner(location IdentityLocation) (*planningDocument, *Integration, *yaml.Node) {
	document := plan.documents[location.File]
	for i := range document.model.Integrations {
		if document.model.Integrations[i].ID == location.IntegrationID {
			return document, &document.model.Integrations[i], mappingNodeValue(document.syntax.Root, "integrations").Content[i]
		}
	}
	panic("validated integration identity missing")
}
func planningSetVersion(node *yaml.Node, key string, version *Version) bool {
	existing := mappingNodeValue(node, key)
	if version == nil {
		if existing == nil {
			return false
		}
		removePointField(node, key)
		return true
	}
	if existing != nil && existing.Value == version.String() {
		return false
	}
	setPointText(node, key, version.String(), true)
	return true
}

// finish verifies the serialized candidate against deliberate typed edits and
// independently recomputes every point's target before allowing publication.
// Derived header caches are refreshed without persisting invented metadata.
// Contract: governance/governance-schema-v2.md §§2.1,6.1,10.
func (plan *pointPlanningPlan) finish(ctx context.Context, request PointPlanningRequest) (PointPlanningPreview, error) {
	after := cloneRecord(plan.before.data)
	if plan.indexDirty {
		registrations := mappingNodeValue(plan.indexSyntax.Root, "fragments")
		for i, registration := range plan.index.Fragments {
			counter := mappingNodeValue(registrations.Content[i], "next_point_id")
			counter.Tag, counter.Value, counter.Style = "!!int", registration.NextPointID.String(), 0
		}
		data, err := encodeYAMLDocument(plan.indexSyntax.Root)
		if err != nil {
			return PointPlanningPreview{}, err
		}
		index, err := ParseV2Index("index.yaml", data)
		if err != nil {
			return PointPlanningPreview{}, err
		}
		if !reflect.DeepEqual(index.Snapshot(), plan.index) {
			return PointPlanningPreview{}, fmt.Errorf("planning changed unrelated index metadata/counters")
		}
		plan.preview.Changes = append(plan.preview.Changes, WorkspaceChange{Path: "index.yaml", Data: data})
		plan.preview.Originals = append(plan.preview.Originals, WorkspaceChange{Path: "index.yaml", Data: append([]byte{}, plan.before.data.IndexSource...)})
		after.IndexSource = data
		after.Index = plan.index
	}
	for i := range after.Fragments {
		source := &after.Fragments[i]
		document := plan.documents[source.Registration.Path]
		if document.dirty {
			data, err := encodeYAMLDocument(document.syntax.Root)
			if err != nil {
				return PointPlanningPreview{}, err
			}
			plan.preview.Changes = append(plan.preview.Changes, WorkspaceChange{Path: source.Registration.Path, Data: data})
			plan.preview.Originals = append(plan.preview.Originals, WorkspaceChange{Path: source.Registration.Path, Data: append([]byte{}, source.Source...)})
			source.Source = data
		}
		target, err := ResolveEffectiveTarget(WorkPoint{}, Integration{}, document.model.Header, &Index{data: plan.index})
		if err != nil {
			return PointPlanningPreview{}, err
		}
		document.model.Header.EffectiveTargetVersion = &target.Version
		parsed, err := ParseV2Fragment(source.Registration.Path, source.Source, &Index{data: plan.index})
		if err != nil {
			return PointPlanningPreview{}, err
		}
		if !reflect.DeepEqual(parsed.Snapshot(), document.model) {
			return PointPlanningPreview{}, fmt.Errorf("planning changed unrelated point/integration metadata in %s", source.Registration.Path)
		}
	}
	query, err := FilterWorkspaceVersions(ctx, &WorkspaceDiscovery{data: after}, VersionFilter{})
	if err != nil {
		return PointPlanningPreview{}, err
	}
	if err := ValidateOriginTransition(ctx, plan.query.integrity.origins, query.integrity.origins); err != nil {
		return PointPlanningPreview{}, err
	}
	for id, old := range plan.query.targets {
		current := query.targets[id]
		if request.Operation != "reschedule" || id.String() != plan.preview.Target {
			if current.Version.String() != old.Version.String() {
				return PointPlanningPreview{}, fmt.Errorf("planning silently rescheduled %s", id.String())
			}
		}
	}
	for _, change := range plan.preview.Changes {
		plan.preview.AffectedFiles = append(plan.preview.AffectedFiles, change.Path)
	}
	sort.Strings(plan.preview.AffectedFiles)
	sort.Strings(plan.preview.PinnedIDs)
	plan.preview.Unchanged = len(plan.preview.Changes) == 0
	if plan.preview.Unchanged {
		plan.preview.AffectedFiles = []string{plan.anchorFile(request)}
	}
	return plan.preview, ctx.Err()
}
func (plan *pointPlanningPlan) anchorFile(request PointPlanningRequest) string {
	if request.Operation == "default" {
		if request.Scope == "index" {
			return "index.yaml"
		}
		if request.Scope == "fragment" {
			return request.Target
		}
		location, _ := plan.query.integrity.origins.identities.Integration(request.Target)
		return location.File
	}
	_, location, _ := plan.pointLocation(request.Target, request.Legacy)
	return location.File
}
