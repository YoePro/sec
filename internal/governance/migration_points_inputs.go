package governance

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// migrationPointInputs requires an explicit v1 registry and its complete source
// set before tentative canonical allocation. It preserves registration order
// without claiming a filesystem inventory check or converting the live index.
// Contract: governance/governance-schema-v2.md §§2.2,3.1–3.2,11.1,12.
func migrationPointInputs(indexSource []byte, inputs []MigrationPointInput) ([]MigrationPointInput, error) {
	doc, err := LoadDocument("index.yaml", indexSource, IndexDocument, 0)
	if err != nil {
		return nil, err
	}
	if doc.Version != SchemaV1 {
		return nil, nodeError("index.yaml", doc.Syntax.Root, "schema_version", "point conversion requires an explicit schema 1 registry")
	}
	fields, err := closedObject("index.yaml", doc.Syntax.Root, "", []string{"schema_version", "purpose", "status_values", "legacy_migration", "fragments"}, []string{"schema_version", "fragments"})
	if err != nil {
		return nil, err
	}
	if value := fields["purpose"]; value != nil {
		if _, err := readText("index.yaml", value, "purpose", false); err != nil {
			return nil, err
		}
	}
	if values := fields["status_values"]; values != nil {
		entries, err := closedObject("index.yaml", values, "status_values", []string{"implemented", "partial", "planned"}, nil)
		if err != nil {
			return nil, err
		}
		for _, key := range []string{"implemented", "partial", "planned"} {
			if value := entries[key]; value != nil {
				if _, err := readText("index.yaml", value, "status_values."+key, false); err != nil {
					return nil, err
				}
			}
		}
	}
	if value := fields["legacy_migration"]; value != nil {
		entries, err := closedObject("index.yaml", value, "legacy_migration", []string{"completed", "policy"}, nil)
		if err != nil {
			return nil, err
		}
		if date := entries["completed"]; date != nil {
			if _, err := readDate("index.yaml", date, "legacy_migration.completed"); err != nil {
				return nil, err
			}
		}
		if policy := entries["policy"]; policy != nil {
			if _, err := readText("index.yaml", policy, "legacy_migration.policy", false); err != nil {
				return nil, err
			}
		}
	}
	list := fields["fragments"]
	if list.Kind != yaml.SequenceNode || list.ShortTag() != "!!seq" {
		return nil, nodeError("index.yaml", list, "fragments", "must be a sequence")
	}
	sources := map[string]MigrationPointInput{}
	for _, input := range inputs {
		if _, duplicate := sources[input.File]; duplicate {
			return nil, &Diagnostic{File: input.File, Field: "registration", Message: "duplicate conversion input"}
		}
		sources[input.File] = input
	}
	ordered := make([]MigrationPointInput, 0, len(list.Content))
	registered := map[string]bool{}
	for i, node := range list.Content {
		field := fmt.Sprintf("fragments[%d]", i+1)
		entry, err := closedObject("index.yaml", node, field, []string{"path", "owns", "implementation_scope"}, []string{"path", "owns"})
		if err != nil {
			return nil, err
		}
		file, err := readText("index.yaml", entry["path"], field+".path", true)
		if err != nil {
			return nil, err
		}
		if problem := v2FragmentPathProblem(file); problem != "" {
			return nil, nodeError("index.yaml", entry["path"], field+".path", problem)
		}
		if _, err := readText("index.yaml", entry["owns"], field+".owns", true); err != nil {
			return nil, err
		}
		if scope := entry["implementation_scope"]; scope != nil {
			value, err := readText("index.yaml", scope, field+".implementation_scope", true)
			if err != nil {
				return nil, err
			}
			if value != "compiler" && value != "library" {
				return nil, nodeError("index.yaml", scope, field+".implementation_scope", "must be compiler or library")
			}
		}
		if registered[file] {
			return nil, nodeError("index.yaml", entry["path"], field+".path", "duplicate registration")
		}
		registered[file] = true
		if _, approved := initialMigrationPrefixes[file]; !approved {
			return nil, nodeError("index.yaml", entry["path"], field+".point_prefix", "fragment has no approved initial migration prefix; obtain an explicit policy update")
		}
		input, found := sources[file]
		if !found {
			return nil, nodeError("index.yaml", entry["path"], field+".path", "registered fragment is missing from the conversion snapshot")
		}
		ordered = append(ordered, input)
	}
	for _, input := range inputs {
		if !registered[input.File] {
			return nil, &Diagnostic{File: input.File, Field: "registration", Message: "unregistered fragment in conversion snapshot"}
		}
	}
	return ordered, nil
}
