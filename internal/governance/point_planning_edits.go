package governance

import (
	"fmt"
	"gopkg.in/yaml.v3"
)

// changeDefault changes only the authored default, then pins every existing
// point whose exact effective version would otherwise change. Point-level pins
// leave the new default available to genuinely new work at every scope.
// Contract: governance/governance-schema-v2.md §6.1.
func (plan *pointPlanningPlan) changeDefault(request PointPlanningRequest) error {
	if request.Legacy {
		return fmt.Errorf("legacy lookup applies to point operations, not defaults")
	}
	switch request.Scope {
	case "index":
		if request.Target != "" || request.Inherit {
			return fmt.Errorf("index default requires a version and no target ID")
		}
		plan.indexDirty = planningSetVersion(plan.indexSyntax.Root, "default_target_version", request.Version)
		plan.index.DefaultTargetVersion = *request.Version
	case "fragment":
		document, known := plan.documents[request.Target]
		if !known {
			return fmt.Errorf("unknown registered fragment %q", request.Target)
		}
		document.dirty = planningSetVersion(document.syntax.Root, "target_version", request.Version)
		document.model.Header.TargetVersion = clonePointer(request.Version)
	case "integration":
		location, known := plan.query.integrity.origins.identities.Integration(request.Target)
		if !known {
			return fmt.Errorf("unknown integration %q", request.Target)
		}
		document, model, node := plan.owner(location)
		document.dirty = planningSetVersion(node, "target_version", request.Version)
		model.TargetVersion = clonePointer(request.Version)
	default:
		return fmt.Errorf("default scope must be index, fragment or integration")
	}
	for _, identity := range plan.query.integrity.origins.identities.Snapshot().Points {
		document, model, node := plan.owner(identity.Location)
		point := &(*statePointList(model, identity.Location.List))[identity.Location.PointIndex-1]
		current, err := ResolveEffectiveTarget(*point, *model, document.model.Header, &Index{data: plan.index})
		if err != nil {
			return err
		}
		old := plan.query.targets[identity.ID]
		if current.Version.String() != old.Version.String() {
			point.TargetVersion = clonePointer(&old.Version)
			pointNode := mappingNodeValue(node, identity.Location.List).Content[identity.Location.PointIndex-1]
			planningSetVersion(pointNode, "target_version", &old.Version)
			document.dirty = true
			plan.preview.PinnedIDs = append(plan.preview.PinnedIDs, identity.ID.String())
		}
	}
	return nil
}

// changePoint preserves source node/history/list membership on a move. Lost
// inherited references become explicit point references, while new destination
// context may add references. Integration relationships stay at their owning
// integrations; canonical hard point relationships keep their permanent IDs.
// Contract: governance/governance-schema-v2.md §§4.2–4.3,6.1.
func (plan *pointPlanningPlan) changePoint(request PointPlanningRequest) error {
	id, location, err := plan.pointLocation(request.Target, request.Legacy)
	if err != nil {
		return err
	}
	plan.preview.Target = id.String()
	source, owner, ownerNode := plan.owner(location)
	list := statePointList(owner, location.List)
	point := &(*list)[location.PointIndex-1]
	pointNode := mappingNodeValue(ownerNode, location.List).Content[location.PointIndex-1]
	if request.Operation == "reschedule" {
		source.dirty = planningSetVersion(pointNode, "target_version", request.Version)
		point.TargetVersion = clonePointer(request.Version)
		return nil
	}
	destinationLocation, known := plan.query.integrity.origins.identities.Integration(request.Destination)
	if !known {
		return fmt.Errorf("unknown destination integration %q", request.Destination)
	}
	if destinationLocation.IntegrationID == location.IntegrationID {
		return nil
	}
	destination, destinationOwner, destinationNode := plan.owner(destinationLocation)
	moved := cloneRecord(*point)
	oldTarget := plan.query.targets[id]
	newTarget, err := ResolveEffectiveTarget(moved, *destinationOwner, destination.model.Header, &Index{data: plan.index})
	if err != nil {
		return err
	}
	if newTarget.Version.String() != oldTarget.Version.String() {
		moved.TargetVersion = clonePointer(&oldTarget.Version)
		planningSetVersion(pointNode, "target_version", &oldTarget.Version)
		plan.preview.PinnedIDs = append(plan.preview.PinnedIDs, id.String())
	}
	inheritedBefore := plan.query.references[id]
	inheritedAfter, err := ResolveEffectiveReferences(moved, *destinationOwner)
	if err != nil {
		return err
	}
	for _, group := range []struct {
		name          string
		before, after []string
		authored      *[]string
	}{{"rules", inheritedBefore.Rules, inheritedAfter.Rules, &moved.Rules}, {"code", inheritedBefore.Code, inheritedAfter.Code, &moved.Code}, {"tests", inheritedBefore.Tests, inheritedAfter.Tests, &moved.Tests}} {
		changed := false
		for _, reference := range group.before {
			if !containsReference(group.after, reference) {
				*group.authored = append(*group.authored, reference)
				group.after = append(group.after, reference)
				changed = true
			}
		}
		if changed {
			node := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			for _, value := range *group.authored {
				node.Content = append(node.Content, pointText(value))
			}
			replacePointField(pointNode, group.name, node)
		}
	}
	*list = append((*list)[:location.PointIndex-1], (*list)[location.PointIndex:]...)
	fromNodes := mappingNodeValue(ownerNode, location.List)
	fromNodes.Content = append(fromNodes.Content[:location.PointIndex-1], fromNodes.Content[location.PointIndex:]...)
	targetList := statePointList(destinationOwner, location.List)
	*targetList = append(*targetList, moved)
	toNodes := mappingNodeValue(destinationNode, location.List)
	toNodes.Content = append(toNodes.Content, pointNode)
	toNodes.Style = 0
	source.dirty = true
	destination.dirty = true
	return nil
}
