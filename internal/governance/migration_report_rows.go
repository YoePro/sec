package governance

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

func migrationReportAdd(to *MigrationReportCounts, from MigrationReportCounts) {
	to.Integrations += from.Integrations
	to.Implemented += from.Implemented
	to.Partial += from.Partial
	to.Remaining += from.Remaining
	to.Points += from.Points
	to.Verifications += from.Verifications
}
func migrationReportOwnerCounts(node *yaml.Node, verification string) MigrationReportCounts {
	result := MigrationReportCounts{Integrations: 1}
	for _, field := range []struct {
		name  string
		count *int
	}{{"implemented", &result.Implemented}, {"partial", &result.Partial}, {"remaining", &result.Remaining}, {verification, &result.Verifications}} {
		if list := mappingNodeValue(node, field.name); list != nil && list.Kind == yaml.SequenceNode {
			*field.count = len(list.Content)
		}
	}
	result.Points = result.Implemented + result.Partial + result.Remaining
	return result
}

// migrationReportFileRows keeps source field values and every nested logical
// record, rather than considering equal totals proof of semantic preservation.
// Actual canonical targets are shown only for a complete validated candidate.
// Contract: governance/governance-schema-v2.md §12.
func migrationReportFileRows(input MigrationPointInput, source, after *SyntaxDocument, registration *yaml.Node, points MigrationFragmentPoints, accounts []MigrationFieldAccount) (MigrationReportFile, error) {
	scope := "compiler"
	explicit := mappingNodeValue(registration, "implementation_scope")
	if explicit != nil {
		scope = explicit.Value
	}
	file := MigrationReportFile{File: input.File, SHA256: points.SHA256, Scope: scope, Owns: mappingNodeValue(registration, "owns").Value, ScopeExplicit: explicit != nil, Prefix: points.Prefix, NextPointID: points.NextPointID.String(), InputSchemaVersion: 1, InputSchemaInherited: points.SchemaInherited, Headers: []MigrationReportField{}, Integrations: []MigrationReportOwner{}}
	if after != nil {
		hash := migrationSourceHash(after.Source)
		version := 2
		file.CandidateSHA256 = &hash
		file.CandidateSchemaVersion = &version
		file.Counts.After = &MigrationReportCounts{}
	}
	var target *yaml.Node
	if after != nil {
		target = after.Root
	}
	owners := mappingNodeValue(source.Root, "integrations")
	for i := 0; i < len(source.Root.Content); i += 2 {
		key, node := source.Root.Content[i].Value, source.Root.Content[i+1]
		pointer := migrationReportPointer("", key)
		if key == "integrations" {
			row := MigrationReportField{Key: key, Pointer: pointer, Line: node.Line, Disposition: "container-accounted-by-integration-fields", Mapping: "governance-schema-v2.md §11", Source: MigrationReportValue{Kind: node.ShortTag()}, Records: []MigrationReportRecord{{Pointer: pointer, Line: node.Line, Kind: node.ShortTag()}}, Targets: []MigrationReportTarget{}}
			for j, owner := range owners.Content {
				row.Records = append(row.Records, MigrationReportRecord{Pointer: migrationReportNumber(pointer, j), Line: owner.Line, Kind: owner.ShortTag()})
			}
			file.Headers = append(file.Headers, row)
		} else {
			disposition := "converted"
			if after == nil {
				disposition = "not-compared"
			}
			file.Headers = append(file.Headers, migrationReportField(key, node, pointer, target, disposition, []string{key}))
		}
	}
	for i, owner := range owners.Content {
		row := MigrationReportOwner{ID: points.Integrations[i].ID, Line: owner.Line, Counts: MigrationReportComparison{Before: migrationReportOwnerCounts(owner, "verification")}, Fields: []MigrationReportField{}}
		if status := mappingNodeValue(owner, "status"); status != nil {
			value := status.Value
			row.OriginalStatus = &value
		}
		pointOwner := points.Integrations[i]
		derived := string(statusFromLists(Integration{Implemented: pointOwner.Implemented, Partial: pointOwner.Partial, Remaining: pointOwner.Remaining}))
		row.DerivedStatus = &derived
		var canonical *yaml.Node
		if after != nil {
			canonical = mappingNodeValue(after.Root, "integrations").Content[i]
			count := migrationReportOwnerCounts(canonical, "verifications")
			row.Counts.After = &count
			migrationReportAdd(file.Counts.After, count)
		}
		for j := 0; j < len(owner.Content); j += 2 {
			key, node := owner.Content[j].Value, owner.Content[j+1]
			disposition := "blocked"
			destinations := []string{}
			fieldName := fmt.Sprintf("integrations[%d].%s", i+1, key)
			for _, account := range accounts {
				if account.Source.File == input.File && account.Source.IntegrationID == row.ID && account.Source.Field == fieldName {
					disposition = account.Disposition
					destinations = account.Destinations
					break
				}
			}
			if after == nil && disposition == "converted" {
				disposition = "mapped-unvalidated"
			}
			pointer := migrationReportPointer(migrationReportNumber("/integrations", i), key)
			row.Fields = append(row.Fields, migrationReportField(key, node, pointer, canonical, disposition, destinations))
		}
		file.Integrations = append(file.Integrations, row)
		migrationReportAdd(&file.Counts.Before, row.Counts.Before)
	}
	for _, owner := range points.Integrations {
		for _, list := range [][]WorkPoint{owner.Implemented, owner.Partial, owner.Remaining} {
			for _, point := range list {
				value := point.ID.String()
				if file.FirstID == nil {
					first := value
					file.FirstID = &first
				}
				file.LastID = &value
			}
		}
	}
	return file, nil
}
