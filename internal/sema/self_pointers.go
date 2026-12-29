package sema

// A struct may hold a raw pointer to its own type. While such a declaration is
// resolved, its own name stands for a type that is not known yet, and the
// pointer inside the finished type keeps that unfinished pointee by name. The
// type itself stays finite this way. completePointer replaces the pointee with
// the finished declaration one level at a time, where a pointer is used.
//
// Rules:
//   - rules/memory/raw_pointers.md — §§ 3-4 (the pointee type)
//   - rules/platform/ffi.md — §§ 15-17
func (a *Analyzer) completePointer(typ Type) Type {
	if typ.Kind != RawPtrType || len(typ.TypeArgs) != 1 {
		return typ
	}
	pointee := typ.TypeArgs[0]
	// A pointer to pointers, or to a fixed array of them.
	switch pointee.Kind {
	case RawPtrType:
		pointee = a.completePointer(pointee)
	case InvalidType:
		declared, known := a.types[pointee.Name]
		if !known || declared.Kind != StructType && declared.Kind != UnionType || pointee.Module != "" && declared.Module != pointee.Module {
			return typ
		}
		if len(pointee.TypeArgs) != 0 {
			if len(declared.GenericParameters) != len(pointee.TypeArgs) {
				return typ
			}
			declared.TypeArgs = pointee.TypeArgs
			declared = a.instantiateGenericType(declared)
		}
		pointee = declared
	default:
		return typ
	}
	typ.TypeArgs = []Type{pointee}
	return typ
}

// CompletePointer is a raw pointer type whose pointee is its finished
// declaration, for a consumer that reads the types of stored fields.
// Rules: rules/memory/raw_pointers.md — §§ 3-4.
func (a *Analyzer) CompletePointer(typ Type) Type {
	if a == nil {
		return typ
	}
	return a.completePointer(typ)
}
