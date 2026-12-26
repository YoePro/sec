package governance

import "gopkg.in/yaml.v3"

func nodeError(file string, node *yaml.Node, field, message string) error {
	line := 0
	if node != nil {
		line = node.Line
	}
	return &Diagnostic{File: file, Line: line, Field: field, Message: message}
}

func childField(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

// closedObject is a transient decoder lookup, never an extension bag in a model.
// It rejects every unknown key and missing required field before returning data.
// Contract: governance/governance-schema-v2.md §§2.1,2.3.
func closedObject(file string, node *yaml.Node, field string, allowed, required []string) (map[string]*yaml.Node, error) {
	if node.Kind != yaml.MappingNode || node.ShortTag() != "!!map" {
		return nil, nodeError(file, node, field, "must be a mapping")
	}
	known := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		known[name] = true
	}
	values := make(map[string]*yaml.Node, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
			return nil, nodeError(file, key, field, "mapping keys must be text")
		}
		if !known[key.Value] {
			return nil, nodeError(file, key, childField(field, key.Value), "unknown field")
		}
		values[key.Value] = node.Content[i+1]
	}
	for _, name := range required {
		if values[name] == nil {
			return nil, nodeError(file, node, childField(field, name), "required field is missing")
		}
	}
	return values, nil
}

func clonePointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
