package governance

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type ImplementationScope string

const (
	CompilerScope      ImplementationScope = "compiler"
	LibraryScope       ImplementationScope = "library"
	IndexLocal         Coverage            = "index-local-only"
	FragmentHeaderOnly Coverage            = "fragment-header-only"
)

type StatusDescriptions struct {
	Implemented, Partial, Planned *string
}

type LegacyMigration struct {
	Completed *Date
	Policy    *string
}

type FragmentRegistration struct {
	Path, Owns, PointPrefix string
	ImplementationScope     ImplementationScope
	ScopeExplicit           bool
	NextPointID             PositiveInteger
}

// IndexSnapshot is a detached typed view, not a mutable live registry or proof
// of filesystem completeness, issued-ID counters or dependency validity.
// Contract: governance/governance-schema-v2.md §§3.1,4.3,9.
type IndexSnapshot struct {
	SchemaVersion        SchemaVersion
	Purpose              *string
	StatusValues         *StatusDescriptions
	LegacyMigration      *LegacyMigration
	DefaultTargetVersion Version
	Fragments            []FragmentRegistration
}

type Index struct{ data IndexSnapshot }

func (i *Index) Coverage() Coverage {
	if i == nil {
		return ""
	}
	return IndexLocal
}

// Snapshot detaches optional records and the registration sequence so a caller
// cannot mutate the defaults used by subsequent fragment-header consumers.
func (i *Index) Snapshot() IndexSnapshot {
	data := i.data
	data.Purpose = clonePointer(data.Purpose)
	if values := data.StatusValues; values != nil {
		data.StatusValues = &StatusDescriptions{clonePointer(values.Implemented), clonePointer(values.Partial), clonePointer(values.Planned)}
	}
	if migration := data.LegacyMigration; migration != nil {
		data.LegacyMigration = &LegacyMigration{clonePointer(migration.Completed), clonePointer(migration.Policy)}
	}
	data.Fragments = append([]FragmentRegistration{}, data.Fragments...)
	return data
}

var prefixPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]*$`)

// ParseV2Index validates the complete closed local index and each registration.
// It performs no file discovery or ID allocation, and never enables v2 in CLI
// consumers still using their established v1 adapters.
// Contract: governance/governance-schema-v2.md §§2,3.1–3.2,9.
func ParseV2Index(file string, source []byte) (*Index, error) {
	doc, err := LoadDocument(file, source, IndexDocument, 0)
	if err != nil {
		return nil, err
	}
	if doc.Version != SchemaV2 {
		return nil, nodeError(file, doc.Syntax.Root, "schema_version", "this local model requires schema version 2")
	}
	fields, err := closedObject(file, doc.Syntax.Root, "", []string{"schema_version", "purpose", "status_values", "legacy_migration", "default_target_version", "fragments"}, []string{"schema_version", "default_target_version", "fragments"})
	if err != nil {
		return nil, err
	}
	data := IndexSnapshot{SchemaVersion: SchemaV2}
	if data.Purpose, err = readOptionalText(file, fields["purpose"], "purpose"); err != nil {
		return nil, err
	}
	if data.DefaultTargetVersion, err = readVersion(file, fields["default_target_version"], "default_target_version"); err != nil {
		return nil, err
	}
	if node := fields["status_values"]; node != nil {
		values, err := closedObject(file, node, "status_values", []string{"implemented", "partial", "planned"}, nil)
		if err != nil {
			return nil, err
		}
		descriptions := &StatusDescriptions{}
		meaningful := false
		for _, field := range []struct {
			name  string
			value **string
		}{
			{"implemented", &descriptions.Implemented}, {"partial", &descriptions.Partial}, {"planned", &descriptions.Planned},
		} {
			text, err := readOptionalText(file, values[field.name], "status_values."+field.name)
			if err != nil {
				return nil, err
			}
			*field.value = text
			meaningful = meaningful || (text != nil && strings.TrimSpace(*text) != "")
		}
		if !meaningful {
			return nil, nodeError(file, node, "status_values", "record must contain meaningful information")
		}
		data.StatusValues = descriptions
	}
	if node := fields["legacy_migration"]; node != nil {
		values, err := closedObject(file, node, "legacy_migration", []string{"completed", "policy"}, nil)
		if err != nil {
			return nil, err
		}
		migration := &LegacyMigration{}
		if completed := values["completed"]; completed != nil {
			date, err := readDate(file, completed, "legacy_migration.completed")
			if err != nil {
				return nil, err
			}
			migration.Completed = &date
		}
		if migration.Policy, err = readOptionalText(file, values["policy"], "legacy_migration.policy"); err != nil {
			return nil, err
		}
		if migration.Completed == nil && (migration.Policy == nil || strings.TrimSpace(*migration.Policy) == "") {
			return nil, nodeError(file, node, "legacy_migration", "record must contain meaningful information")
		}
		data.LegacyMigration = migration
	}
	list := fields["fragments"]
	if list.Kind != yaml.SequenceNode || list.ShortTag() != "!!seq" {
		return nil, nodeError(file, list, "fragments", "must be a sequence of fragment registrations")
	}
	data.Fragments = make([]FragmentRegistration, 0, len(list.Content))
	paths, prefixes := map[string]bool{}, map[string]bool{}
	for i, node := range list.Content {
		field := fmt.Sprintf("fragments[%d]", i+1)
		registration, err := readRegistration(file, node, field)
		if err != nil {
			return nil, err
		}
		if paths[registration.Path] {
			return nil, nodeError(file, node, field+".path", "fragment path is registered more than once")
		}
		if prefixes[registration.PointPrefix] {
			return nil, nodeError(file, node, field+".point_prefix", "point prefix is registered more than once")
		}
		paths[registration.Path], prefixes[registration.PointPrefix] = true, true
		data.Fragments = append(data.Fragments, registration)
	}
	return &Index{data: data}, nil
}

func readRegistration(file string, node *yaml.Node, field string) (FragmentRegistration, error) {
	var result FragmentRegistration
	values, err := closedObject(file, node, field, []string{"path", "owns", "implementation_scope", "point_prefix", "next_point_id"}, []string{"path", "owns", "point_prefix", "next_point_id"})
	if err != nil {
		return result, err
	}
	raw, err := readText(file, values["path"], field+".path", true)
	if err != nil {
		return result, err
	}
	if problem := v2FragmentPathProblem(raw); problem != "" {
		return result, nodeError(file, values["path"], field+".path", problem)
	}
	result.Path = raw
	if result.Owns, err = readText(file, values["owns"], field+".owns", true); err != nil {
		return result, err
	}
	result.ImplementationScope = CompilerScope
	if scope := values["implementation_scope"]; scope != nil {
		text, err := readText(file, scope, field+".implementation_scope", true)
		if err != nil {
			return result, err
		}
		if text != string(CompilerScope) && text != string(LibraryScope) {
			return result, nodeError(file, scope, field+".implementation_scope", "must be compiler or library")
		}
		result.ImplementationScope, result.ScopeExplicit = ImplementationScope(text), true
	}
	if result.PointPrefix, err = readText(file, values["point_prefix"], field+".point_prefix", true); err != nil {
		return result, err
	}
	if !prefixPattern.MatchString(result.PointPrefix) {
		return result, nodeError(file, values["point_prefix"], field+".point_prefix", "must match ^[A-Z][A-Z0-9]*$")
	}
	if result.NextPointID, err = readPositiveInteger(file, values["next_point_id"], field+".next_point_id"); err != nil {
		return result, err
	}
	return result, nil
}
