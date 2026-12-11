package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Index schema (governance/README.md, "Fragment contract" and "Legacy
// ledger"): index.yaml registers fragment paths and ownership only.

// indexField is one key of index.yaml or of a fragments entry.
type indexField struct {
	name     string
	required bool
}

// indexSchema is the registry contract of one schema_version. A later
// version adds its own entry here; validation selects the contract by the
// declared version instead of assuming version 1.
type indexSchema struct {
	// fields are the top-level keys. Every other key is rejected so a
	// misspelled field (for example `fragment:`) is never ignored silently.
	fields []indexField
	// entryFields are the keys of one fragments entry.
	entryFields []indexField
	// scopes are the implementation_scope values; an entry without the
	// key is compiler implementation.
	scopes map[string]bool
}

// indexSchemas are the supported index.yaml contracts. Version 1 is the
// existing schema: governance/README.md requires schema_version and that the
// index "registers fragment paths and ownership" (path, owns);
// implementation_scope is library or compiler (README "Library scope" in
// cmd/yamlstatus); purpose, status_values and legacy_migration are the other
// keys index.yaml uses and are type-checked when present.
var indexSchemas = map[int]indexSchema{
	1: {
		fields: []indexField{
			{"schema_version", true}, {"purpose", false}, {"status_values", false},
			{"legacy_migration", false}, {"fragments", true},
		},
		entryFields: []indexField{{"path", true}, {"owns", true}, {"implementation_scope", false}},
		scopes:      map[string]bool{"compiler": true, "library": true},
	},
}

// supportedSchemaVersions are the schema_version values this yamlstatus
// reads, for index.yaml and for every fragment.
var supportedSchemaVersions = map[int]bool{1: true}

const indexFile = "index.yaml"

type governanceIndex struct {
	// present is false when the analyzed input has no index.yaml (a
	// standalone fragment or an unregistered directory); the other fields
	// are then nil and no registry rule applies.
	present   bool
	statuses  map[string]bool // status_values keys
	fragments map[string]bool // registered fragment paths, slash-separated and clean
	// library names fragments with implementation_scope: library, whose
	// integrations are not compiler implementation and stay out of the
	// implementation statistics.
	library map[string]bool
}

// readIndex loads and validates dir/index.yaml. A missing index (or a dir
// that is a single YAML file) is not an error: standalone analysis needs no
// registry. Every other defect is returned as a Problem naming the file,
// the field and the reason; the returned index then holds only the entries
// that validated, and callers must not trust it for accounting.
func readIndex(dir string) (governanceIndex, []Problem) {
	var index governanceIndex
	file := filepath.Join(dir, indexFile)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return index, nil
	}
	if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
		return index, nil
	}
	index.present = true
	var problems []Problem
	report := func(line int, field, format string, args ...interface{}) {
		problems = append(problems, Problem{File: file, Line: line, Field: field, Message: fmt.Sprintf(format, args...)})
	}
	document, err := loadDocument(file)
	if err != nil {
		report(0, "", "does not load: %s", strings.TrimPrefix(strings.TrimPrefix(err.Error(), file), ": "))
		return index, problems
	}
	root := document.Root
	if root.Kind != yaml.MappingNode {
		report(root.Line, "", "index.yaml must be a mapping, not a %s", kindName(root))
		return index, problems
	}
	version := mappingValue(root, "schema_version")
	if version == nil {
		report(root.Line, "schema_version", "required field is missing")
		return index, problems
	}
	if message := schemaVersionProblem(version); message != "" {
		// The remaining fields have no known contract to check against.
		report(version.Line, "schema_version", "%s", message)
		return index, problems
	}
	number, _ := strconv.Atoi(version.Value)
	schema := indexSchemas[number]
	known := map[string]bool{}
	for _, field := range schema.fields {
		known[field.name] = true
		if field.required && mappingValue(root, field.name) == nil {
			report(root.Line, field.name, "required field is missing")
		}
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if key := root.Content[i]; !known[key.Value] {
			report(key.Line, key.Value, "unknown index field for schema_version %d; index.yaml registers fragment paths and ownership only", number)
		}
	}
	if purpose := mappingValue(root, "purpose"); purpose != nil && !nonEmptyScalar(purpose) {
		report(purpose.Line, "purpose", "must be non-empty text, got %s", describeItem(purpose))
	}
	if migration := mappingValue(root, "legacy_migration"); migration != nil && migration.Kind != yaml.MappingNode {
		report(migration.Line, "legacy_migration", "must be a mapping, not a %s", kindName(migration))
	}
	if values := mappingValue(root, "status_values"); values != nil {
		index.statuses = map[string]bool{}
		switch {
		case values.Kind != yaml.MappingNode:
			report(values.Line, "status_values", "must be a mapping from status to its meaning, not a %s", kindName(values))
		case len(values.Content) == 0:
			report(values.Line, "status_values", "must define at least one status")
		}
		for i := 0; values.Kind == yaml.MappingNode && i+1 < len(values.Content); i += 2 {
			key, meaning := values.Content[i], values.Content[i+1]
			if strings.TrimSpace(key.Value) == "" {
				report(key.Line, "status_values", "a status name is empty")
				continue
			}
			if !nonEmptyScalar(meaning) {
				report(meaning.Line, "status_values."+key.Value, "must be non-empty text describing the status, got %s", describeItem(meaning))
			}
			index.statuses[key.Value] = true
		}
	}
	if list := mappingValue(root, "fragments"); list != nil {
		index.fragments = map[string]bool{}
		switch {
		case list.Kind != yaml.SequenceNode:
			report(list.Line, "fragments", "must be a list of fragment registrations, not a %s", kindName(list))
		case len(list.Content) == 0:
			report(list.Line, "fragments", "must register at least one fragment")
		}
		firstLine := map[string]int{}
		for position, entry := range list.Content {
			if list.Kind != yaml.SequenceNode {
				break
			}
			field := fmt.Sprintf("fragments[%d]", position+1)
			if entry.Kind != yaml.MappingNode {
				report(entry.Line, field, "must be a mapping with path and owns, not %s", describeItem(entry))
				continue
			}
			entryKnown := map[string]bool{}
			var names []string
			for _, entryField := range schema.entryFields {
				entryKnown[entryField.name] = true
				names = append(names, entryField.name)
				if entryField.required && mappingValue(entry, entryField.name) == nil {
					report(entry.Line, field+"."+entryField.name, "required field is missing")
				}
			}
			for i := 0; i+1 < len(entry.Content); i += 2 {
				if key := entry.Content[i]; !entryKnown[key.Value] {
					report(key.Line, field+"."+key.Value, "unknown fragment field; expected %s", strings.Join(names, ", "))
				}
			}
			if owns := mappingValue(entry, "owns"); owns != nil && !nonEmptyScalar(owns) {
				report(owns.Line, field+".owns", "must be non-empty text, got %s", describeItem(owns))
			}
			library := false
			if scope := mappingValue(entry, "implementation_scope"); scope != nil {
				if scope.Kind != yaml.ScalarNode || !schema.scopes[scope.Value] {
					report(scope.Line, field+".implementation_scope", "%s is not a valid implementation scope; use %s", describeItem(scope), strings.Join(sortedSet(schema.scopes), " or "))
				}
				library = scope.Kind == yaml.ScalarNode && scope.Value == "library"
			}
			pathNode := mappingValue(entry, "path")
			if pathNode == nil {
				continue
			}
			fragment, message := fragmentPathProblem(pathNode)
			if message != "" {
				report(pathNode.Line, field+".path", "%s", message)
				continue
			}
			if first, duplicate := firstLine[fragment]; duplicate {
				report(pathNode.Line, field+".path", "fragment %s is already registered at line %d", fragment, first)
				continue
			}
			firstLine[fragment] = pathNode.Line
			index.fragments[fragment] = true
			if library {
				if index.library == nil {
					index.library = map[string]bool{}
				}
				index.library[fragment] = true
			}
		}
	}
	return index, problems
}

