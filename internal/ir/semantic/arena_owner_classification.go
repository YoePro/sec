package semantic

// arenaOwnerProperties derives intrinsic owner restrictions from stored type
// structure, independent of aggregate copy/destruction metadata. References
// and slices borrow their referents; an empty fixed array retains its element's
// copy restriction but contains no live element requiring destruction.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§6,21–22,47–48,84,158;
// rules/memory/copy_move.md — §§4.1–4.3.
func arenaOwnerProperties(module *Module, id TypeID) (bool, bool) {
	visiting := map[TypeID]bool{}
	var visit func(TypeID) (bool, bool)
	visit = func(id TypeID) (copyRestricted, destructionRequired bool) {
		typ, ok := module.Types.Lookup(id)
		if !ok || visiting[id] {
			return false, false
		}
		visiting[id] = true
		defer delete(visiting, id)
		switch typ.Kind {
		case TypeArena:
			return true, true
		case TypeNamed:
			return visit(typ.Base)
		case TypeArray:
			copyRestricted, destructionRequired := visit(typ.Element)
			return copyRestricted, typ.Length != "0" && destructionRequired
		case TypeResult:
			leftCopy, leftDestroy := visit(typ.Success)
			rightCopy, rightDestroy := visit(typ.Error)
			return leftCopy || rightCopy, leftDestroy || rightDestroy
		case TypeStruct:
			if definition, ok := structDefinition(module, id); ok {
				for _, field := range definition.Fields {
					copy, destroy := visit(field.Type)
					copyRestricted = copyRestricted || copy
					destructionRequired = destructionRequired || destroy
				}
			}
		case TypeUnion:
			for _, definition := range module.Unions {
				if definition.TypeID != id {
					continue
				}
				for _, variant := range definition.Variants {
					copy, destroy := visit(variant.Payload)
					copyRestricted = copyRestricted || copy
					destructionRequired = destructionRequired || destroy
					for _, field := range variant.PayloadFields {
						copy, destroy := visit(field.Type)
						copyRestricted = copyRestricted || copy
						destructionRequired = destructionRequired || destroy
					}
				}
			}
		}
		return copyRestricted, destructionRequired
	}
	return visit(id)
}
