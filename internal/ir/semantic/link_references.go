package semantic

// LinkReference is one dependency between binary entities of a module: a
// function that needs another function or a static storage location.
// Rules: rules/compiler/linking.md — § 40.
type LinkReference struct {
	From     FunctionID
	Function FunctionID
	Static   StaticID
	Reason   string
}

// LinkReferences lists what every function of the module needs when linked:
// the functions it calls or takes the address of, the implementations in the
// interface tables it uses, the custom `free` functions its cleanup can run,
// the function behind a generated adapter or callback, and static storage.
// Rules: rules/compiler/linking.md — §§ 34, 39–42.
func (m *Module) LinkReferences() []LinkReference {
	var references []LinkReference
	seen := map[LinkReference]bool{}
	add := func(reference LinkReference) {
		if (reference.Function != "" || reference.Static != 0) && !seen[reference] {
			seen[reference] = true
			references = append(references, reference)
		}
	}
	var table func(FunctionID, InterfaceTableID, map[InterfaceTableID]bool)
	table = func(from FunctionID, id InterfaceTableID, visited map[InterfaceTableID]bool) {
		if id == 0 || int(id) > len(m.InterfaceTables) || visited[id] {
			return
		}
		visited[id] = true
		for _, target := range m.InterfaceTables[id-1].Slots {
			add(LinkReference{From: from, Function: target, Reason: "interface table"})
		}
		for _, parent := range m.InterfaceTables[id-1].Parents {
			table(from, parent, visited)
		}
	}
	for _, function := range m.Functions {
		add(LinkReference{From: function.ID, Function: function.InterfaceAdapterOf, Reason: "interface adapter"})
		add(LinkReference{From: function.ID, Function: function.CallableAdapterOf, Reason: "function value"})
		add(LinkReference{From: function.ID, Function: function.CallbackOf, Reason: "C callback"})
		_ = eachOperation(function.Blocks, func(operation *Operation) error {
			reason := "call"
			if operation.Kind == OpCallableFunction || operation.Kind == OpCallableClosure {
				reason = "function address"
			}
			add(LinkReference{From: function.ID, Function: operation.Callee, Reason: reason})
			add(LinkReference{From: function.ID, Static: operation.Static, Reason: "static storage"})
			if operation.InlineAsm != nil {
				for _, symbol := range operation.InlineAsm.Symbols {
					add(LinkReference{From: function.ID, Function: symbol.Function, Static: symbol.Static, Reason: "asm symbol"})
				}
			}
			table(function.ID, operation.InterfaceTable, map[InterfaceTableID]bool{})
			if operation.Ownership != nil && operation.Ownership.DestructionPlan != "" {
				for _, plan := range m.DestructionPlans {
					if plan.CustomFree {
						add(LinkReference{From: function.ID, Function: plan.FreeFunction, Reason: "destruction"})
					}
				}
			}
			return nil
		})
	}
	return references
}
