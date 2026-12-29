package governance

import (
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	versionType    = reflect.TypeFor[Version]()
	dateType       = reflect.TypeFor[Date]()
	pointIDType    = reflect.TypeFor[PointID]()
	decisionIDType = reflect.TypeFor[DecisionID]()
	bugIDType      = reflect.TypeFor[BugID]()
)

// decodeRecord follows only the fields of the named typed contract. Transient
// node lookups never survive as extension/legacy bags. It validates every
// nested record/list member and fails rather than publishing a partial model.
// Contract: governance/governance-schema-v2.md §§2,4,5.
func decodeRecord[T any](file string, node *yaml.Node, field string) (T, error) {
	var zero T
	value, err := decodeValue(file, node, field, reflect.TypeFor[T](), "")
	if err != nil {
		return zero, err
	}
	return value.Interface().(T), nil
}

func decodeValue(file string, node *yaml.Node, field string, typ reflect.Type, flags string) (reflect.Value, error) {
	fail := func(message string) (reflect.Value, error) {
		return reflect.Value{}, nodeError(file, node, field, message)
	}
	if node.ShortTag() == "!!null" {
		return fail("null is not a value; omit an unknown optional field")
	}
	if typ.Kind() == reflect.Pointer {
		value, err := decodeValue(file, node, field, typ.Elem(), flags)
		if err != nil {
			return reflect.Value{}, err
		}
		pointer := reflect.New(typ.Elem())
		pointer.Elem().Set(value)
		return pointer, nil
	}
	switch typ {
	case versionType:
		value, err := readVersion(file, node, field)
		return reflect.ValueOf(value), err
	case dateType:
		value, err := readDate(file, node, field)
		return reflect.ValueOf(value), err
	case pointIDType:
		text, err := readText(file, node, field, true)
		if err != nil {
			return reflect.Value{}, err
		}
		id, err := ParsePointID(text)
		if err != nil {
			return fail(err.Error())
		}
		return reflect.ValueOf(id), nil
	case decisionIDType, bugIDType:
		text, err := readText(file, node, field, true)
		if err != nil {
			return reflect.Value{}, err
		}
		if typ == decisionIDType && !decisionPattern.MatchString(text) {
			return fail("must be a decision ID in the existing MD-NNN namespace")
		}
		if typ == bugIDType && !bugPattern.MatchString(text) {
			return fail("must be a bug-register ID in BUG-000001 form, not a correction or audit finding")
		}
		value := reflect.New(typ).Elem()
		value.SetString(text)
		return value, nil
	}
	switch typ.Kind() {
	case reflect.String:
		text, err := readText(file, node, field, hasFlag(flags, "required") || hasFlag(flags, "nonempty"))
		if err != nil {
			return reflect.Value{}, err
		}
		for _, flag := range strings.Split(flags, ",") {
			if options, ok := strings.CutPrefix(flag, "enum="); ok && !containsText(strings.Split(options, "|"), text) {
				return fail("must be one of " + strings.ReplaceAll(options, "|", ", "))
			}
		}
		value := reflect.New(typ).Elem()
		value.SetString(text)
		return value, nil
	case reflect.Bool:
		if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!bool" {
			return fail("must be a boolean")
		}
		var value bool
		if err := node.Decode(&value); err != nil {
			return fail("must be a boolean")
		}
		return reflect.ValueOf(value), nil
	case reflect.Slice:
		if node.Kind != yaml.SequenceNode || node.ShortTag() != "!!seq" {
			return fail("must be a sequence")
		}
		values := reflect.MakeSlice(typ, len(node.Content), len(node.Content))
		for i, child := range node.Content {
			value, err := decodeValue(file, child, fmt.Sprintf("%s[%d]", field, i+1), typ.Elem(), "required")
			if err != nil {
				return reflect.Value{}, err
			}
			values.Index(i).Set(value)
		}
		return values, nil
	case reflect.Struct:
		var allowed, required []string
		for i := 0; i < typ.NumField(); i++ {
			member := typ.Field(i)
			name, _, _ := strings.Cut(member.Tag.Get("yaml"), ",")
			if name == "" {
				return fail("internal schema field lacks an explicit name")
			}
			allowed = append(allowed, name)
			if hasFlag(member.Tag.Get("gov"), "required") {
				required = append(required, name)
			}
		}
		fields, err := closedObject(file, node, field, allowed, required)
		if err != nil {
			return reflect.Value{}, err
		}
		value := reflect.New(typ).Elem()
		for i := 0; i < typ.NumField(); i++ {
			member := typ.Field(i)
			name, _, _ := strings.Cut(member.Tag.Get("yaml"), ",")
			child := fields[name]
			if child == nil {
				continue
			}
			decoded, err := decodeValue(file, child, childField(field, name), member.Type, member.Tag.Get("gov"))
			if err != nil {
				return reflect.Value{}, err
			}
			value.Field(i).Set(decoded)
		}
		if !meaningfulRecord(value) {
			return fail("record must contain meaningful information")
		}
		if err := validateRecord(file, node, field, value.Interface(), fields); err != nil {
			return reflect.Value{}, err
		}
		return value, nil
	default:
		return fail("unsupported internal schema type " + typ.String())
	}
}

