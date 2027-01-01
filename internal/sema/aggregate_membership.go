package sema

// aggregateMembershipType reports a type whose values have parts and a fixed
// size, and whose existing equality a membership list uses: a struct, a fixed
// array or a union with payloads.
// Rules: rules/types/contracts.md — §§ 5(3), 7.
func aggregateMembershipType(typ Type) bool {
	if typ.Kind == ArrayType {
		if _, fixed := FixedArrayLength(typ); !fixed {
			return false
		}
	}
	return derivesEquality(typ) && EqualityComparable(typ) && TriviallyDestructible(typ)
}
