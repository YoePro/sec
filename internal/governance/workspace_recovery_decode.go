package governance

import (
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// checkRecoveryFields validates exact JSON names and required presence using
// only these explicitly named receipt types. encoding/json alone accepts
// case-insensitive aliases and does not reject missing boolean policy fields.
// Contract: governance/governance-schema-v2.md §10, verified safe recovery.
func checkRecoveryFields(node *yaml.Node, typ reflect.Type, field string) error {
	if typ.Kind() == reflect.Pointer {
		return checkRecoveryFields(node, typ.Elem(), field)
	}
	if typ.Kind() == reflect.Slice {
		if node.Kind != yaml.SequenceNode {
			return fmt.Errorf("%s must be a sequence", field)
		}
		for i, child := range node.Content {
			if err := checkRecoveryFields(child, typ.Elem(), fmt.Sprintf("%s[%d]", field, i+1)); err != nil {
				return err
			}
		}
	}
	if typ.Kind() != reflect.Struct {
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("%s must be a mapping", field)
	}
	known := map[string]reflect.Type{}
	for i := 0; i < typ.NumField(); i++ {
		member := typ.Field(i)
		name, options, _ := strings.Cut(member.Tag.Get("json"), ",")
		known[name] = member.Type
		if options != "omitempty" && mappingNodeValue(node, name) == nil {
			return fmt.Errorf("%s lacks %s", field, name)
		}
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		name := node.Content[i].Value
		member, exists := known[name]
		if !exists {
			return fmt.Errorf("unknown recovery field %s.%s", field, name)
		}
		if err := checkRecoveryFields(node.Content[i+1], member, field+"."+name); err != nil {
			return err
		}
	}
	return nil
}