func hasFlag(flags, name string) bool { return containsText(strings.Split(flags, ","), name) }
func containsText(values []string, text string) bool {
	for _, value := range values {
		if value == text {
			return true
		}
	}
	return false
}

// meaningfulRecord rejects empty placeholder objects while keeping explicit
// false facts and declared empty sequences, including sparse historical records.
// Contract: governance/governance-schema-v2.md §§2.1,2.3,5.
func meaningfulRecord(value reflect.Value) bool {
	switch value.Type() {
	case versionType:
		return value.Interface().(Version).text != ""
	case dateType:
		return value.Interface().(Date).text != ""
	case pointIDType:
		return value.Interface().(PointID).text != ""
	}
	switch value.Kind() {
	case reflect.Pointer:
		return !value.IsNil() && (value.Elem().Kind() == reflect.Bool || meaningfulRecord(value.Elem()))
	case reflect.Slice:
		return !value.IsNil()
	case reflect.String:
		return strings.TrimSpace(value.String()) != ""
	case reflect.Bool:
		return true
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			if meaningfulRecord(value.Field(i)) {
				return true
			}
		}
	}
	return false
}

func validateRecord(file string, node *yaml.Node, field string, value any, fields map[string]*yaml.Node) error {
	switch value := value.(type) {
	case DecisionRecord:
		if value.Version != nil {
			if _, err := ParseVersion(*value.Version); err != nil {
				return nodeError(file, fields["version"], childField(field, "version"), err.Error())
			}
		}
	case RequiredTest:
		if (value.Description == nil || strings.TrimSpace(*value.Description) == "") && (value.Expectation == nil || strings.TrimSpace(*value.Expectation) == "") {
			return nodeError(file, node, field, "test record requires a description or expectation")
		}
	case WorkPoint:
		seen := map[PointID]bool{}
		for i, id := range value.DependsOn {
			if id == value.ID || seen[id] {
				return nodeError(file, fields["depends_on"].Content[i], fmt.Sprintf("%s.depends_on[%d]", field, i+1), "hard dependencies cannot repeat or reference the point itself")
			}
			seen[id] = true
		}
	}
	return nil
}

// cloneRecord detaches every pointer and slice without serialization that could
// fabricate absent values, alter text or change date/version representations.
func cloneRecord[T any](record T) T { return cloneValue(reflect.ValueOf(record)).Interface().(T) }
func cloneValue(value reflect.Value) reflect.Value {
	copy := reflect.New(value.Type()).Elem()
	copy.Set(value)
	switch value.Kind() {
	case reflect.Pointer:
		if !value.IsNil() {
			copy = reflect.New(value.Type().Elem())
			copy.Elem().Set(cloneValue(value.Elem()))
		}
	case reflect.Slice:
		if !value.IsNil() {
			copy = reflect.MakeSlice(value.Type(), value.Len(), value.Len())
			for i := 0; i < value.Len(); i++ {
				copy.Index(i).Set(cloneValue(value.Index(i)))
			}
		}
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			if value.Type().Field(i).IsExported() {
				copy.Field(i).Set(cloneValue(value.Field(i)))
			}
		}
	}
	return copy
}
