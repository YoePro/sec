package governance

import (
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// report values retain scalar tags and exact lexical text, avoiding integer or
// timestamp coercion and recording every nested source record by JSON pointer.
// They describe source information, not additional canonical work points.
// Contract: governance/governance-schema-v2.md §§2.1,12.
func migrationReportValue(node *yaml.Node) MigrationReportValue {
	value := MigrationReportValue{Kind: node.ShortTag()}
	switch node.Kind {
	case yaml.MappingNode:
		value.Fields = []MigrationReportValueField{}
		for i := 0; i < len(node.Content); i += 2 {
			value.Fields = append(value.Fields, MigrationReportValueField{Key: node.Content[i].Value, KeyKind: node.Content[i].ShortTag(), Value: migrationReportValue(node.Content[i+1])})
		}
	case yaml.SequenceNode:
		value.Items = []MigrationReportValue{}
		for _, child := range node.Content {
			value.Items = append(value.Items, migrationReportValue(child))
		}
	default:
		value.Text = node.Value
	}
	return value
}
func migrationReportPointer(parent, key string) string {
	return parent + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}
func migrationReportRecords(node *yaml.Node, pointer string) []MigrationReportRecord {
	records := []MigrationReportRecord{{Pointer: pointer, Kind: node.ShortTag(), Line: node.Line}}
	if node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			records = append(records, migrationReportRecords(node.Content[i+1], migrationReportPointer(pointer, node.Content[i].Value))...)
		}
	}
	if node.Kind == yaml.SequenceNode {
		for i, child := range node.Content {
			records = append(records, migrationReportRecords(child, migrationReportNumber(pointer, i))...)
		}
	}
	return records
}
func migrationReportLookup(root *yaml.Node, destination string) *yaml.Node {
	if destination == "derived" {
		return nil
	}
	node := root
	for _, key := range strings.Split(destination, ".") {
		if node == nil || node.Kind != yaml.MappingNode {
			return nil
		}
		node = mappingNodeValue(node, key)
	}
	return node
}
func migrationReportField(key string, node *yaml.Node, pointer string, after *yaml.Node, disposition string, paths []string) MigrationReportField {
	field := MigrationReportField{Key: key, Pointer: pointer, Line: node.Line, Disposition: disposition, Mapping: "governance-schema-v2.md §11", Source: migrationReportValue(node), Records: migrationReportRecords(node, pointer), Targets: []MigrationReportTarget{}}
	if disposition != "omitted-unknown" {
		for _, destination := range paths {
			if target := migrationReportLookup(after, destination); target != nil {
				field.Targets = append(field.Targets, MigrationReportTarget{Path: destination, Value: migrationReportValue(target)})
			}
		}
	}
	if disposition == "converted" && len(field.Targets) == 1 && reflect.DeepEqual(field.Source, field.Targets[0].Value) {
		field.Disposition = "equivalent"
	}
	return field
}
