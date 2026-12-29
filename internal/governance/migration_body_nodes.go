package governance

import (
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

type MigrationFieldAccount struct {
	Source       IdentityLocation
	Destinations []string
	Disposition  string
}
type migrationBody struct {
	current         string
	file, field, id string
	output          *yaml.Node
	accounts        []MigrationFieldAccount
	bugs            *BugRegistry
}

func migrationMap() *yaml.Node  { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }
func migrationList() *yaml.Node { return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"} }
func migrationNodeCopy(node *yaml.Node) *yaml.Node {
	copy := *node
	copy.Content = make([]*yaml.Node, len(node.Content))
	for i, child := range node.Content {
		copy.Content[i] = migrationNodeCopy(child)
	}
	return &copy
}

// parent and put preserve explicit source ordering and compare aliases by decoded
// values, including scalar types. Conflicting aliases are never last-write-wins.
// Contract: governance/governance-schema-v2.md §§11.1–11.7.
func (b *migrationBody) parent(destination string) (*yaml.Node, string, error) {
	parts := strings.Split(destination, ".")
	node := b.output
	for _, key := range parts[:len(parts)-1] {
		next := mappingNodeValue(node, key)
		if next == nil {
			next = migrationMap()
			replacePointField(node, key, next)
		}
		if next.Kind != yaml.MappingNode {
			return nil, "", nodeError(b.file, next, b.field+"."+destination, "conflicting destination shape")
		}
		node = next
	}
	return node, parts[len(parts)-1], nil
}
func (b *migrationBody) put(destination string, node *yaml.Node) error {
	parent, key, err := b.parent(destination)
	if err != nil {
		return err
	}
	if old := mappingNodeValue(parent, key); old != nil {
		var first, second any
		if err := old.Decode(&first); err != nil {
			return err
		}
		if err := node.Decode(&second); err != nil {
			return err
		}
		if !reflect.DeepEqual(first, second) {
			return nodeError(b.file, node, b.field+"."+destination, "conflicting legacy aliases require source reconciliation")
		}
		return nil
	}
	replacePointField(parent, key, migrationNodeCopy(node))
	return nil
}
func (b *migrationBody) append(destination string, nodes ...*yaml.Node) error {
	parent, key, err := b.parent(destination)
	if err != nil {
		return err
	}
	list := mappingNodeValue(parent, key)
	if list == nil {
		list = migrationList()
		replacePointField(parent, key, list)
	}
	if list.Kind != yaml.SequenceNode {
		return nodeError(b.file, list, b.field+"."+destination, "conflicting list destination")
	}
	for _, node := range nodes {
		list.Content = append(list.Content, migrationNodeCopy(node))
	}
	return nil
}
func (b *migrationBody) text(node *yaml.Node) (string, error) {
	return readText(b.file, node, b.sourceField(), true)
}
func (b *migrationBody) texts(node *yaml.Node) ([]*yaml.Node, error) {
	if node.Kind != yaml.SequenceNode || node.ShortTag() != "!!seq" {
		return nil, nodeError(b.file, node, b.sourceField(), "expected a text sequence; ambiguous scalar/map/null requires review")
	}
	for _, child := range node.Content {
		if _, err := b.text(child); err != nil {
			return nil, err
		}
	}
	return node.Content, nil
}
func (b *migrationBody) record(node *yaml.Node, allowed, required []string) (map[string]*yaml.Node, error) {
	return closedObject(b.file, node, b.sourceField(), allowed, required)
}
func (b *migrationBody) list(node *yaml.Node) error {
	if node.Kind != yaml.SequenceNode || node.ShortTag() != "!!seq" {
		return nodeError(b.file, node, b.field, "expected a sequence")
	}
	return nil
}
func (b *migrationBody) textList(destination string, node *yaml.Node) error {
	items, err := b.texts(node)
	if err != nil {
		return err
	}
	return b.append(destination, items...)
}
func (b *migrationBody) textOne(destination string, node *yaml.Node) error {
	if _, err := b.text(node); err != nil {
		return err
	}
	return b.append(destination, node)
}
func (b *migrationBody) scalar(destination string, node *yaml.Node) error {
	if _, err := b.text(node); err != nil {
		return err
	}
	return b.put(destination, node)
}
func (b *migrationBody) date(destination string, node *yaml.Node) error {
	date, err := readDate(b.file, node, b.sourceField())
	if err != nil {
		return err
	}
	value := pointText(date.String())
	value.Style = yaml.DoubleQuotedStyle
	value.Line = node.Line
	return b.put(destination, value)
}
func migrationRecord(values ...string) *yaml.Node {
	node := migrationMap()
	for i := 0; i < len(values); i += 2 {
		setPointText(node, values[i], values[i+1], false)
	}
	return node
}
func migrationLocation(file, owner, field string, node *yaml.Node) IdentityLocation {
	return IdentityLocation{File: file, Line: node.Line, Field: field, IntegrationID: owner}
}
func (b *migrationBody) account(key string, node *yaml.Node, disposition string, destinations ...string) {
	b.accounts = append(b.accounts, MigrationFieldAccount{Source: migrationLocation(b.file, b.id, b.field+"."+key, node), Destinations: destinations, Disposition: disposition})
}
func migrationPointList(points []WorkPoint) *yaml.Node {
	list := migrationList()
	for _, point := range points {
		record := migrationRecord("id", point.ID.String(), "description", point.Description)
		if point.LegacyID != nil {
			setPointText(record, "legacy_id", *point.LegacyID, false)
		}
		if point.Expectation != nil {
			setPointText(record, "expectation", *point.Expectation, false)
		}
		list.Content = append(list.Content, record)
	}
	return list
}
func migrationConversionError(file string, err error) Diagnostic {
	if diagnostic, ok := err.(*Diagnostic); ok {
		return *diagnostic
	}
	return Diagnostic{File: file, Message: fmt.Sprint(err)}
}

func (b *migrationBody) sourceField() string {
	if b.current != "" {
		return b.field + "." + b.current
	}
	return b.field
}
