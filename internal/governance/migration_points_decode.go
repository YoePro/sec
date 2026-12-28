package governance

import (
	"context"
	"fmt"
	"math/big"
	"regexp"

	"gopkg.in/yaml.v3"
)

// A v1 swallowed list marker is an unresolved source anomaly, not permission to
// split or rewrite the task during migration. The existing v1 check uses this
// same lexical condition (cmd/yamlstatus/check.go, swallowedItem).
var migrationSwallowedItem = regexp.MustCompile(`\S {2,}- `)

// convertMigrationPointFragment reads only the named point projection. Other
// integration fields remain the full converter's responsibility, not discarded
// values in a purported complete output document.
// Contract: governance/governance-schema-v2.md §§11.1–11.2,11.8,12.
func convertMigrationPointFragment(ctx context.Context, input MigrationPointInput, prefix string, result *MigrationPointSnapshot) (MigrationFragmentPoints, fragmentIdentities, error) {
	converted := MigrationFragmentPoints{File: input.File, SHA256: migrationSourceHash(input.Source), Prefix: prefix, Integrations: []MigrationIntegrationPoints{}}
	facts := fragmentIdentities{}
	doc, err := LoadDocument(input.File, input.Source, FragmentDocument, SchemaV1)
	if err != nil {
		return converted, facts, err
	}
	if doc.Version != SchemaV1 {
		return converted, facts, nodeError(input.File, doc.Syntax.Root, "schema_version", "point conversion requires schema 1; already-migrated detection belongs to the complete update planner")
	}
	converted.SchemaInherited = doc.InheritedVersion
	integrations := mappingNodeValue(doc.Syntax.Root, "integrations")
	if integrations == nil || integrations.Kind != yaml.SequenceNode || integrations.ShortTag() != "!!seq" {
		return converted, facts, nodeError(input.File, doc.Syntax.Root, "integrations", "must be a sequence")
	}
	next := big.NewInt(1)
	for i, node := range integrations.Content {
		if err := ctx.Err(); err != nil {
			return converted, facts, err
		}
		field := fmt.Sprintf("integrations[%d]", i+1)
		if node.Kind != yaml.MappingNode || node.ShortTag() != "!!map" {
			return converted, facts, nodeError(input.File, node, field, "must be an integration mapping")
		}
		idNode := mappingNodeValue(node, "id")
		if idNode == nil {
			return converted, facts, nodeError(input.File, node, field+".id", "required field is missing")
		}
		id, err := readText(input.File, idNode, field+".id", true)
		if err != nil {
			return converted, facts, err
		}
		owner := MigrationIntegrationPoints{ID: id, Implemented: []WorkPoint{}, Partial: []WorkPoint{}, Remaining: []WorkPoint{}}
		facts.Integrations = append(facts.Integrations, IntegrationIdentity{ID: id, Location: IdentityLocation{File: input.File, Line: idNode.Line, Field: field + ".id", IntegrationID: id}})
		seenText := map[string]IdentityLocation{}
		for _, group := range []struct {
			name   string
			points *[]WorkPoint
			count  *int
		}{
			{"implemented", &owner.Implemented, &converted.Counts.Implemented}, {"partial", &owner.Partial, &converted.Counts.Partial}, {"remaining", &owner.Remaining, &converted.Counts.Remaining},
		} {
			location := IdentityLocation{File: input.File, Line: node.Line, Field: field + "." + group.name, IntegrationID: id, List: group.name}
			list := mappingNodeValue(node, group.name)
			if list == nil {
				result.InsertedLists = append(result.InsertedLists, location)
				continue
			}
			if list.Kind != yaml.SequenceNode || list.ShortTag() != "!!seq" {
				return converted, facts, nodeError(input.File, list, location.Field, "must be a sequence; null is not an absent state list")
			}
			for j, item := range list.Content {
				if err := ctx.Err(); err != nil {
					return converted, facts, err
				}
				location.PointIndex, location.Line = j+1, item.Line
				location.Field = fmt.Sprintf("%s.%s[%d]", field, group.name, j+1)
				generated, err := migrationPointID(prefix, next)
				if err != nil {
					return converted, facts, nodeError(input.File, item, location.Field, err.Error())
				}
				point, textField, err := convertMigrationPoint(input.File, item, location.Field, generated)
				if err != nil {
					return converted, facts, err
				}
				if textField == "text" {
					if first, found := seenText[point.Description]; found {
						return converted, facts, identityConflict(location, "duplicate v1 task text across canonical state lists", first)
					}
					seenText[point.Description] = location
				}
				*group.points = append(*group.points, point)
				*group.count++
				pointLocation := location
				pointLocation.Field += ".id"
				facts.Points = append(facts.Points, PointIdentity{ID: point.ID, Location: pointLocation})
				if point.LegacyID != nil {
					legacyLocation := location
					legacyLocation.Field += ".id"
					if original := mappingNodeValue(item, "id"); original != nil {
						legacyLocation.Line = original.Line
					}
					facts.LegacyIDs = append(facts.LegacyIDs, LegacyIdentity{ID: *point.LegacyID, PointID: point.ID, Location: legacyLocation})
				}
				result.Identities = append(result.Identities, MigrationPointIdentity{Source: location, CanonicalID: point.ID.String(), LegacyID: clonePointer(point.LegacyID), SourceTextField: textField})
				next.Add(next, big.NewInt(1))
			}
		}
		converted.Integrations = append(converted.Integrations, owner)
	}
	converted.NextPointID = PositiveInteger{decimal: next.String()}
	return converted, facts, nil
}

