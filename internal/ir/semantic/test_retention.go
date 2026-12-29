package semantic

// RetainReachable removes from a set of modules built for one artifact every
// function that the root functions cannot reach. Reachability follows the
// function references of the built IR itself — the function every operation in
// a body or cleanup region names, the declaration of a function value's type and
// the targets of the interface tables a body uses — so the pruned modules
// reference only functions they still define or declare. Custom `free`
// functions of destruction plans stay roots, because destruction plans are
// referenced by name rather than by call. A declaration of a function defined
// in another module is kept only while a retained function calls it.
//
// For a test artifact the roots are the selected test entries and their
// subtest functions: selection then happens before final linking, and the
// artifact holds only the selected tests and the code they require.
//
// Rules:
//   - rules/tooling/testing.md — § 28.7 "Selection before final linking"
//   - rules/compiler/linking.md — §§ 34–35 (reachability from explicit roots)
func RetainReachable(modules []*Module, root func(*Function) bool) {
	definitions := map[FunctionID]*Function{}
	owners := map[FunctionID]*Module{}
	for _, module := range modules {
		for _, function := range module.Functions {
			if !function.Imported {
				definitions[function.ID], owners[function.ID] = function, module
			}
		}
	}
	reached := map[FunctionID]bool{}
	var pending []FunctionID
	reach := func(id FunctionID) {
		if id != "" && !reached[id] {
			reached[id] = true
			pending = append(pending, id)
		}
	}
	tables := map[*InterfaceTable]bool{}
	var reachTable func(*Module, InterfaceTableID)
	reachTable = func(module *Module, id InterfaceTableID) {
		if id == 0 || int(id) > len(module.InterfaceTables) || tables[module.InterfaceTables[id-1]] {
			return
		}
		table := module.InterfaceTables[id-1]
		tables[table] = true
		for _, target := range table.Slots {
			reach(target)
		}
		for _, parent := range table.Parents {
			reachTable(module, parent)
		}
	}
	for _, module := range modules {
		for _, function := range module.Functions {
			if !function.Imported && root(function) {
				reach(function.ID)
			}
		}
		// The slots of an interface are declarations without code.
		for _, definition := range module.Interfaces {
			for _, slot := range definition.Slots {
				reach(slot.Callee)
			}
		}
		for _, plan := range module.DestructionPlans {
			if plan.CustomFree {
				reach(plan.FreeFunction)
			}
		}
	}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		function := definitions[id]
		if function == nil {
			continue
		}
		module := owners[id]
		_ = eachOperation(function.Blocks, func(operation *Operation) error {
			reach(operation.Callee)
			reachTable(module, operation.InterfaceTable)
			if operation.Kind == OpCallableFunction || operation.Kind == OpCallableClosure {
				for _, value := range operation.Results {
					if typ, ok := module.Types.Lookup(value.Type); ok {
						reach(FunctionID(callableSlotPrefix + typ.Identity))
					}
				}
			}
			return nil
		})
	}
	for _, module := range modules {
		kept := module.Functions[:0]
		for _, function := range module.Functions {
			if reached[function.ID] {
				kept = append(kept, function)
			}
		}
		for index := len(kept); index < len(module.Functions); index++ {
			module.Functions[index] = nil
		}
		module.Functions = kept
		module.retainInterfaceTables(tables)
		module.retainCallABIs()
	}
}

// retainCallABIs drops the call ABI records of removed functions and numbers
// the remaining ones anew, so that every record still belongs to a function.
// Rules: rules/tooling/testing.md — § 28.7; package25 §§ 35, 38.
func (m *Module) retainCallABIs() {
	functions := map[FunctionID]bool{}
	for _, function := range m.Functions {
		functions[function.ID] = true
	}
	renumbered := map[CallABIRefID]CallABIRefID{}
	kept := m.CallABIs[:0]
	for _, record := range m.CallABIs {
		if !functions[record.Function] {
			continue
		}
		old := record.ID
		record.ID = CallABIRefID(len(kept) + 1)
		renumbered[old] = record.ID
		kept = append(kept, record)
	}
	m.CallABIs = kept
	for _, function := range m.Functions {
		function.CallABI = renumbered[function.CallABI]
		_ = eachOperation(function.Blocks, func(op *Operation) error {
			op.CallABI = renumbered[op.CallABI]
			return nil
		})
	}
}

// retainInterfaceTables drops the dispatch tables no remaining function uses and
// numbers the others anew.
// Rules: rules/tooling/testing.md — § 28.7; rules/declarations/interfaces.md — § 7.2.
func (m *Module) retainInterfaceTables(used map[*InterfaceTable]bool) {
	renumbered := map[InterfaceTableID]InterfaceTableID{}
	var kept []*InterfaceTable
	for _, table := range m.InterfaceTables {
		if used[table] {
			kept = append(kept, table)
			renumbered[table.ID] = InterfaceTableID(len(kept))
		}
	}
	m.InterfaceTables = kept
	for _, table := range kept {
		table.ID = renumbered[table.ID]
		for index, parent := range table.Parents {
			table.Parents[index] = renumbered[parent]
		}
	}
	for _, function := range m.Functions {
		_ = eachOperation(function.Blocks, func(op *Operation) error {
			op.InterfaceTable = renumbered[op.InterfaceTable]
			return nil
		})
	}
}