// schemaVersionProblem validates a schema_version value; "" is valid.
func schemaVersionProblem(node *yaml.Node) string {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!int" {
		return fmt.Sprintf("must be an integer, got %s", describeItem(node))
	}
	version, err := strconv.Atoi(node.Value)
	if err != nil || !supportedSchemaVersions[version] {
		return fmt.Sprintf("version %s is not supported; supported: %s", node.Value, supportedVersionList())
	}
	return ""
}

func supportedVersionList() string {
	var versions []string
	for version := range supportedSchemaVersions {
		versions = append(versions, strconv.Itoa(version))
	}
	sort.Strings(versions)
	return strings.Join(versions, ", ")
}

// fragmentPathProblem returns the canonical slash-separated path of a
// registration, or why it is invalid: it must be a relative YAML file that
// stays inside the governance directory, outside the non-ledger registers,
// and is not the index itself.
func fragmentPathProblem(node *yaml.Node) (string, string) {
	if !nonEmptyScalar(node) {
		return "", fmt.Sprintf("must be a non-empty relative path, got %s", describeItem(node))
	}
	raw := filepath.ToSlash(node.Value)
	if strings.HasPrefix(raw, "/") || filepath.IsAbs(node.Value) || filepath.VolumeName(node.Value) != "" {
		return "", fmt.Sprintf("%q is absolute; register a path relative to the governance directory", node.Value)
	}
	clean := path.Clean(raw)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Sprintf("%q escapes the governance directory", node.Value)
	}
	if clean != raw {
		return "", fmt.Sprintf("%q is not canonical; write %q", node.Value, clean)
	}
	if ext := strings.ToLower(path.Ext(clean)); ext != ".yaml" && ext != ".yml" {
		return "", fmt.Sprintf("%q is not a YAML fragment", node.Value)
	}
	if clean == indexFile {
		return "", "index.yaml cannot register itself as a fragment"
	}
	if nonLedgerPath(clean) {
		return "", fmt.Sprintf("%q lies in a non-ledger register directory", node.Value)
	}
	return clean, ""
}

