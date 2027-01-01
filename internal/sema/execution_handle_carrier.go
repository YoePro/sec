package sema

// executionHandleCarrier resolves owning execution identity through declared
// nominal representation layers. It never dereferences a borrowed holder or
// infers authority from a user type's spelling. Generic substitution is owned
// by substituteGenericType; an unresolved nominal base is never guessed from
// its display spelling. The caller retains the original nominal identity.
// Rules: rules/types/types.md §22.1; rules/concurrency/tasks.md §§6–7;
// rules/concurrency/threads.md §39; applied MD-166 correction §§2(1–2),3(1).
func executionHandleCarrier(typ Type) (Type, bool) {
	seen := map[*Type]bool{}
	for typ.NamedBase != nil {
		if typ.Kind == ReferenceType || seen[typ.NamedBase] {
			return Type{}, false
		}
		seen[typ.NamedBase] = true
		typ = *typ.NamedBase
	}
	if typ.Kind != StructType || len(typ.TypeArgs) != 1 || (typ.Name != "Task" && typ.Name != "Thread") ||
		(typ.Module != "" && typ.Module != "core") || ((typ.Named || typ.Declared) && !typ.Intrinsic) {
		return Type{}, false
	}
	return typ, true
}

// isTaskType recognizes the owning Task carrier without erasing nominal identity.
// Rules: rules/types/types.md §22.1; applied MD-166 correction §2(2),(5)–(6).
func isTaskType(typ Type) bool {
	carrier, ok := executionHandleCarrier(typ)
	return ok && carrier.Name == "Task"
}

// isThreadType recognizes the owning Thread carrier, excluding borrowed views.
// Rules: rules/types/types.md §22.1; applied MD-166 correction §2(2),(5)–(6).
func isThreadType(typ Type) bool {
	carrier, ok := executionHandleCarrier(typ)
	return ok && carrier.Name == "Thread"
}