// convertMigrationPoint accepts only v1's explicit scalar or two-field keyed
// forms. An authored expectation supplies its original task text and remains
// an explicit expectation; a description never manufactures one. New history,
// dates, evidence, versions, priorities, references and blockers stay absent.
// Contract: governance/governance-schema-v2.md §§4.2,11.1–11.2;
// governance/README.md "Checklist accounting"; cmd/yamlstatus/check.go checkChecklist.
func convertMigrationPoint(file string, node *yaml.Node, field string, id PointID) (WorkPoint, string, error) {
	var text string
	var legacy, expectation *string
	textField := "text"
	if node.Kind == yaml.ScalarNode {
		value, err := readText(file, node, field, true)
		if err != nil {
			return WorkPoint{}, "", err
		}
		text = value
	} else {
		fields, err := closedObject(file, node, field, []string{"id", "description", "expectation"}, []string{"id"})
		if err != nil {
			return WorkPoint{}, "", err
		}
		if len(fields) != 2 || (fields["description"] == nil) == (fields["expectation"] == nil) {
			return WorkPoint{}, "", nodeError(file, node, field, "expected text, {id, description} or {id, expectation}; conflicting or extra fields require review")
		}
		value, err := readText(file, fields["id"], field+".id", true)
		if err != nil {
			return WorkPoint{}, "", err
		}
		legacy = &value
		textField = "description"
		if fields["expectation"] != nil {
			textField = "expectation"
		}
		text, err = readText(file, fields[textField], field+"."+textField, true)
		if err != nil {
			return WorkPoint{}, "", err
		}
		if textField == "expectation" {
			value := text
			expectation = &value
		}
	}
	if migrationSwallowedItem.MatchString(text) {
		return WorkPoint{}, "", nodeError(file, node, field, "task contains a swallowed list marker; reconcile source before conversion")
	}
	// Deliberately encode only the allowed delta, then reuse the closed v2 model
	// decoder rather than defining a parallel work-point model or validation set.
	record := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Line: node.Line}
	setPointText(record, "id", id.String(), false)
	setPointText(record, "description", text, false)
	if legacy != nil {
		setPointText(record, "legacy_id", *legacy, false)
	}
	if expectation != nil {
		setPointText(record, "expectation", *expectation, false)
	}
	point, err := decodeRecord[WorkPoint](file, record, field)
	return point, textField, err
}