// registryProblems compares the registered fragments with the YAML files
// found below dir: every file must be registered and every registration
// must exist. It applies only when an index is present.
func registryProblems(dir string, files []string, index governanceIndex) []Problem {
	if !index.present || index.fragments == nil {
		return nil
	}
	var problems []Problem
	for _, file := range files {
		if isIndex(dir, file) {
			continue
		}
		if !index.fragments[relativeFragment(dir, file)] {
			problems = append(problems, Problem{File: file, Message: "fragment is not listed in index.yaml"})
		}
	}
	for _, listed := range sortedSet(index.fragments) {
		if !containsFragment(dir, files, listed) {
			problems = append(problems, Problem{File: filepath.Join(dir, indexFile), Field: "fragments", Message: fmt.Sprintf("listed fragment %s does not exist", listed)})
		}
	}
	return problems
}

// loadIndex returns the validated index of dir for statistics, selection
// and path queries. A structurally invalid index is an error: using it would
// silently misclassify fragments (for example their library scope).
// Registry agreement (missing or unregistered fragments) is reported by
// `yamlstatus check`. Without index.yaml it returns an empty index.
func loadIndex(dir string) (governanceIndex, error) {
	index, problems := readIndex(dir)
	return index, indexError(problems)
}

// indexError joins index problems into one error, or returns nil.
func indexError(problems []Problem) error {
	if len(problems) == 0 {
		return nil
	}
	lines := make([]string, len(problems))
	for i, problem := range problems {
		lines[i] = problem.String()
	}
	return fmt.Errorf("invalid governance index (run yamlstatus check):\n%s", strings.Join(lines, "\n"))
}
