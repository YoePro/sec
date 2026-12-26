package governance

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// IdentityLocation is derived source context, not another persisted state store.
// List/PointIndex refer only to membership in the canonical three point lists.
type IdentityLocation struct {
	File          string
	Line          int
	Field         string
	IntegrationID string
	List          string
	PointIndex    int
}

type IntegrationIdentity struct {
	ID       string
	Location IdentityLocation
}

type PointIdentity struct {
	ID       PointID
	Location IdentityLocation
}

type LegacyIdentity struct {
	ID       string
	PointID  PointID
	Location IdentityLocation
}

type IdentitySnapshot struct {
	Integrations []IntegrationIdentity
	Points       []PointIdentity
	LegacyIDs    []LegacyIdentity
}

type fragmentIdentities struct {
	IdentitySnapshot
	dependencies []DependencyEdge
}

// collectFragmentIdentities attaches locations to already decoded model IDs
// and hard dependency edges (which require the later graph validation stage).
// It visits no contextual metadata IDs, findings, requirements or verifications.
// Contract: governance/governance-schema-v2.md §§4.1–4.3,5,9.
func collectFragmentIdentities(file string, list *yaml.Node, integrations []Integration) fragmentIdentities {
	facts := fragmentIdentities{}
	for i, integration := range integrations {
		node := list.Content[i]
		field := fmt.Sprintf("integrations[%d]", i+1)
		location := IdentityLocation{File: file, Line: mappingNodeValue(node, "id").Line, Field: field + ".id", IntegrationID: integration.ID}
		facts.Integrations = append(facts.Integrations, IntegrationIdentity{integration.ID, location})
		for _, group := range []struct {
			name   string
			points []WorkPoint
		}{{"implemented", integration.Implemented}, {"partial", integration.Partial}, {"remaining", integration.Remaining}} {
			points := mappingNodeValue(node, group.name)
			for j, point := range group.points {
				pointNode := points.Content[j]
				pointField := fmt.Sprintf("%s.%s[%d]", field, group.name, j+1)
				location := IdentityLocation{File: file, Line: mappingNodeValue(pointNode, "id").Line, Field: pointField + ".id", IntegrationID: integration.ID, List: group.name, PointIndex: j + 1}
				facts.Points = append(facts.Points, PointIdentity{point.ID, location})
				dependencies := mappingNodeValue(pointNode, "depends_on")
				for k, target := range point.DependsOn {
					edgeLocation := location
					edgeLocation.Field = fmt.Sprintf("%s.depends_on[%d]", pointField, k+1)
					edgeLocation.Line = dependencies.Content[k].Line
					facts.dependencies = append(facts.dependencies, DependencyEdge{point.ID, target, edgeLocation})
				}
				if point.LegacyID != nil {
					location.Field, location.Line = pointField+".legacy_id", mappingNodeValue(pointNode, "legacy_id").Line
					facts.LegacyIDs = append(facts.LegacyIDs, LegacyIdentity{*point.LegacyID, point.ID, location})
				}
			}
		}
	}
	return facts
}

// identityAccumulator is shared by local fragment and global workspace checks.
// Canonical, legacy and integration namespaces remain distinct; aliases may
// share their own canonical spelling only when they identify the same point.
// Contract: governance/governance-schema-v2.md §§4.1–4.3,9.
type identityAccumulator struct {
	data         IdentitySnapshot
	integrations map[string]IdentityLocation
	points       map[PointID]IdentityLocation
	legacy       map[string]LegacyIdentity
}

func newIdentityAccumulator() *identityAccumulator {
	return &identityAccumulator{data: IdentitySnapshot{Integrations: []IntegrationIdentity{}, Points: []PointIdentity{}, LegacyIDs: []LegacyIdentity{}},
		integrations: map[string]IdentityLocation{}, points: map[PointID]IdentityLocation{}, legacy: map[string]LegacyIdentity{}}
}

func identityConflict(location IdentityLocation, message string, first IdentityLocation) error {
	return &Diagnostic{File: location.File, Line: location.Line, Field: location.Field,
		Message: fmt.Sprintf("%s; first definition at %s:%d (%s)", message, first.File, first.Line, first.Field)}
}

func (index *identityAccumulator) add(facts fragmentIdentities) error {
	for _, integration := range facts.Integrations {
		if first, duplicate := index.integrations[integration.ID]; duplicate {
			return identityConflict(integration.Location, "integration ID repeats", first)
		}
		index.integrations[integration.ID] = integration.Location
		index.data.Integrations = append(index.data.Integrations, integration)
	}
	for _, point := range facts.Points {
		if first, duplicate := index.points[point.ID]; duplicate {
			return identityConflict(point.Location, "point ID repeats across points or state lists", first)
		}
		index.points[point.ID] = point.Location
		index.data.Points = append(index.data.Points, point)
	}
	for _, legacy := range facts.LegacyIDs {
		if first, duplicate := index.legacy[legacy.ID]; duplicate {
			return identityConflict(legacy.Location, "legacy ID repeats", first.Location)
		}
		index.legacy[legacy.ID] = legacy
		index.data.LegacyIDs = append(index.data.LegacyIDs, legacy)
	}
	return nil
}

func (index *identityAccumulator) checkAliases() error {
	for _, legacy := range index.data.LegacyIDs {
		// A legacy spelling need not itself have canonical grammar. Only an
		// exact collision with an actually issued canonical identity matters.
		id := PointID{text: legacy.ID}
		if first, exists := index.points[id]; exists && id != legacy.PointID {
			return identityConflict(legacy.Location, "legacy lookup conflicts with a different canonical point", first)
		}
	}
	return nil
}
