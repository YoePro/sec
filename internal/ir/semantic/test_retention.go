package semantic

// RetainReachable removes from a set of modules built for one artifact every
// function that the root functions cannot reach. Reachability follows the
// function references of the built IR itself — call.direct and call.foreign
// callees in function bodies and cleanup regions — so the pruned modules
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
	for _, module := range modules {
		for _, function := range module.Functions {
			if !function.Imported {
				definitions[function.ID] = function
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
	for _, module := range modules {
		for _, function := range module.Functions {
			if !function.Imported && root(function) {
				reach(function.ID)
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
		forEachCallee(function.Blocks, reach)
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

// forEachCallee reports the callee of every call in blocks, including the
// blocks of nested cleanup regions.
// Rules: rules/tooling/testing.md — § 28.7.
func forEachCallee(blocks []*Block, visit func(FunctionID)) {
	for _, block := range blocks {
		for _, operation := range block.Operations {
			if operation.Kind == OpDirectCall || operation.Kind == OpForeignCall {
				visit(operation.Callee)
			}
			if operation.Region != nil {
				forEachCallee(operation.Region.Blocks, visit)
			}
		}
	}
}
