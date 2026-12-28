package ast

import "strings"

// TypeArgumentText writes a type name with its arguments where the source has
// them: owners counts the arguments of each enclosing type, outermost first,
// so `Box.Mark` with one owner argument is `Box[int].Mark`.
// Rules: rules/declarations/generics.md — §§ 3, 5.
func TypeArgumentText(name string, owners []int, arguments []string) string {
	list := func(values []string) string {
		if len(values) == 0 {
			return ""
		}
		return "[" + strings.Join(values, ", ") + "]"
	}
	parts := strings.Split(name, ".")
	first := len(parts) - 1 - len(owners)
	for index, count := range owners {
		if first+index < 0 || count > len(arguments) {
			break
		}
		parts[first+index] += list(arguments[:count])
		arguments = arguments[count:]
	}
	return strings.Join(parts, ".") + list(arguments)
}

// OwnerArgumentCount is how many arguments belong to enclosing types.
// Rules: rules/declarations/generics.md — § 5.
func OwnerArgumentCount(owners []int) int {
	total := 0
	for _, count := range owners {
		total += count
	}
	return total
}

// NestedOwnerArguments adds the arguments of one more enclosing type. A
// nongeneric outermost type contributes nothing.
// Rules: rules/declarations/generics.md — § 5.
func NestedOwnerArguments(owners []int, own int) []int {
	if len(owners) == 0 && own == 0 {
		return nil
	}
	return append(append([]int(nil), owners...), own)
}

// OwnerTypeReference is the type before the member name, with the arguments
// written at every level: `Box[int].Mark` in `Box[int].Mark.Make`.
// It keeps the type reading of an ambiguous `Name[Index].Member`.
// Rules: rules/declarations/generics.md — §§ 3, 5, 9.
func (me *MemberExpression) OwnerTypeReference() (*TypeReference, bool) {
	object := me.Object
	if indexed, ok := object.(*IndexExpression); ok && len(me.OwnerGenericArguments) > 0 {
		object = indexed.Left
	}
	var owner *TypeReference
	switch object := object.(type) {
	case *Identifier:
		owner = &TypeReference{Token: object.Token, NameToken: object.Token, Name: object.Value}
	case *MemberExpression:
		outer, ok := object.OwnerTypeReference()
		if !ok || object.Property == nil {
			return nil, false
		}
		owner = outer.Nested(object.Property)
	default:
		return nil, false
	}
	owner.TypeArgs = append(append([]*TypeReference(nil), owner.TypeArgs...), me.OwnerGenericArguments...)
	return owner, true
}

// Nested names a type declared inside the referenced one.
// Rules: rules/declarations/generics.md — § 5; rules/declarations/impl.md — § 9.
func (ref *TypeReference) Nested(name *Identifier) *TypeReference {
	own := len(ref.TypeArgs) - OwnerArgumentCount(ref.OwnerArguments)
	return &TypeReference{
		Token: ref.Token, NameToken: name.Token, Name: ref.Name + "." + name.Value,
		TypeArgs: ref.TypeArgs, OwnerArguments: NestedOwnerArguments(ref.OwnerArguments, own),
	}
}
