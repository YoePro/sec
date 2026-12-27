package semantic

// namedAggregateConversion reports whether two struct or union types differ
// only in nominal identity, as a named type and the aggregate it names do. The
// synthetic structs of union payloads are compared by their fields.
// Rules: rules/types/types.md — §§ 22.1, 25; rules/memory/layout.md — § 18.
func namedAggregateConversion(module *Module, source, target TypeID) bool {
	return source != target && sameAggregateShape(module, source, target)
}

// sameAggregateShape compares fields or variants in declaration order.
// Rules: rules/types/types.md — §§ 22.1, 25; rules/memory/layout.md — § 18.
func sameAggregateShape(module *Module, left, right TypeID) bool {
	if left == right {
		return true
	}
	if first, ok := structDefinition(module, left); ok {
		second, ok := structDefinition(module, right)
		if !ok || len(first.Fields) != len(second.Fields) {
			return false
		}
		for index, field := range first.Fields {
			if field.Name != second.Fields[index].Name || field.Type != second.Fields[index].Type {
				return false
			}
		}
		return true
	}
	first, ok := unionDefinitionOf(module, left)
	if !ok {
		return false
	}
	second, ok := unionDefinitionOf(module, right)
	if !ok || len(first.Variants) != len(second.Variants) {
		return false
	}
	for index, variant := range first.Variants {
		other := second.Variants[index]
		if variant.Name != other.Name || variant.Kind != other.Kind || (variant.Payload == 0) != (other.Payload == 0) ||
			variant.Payload != 0 && !sameAggregateShape(module, variant.Payload, other.Payload) {
			return false
		}
	}
	return true
}
