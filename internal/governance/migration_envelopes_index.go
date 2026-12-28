package governance

import "gopkg.in/yaml.v3"

// migrationIndexModel independently describes the intended typed index delta.
// The v1 context has already passed migrationPointInputs. Original omissions,
// exact text, explicit compiler scope and historical provenance remain distinct.
// Contract: governance/governance-schema-v2.md §§3.1–3.2,11.1.
func migrationIndexModel(node *yaml.Node, points MigrationPointSnapshot) (IndexSnapshot, error) {
	expected := IndexSnapshot{SchemaVersion: SchemaV2, DefaultTargetVersion: Version{text: InitialMigrationTargetVersion}, Fragments: []FragmentRegistration{}}
	var err error
	if expected.Purpose, err = readOptionalText("index.yaml", mappingNodeValue(node, "purpose"), "purpose"); err != nil {
		return IndexSnapshot{}, err
	}
	if values := mappingNodeValue(node, "status_values"); values != nil {
		expected.StatusValues = &StatusDescriptions{}
		for _, field := range []struct {
			name  string
			value **string
		}{{"implemented", &expected.StatusValues.Implemented}, {"partial", &expected.StatusValues.Partial}, {"planned", &expected.StatusValues.Planned}} {
			*field.value, err = readOptionalText("index.yaml", mappingNodeValue(values, field.name), "status_values."+field.name)
			if err != nil {
				return IndexSnapshot{}, err
			}
		}
	}
	if value := mappingNodeValue(node, "legacy_migration"); value != nil {
		expected.LegacyMigration = &LegacyMigration{}
		if date := mappingNodeValue(value, "completed"); date != nil {
			parsed, err := readDate("index.yaml", date, "legacy_migration.completed")
			if err != nil {
				return IndexSnapshot{}, err
			}
			expected.LegacyMigration.Completed = &parsed
		}
		expected.LegacyMigration.Policy, err = readOptionalText("index.yaml", mappingNodeValue(value, "policy"), "legacy_migration.policy")
		if err != nil {
			return IndexSnapshot{}, err
		}
	}
	registrations := mappingNodeValue(node, "fragments")
	for i, fragment := range points.Fragments {
		entry := registrations.Content[i]
		scope := CompilerScope
		scopeNode := mappingNodeValue(entry, "implementation_scope")
		if scopeNode != nil {
			scope = ImplementationScope(scopeNode.Value)
		}
		expected.Fragments = append(expected.Fragments, FragmentRegistration{Path: fragment.File, Owns: mappingNodeValue(entry, "owns").Value, PointPrefix: fragment.Prefix, NextPointID: fragment.NextPointID, ImplementationScope: scope, ScopeExplicit: scopeNode != nil})
	}
	return expected, nil
}
