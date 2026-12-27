package semantic

import (
	"fmt"
	"slices"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// OpOwnIsAvailable answers `place is available` at run time. Its bool operands
// are the hidden states of every part whose value may have ended and that the
// tested Place contains or belongs to; the answer is their conjunction. The last
// operand is the tested Place when its value needs destruction, so that the
// ownership verifiers can narrow both branches of the test.
// Rules: rules/memory/ownership.md — §§ 21, 21.3; rules/compiler/semantic_ir.md — §§ 33, 38.
const OpOwnIsAvailable OpKind = "own.is-available"

// availabilityFlag is the hidden state of one Place that some path takes the
// value out of: true while the Place itself was not moved or discarded.
type availabilityFlag struct {
	path    []string
	storage StorageID
}

// availabilityState is the run-time ownership state of one binding.
type availabilityState struct {
	flags   []availabilityFlag
	yes, no ValueID
	inDefer bool
}

// startsWith reports that path is prefix or lies below it.
// Rules: rules/memory/ownership.md — § 4.
func startsWith(path, prefix []string) bool {
	return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
}

// markTestedOwners finds the bindings whose availability some test must read at
// run time. Their owned values live in storage, where each part has its state.
// Rules: rules/memory/ownership.md — §§ 21.2-21.3.
func (fb *functionBuilder) markTestedOwners(body *ast.BlockStatement) error {
	return walk.Inspect(body, func(node any) error {
		if assignment, ok := node.(*ast.TryAssignmentStatement); ok && assignment.Assignment != nil {
			fb.fallibleTargets = append(fb.fallibleTargets, assignment.Assignment.Target)
		}
		test, ok := node.(*ast.AvailabilityExpression)
		if !ok {
			return nil
		}
		fact, resolved := fb.owner.analyzer.ResolvedAvailabilityTestOf(test)
		if !resolved || fact.StaticallyKnown {
			return nil
		}
		root, _ := memberRoot(test.Place)
		if root == nil {
			return fb.unsupported("run-time availability of a computed Place", test.Token)
		}
		binding, bound := fb.owner.analyzer.ResolvedBindingOf(root)
		path, named := fact.Place.FieldPath()
		if !bound || !named {
			return fb.unsupported("run-time availability of this Place", test.Token)
		}
		if fb.testedPaths == nil {
			fb.testedPaths = map[sema.BindingID][][]string{}
		}
		fb.testedPaths[binding.ID] = append(fb.testedPaths[binding.ID], path)
		if !fb.owner.triviallyDestructible(binding.Type) {
			if fb.partialRoots == nil {
				fb.partialRoots = map[sema.BindingID]bool{}
			}
			fb.partialRoots[binding.ID] = true
		}
		return nil
	})
}

// declareAvailability gives a tested binding its state when its value begins.
// Rules: rules/memory/ownership.md — § 21.3.
func (fb *functionBuilder) declareAvailability(name *ast.Identifier) error {
	if name == nil || len(fb.testedPaths) == 0 {
		return nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(name)
	if !ok || len(fb.testedPaths[fact.ID]) == 0 {
		return nil
	}
	for _, target := range fb.fallibleTargets {
		if root, _ := memberRoot(target); root != nil {
			if assigned, ok := fb.owner.analyzer.ResolvedBindingOf(root); ok && assigned.ID == fact.ID {
				return fb.unsupported("run-time availability of the target of a try assignment", root.Token)
			}
		}
	}
	boolType := fb.owner.module.Types.Intern(Type{Kind: TypeBool, Name: "bool", BitWidth: 1})
	loc := location(name.Token)
	constant := func(value bool) ValueID {
		return fb.result(Operation{Kind: OpConstBool, Bool: &value, Location: loc}, boolType).id
	}
	state := &availabilityState{yes: constant(true), no: constant(false), inDefer: fb.inDeferBody}
	for _, end := range fb.owner.analyzer.AvailabilityEndsOf(fact.ID) {
		path, named := end.Place.FieldPath()
		if !named {
			return fb.unsupported("run-time availability of an owner whose element ends", end.Token)
		}
		tested := slices.ContainsFunc(fb.testedPaths[fact.ID], func(test []string) bool {
			return startsWith(test, path) || startsWith(path, test)
		})
		if !tested || slices.ContainsFunc(state.flags, func(flag availabilityFlag) bool { return slices.Equal(flag.path, path) }) {
			continue
		}
		label := name.Value
		for _, step := range path {
			label += "." + step
		}
		state.flags = append(state.flags, availabilityFlag{path: path, storage: fb.forStorage(label+".available", boolType, builtValue{id: state.yes, typ: boolType}, loc)})
	}
	if fb.availability == nil {
		fb.availability = map[sema.BindingID]*availabilityState{}
	}
	fb.availability[fact.ID] = state
	return nil
}

// availabilityEnds builds the state change of a value that ends at token, and
// remembers that the end was built.
// Rules: rules/memory/ownership.md — §§ 5, 21.3.
func (fb *functionBuilder) availabilityEnds(place ast.Expression, token lexer.Token) []Operation {
	if len(fb.testedPaths) == 0 {
		return nil
	}
	root, chain := memberRoot(place)
	if root == nil {
		return nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(root)
	if !ok || len(fb.testedPaths[fact.ID]) == 0 {
		return nil
	}
	var path []string
	for _, step := range chain {
		path = append(path, step.Property.Value)
	}
	if fb.builtEnds == nil {
		fb.builtEnds = map[sourceKey]bool{}
	}
	for _, at := range []lexer.Token{token, expressionToken(place)} {
		fb.builtEnds[sourceKey{at.Line, at.Column}] = true
	}
	state := fb.availability[fact.ID]
	if state == nil || state.inDefer != fb.inDeferBody {
		// A deferred end runs after every test of the function body.
		return nil
	}
	for _, flag := range state.flags {
		if slices.Equal(flag.path, path) {
			return []Operation{{Kind: OpStorageStore, Storage: flag.storage, Operands: []ValueID{state.no}, Location: location(token)}}
		}
	}
	return nil
}

// noteAvailabilityMove records the move out of a named Place that expr builds.
// An argument's move commits with its call.
// Rules: rules/memory/ownership.md — § 21.3; rules/memory/destruction.md — § 9.2(3).
func (fb *functionBuilder) noteAvailabilityMove(expr ast.Expression) {
	if len(fb.testedPaths) == 0 {
		return
	}
	token := expressionToken(expr)
	if member, ok := expr.(*ast.MemberExpression); ok && member.Property != nil {
		token = member.Property.Token
	} else if _, ok := expr.(*ast.Identifier); !ok {
		return
	}
	plan, ok := fb.owner.analyzer.ResolvedTransferPlanOf(expr)
	if !ok || plan.OwnershipAfter != sema.TransferMoved {
		return
	}
	ends := fb.availabilityEnds(expr, token)
	if plan.Site == sema.TransferSiteArgument {
		fb.pendingArgumentCancels = append(fb.pendingArgumentCancels, ends...)
		return
	}
	fb.emitAll(ends)
}

// noteAvailabilityDiscard records an explicit discard of a named Place.
// Rules: rules/memory/ownership.md — §§ 21.3, 23.
func (fb *functionBuilder) noteAvailabilityDiscard(stmt *ast.DiscardStatement) {
	if fb.current == nil {
		return
	}
	if stmt.Name != nil {
		fb.emitAll(fb.availabilityEnds(stmt.Name, stmt.Name.Token))
	} else if member, ok := stmt.Value.(*ast.MemberExpression); ok && member.Property != nil {
		fb.emitAll(fb.availabilityEnds(member, member.Property.Token))
	}
}

// noteAvailabilityAssignment makes an assigned Place and all its parts available.
// Rules: rules/memory/ownership.md — §§ 6, 21.3.
func (fb *functionBuilder) noteAvailabilityAssignment(target ast.Expression) {
	if fb.current == nil || len(fb.availability) == 0 {
		return
	}
	root, chain := memberRoot(target)
	if root == nil {
		return
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(root)
	if !ok || fb.availability[fact.ID] == nil || fb.availability[fact.ID].inDefer != fb.inDeferBody {
		return
	}
	var path []string
	for _, step := range chain {
		path = append(path, step.Property.Value)
	}
	state := fb.availability[fact.ID]
	for _, flag := range state.flags {
		if startsWith(flag.path, path) {
			fb.emit(Operation{Kind: OpStorageStore, Storage: flag.storage, Operands: []ValueID{state.yes}, Location: location(expressionToken(target))})
		}
	}
}

// buildAvailabilityTest lowers a test whose answer depends on the path taken.
// Rules: rules/memory/ownership.md — §§ 21-21.3.
func (fb *functionBuilder) buildAvailabilityTest(test *ast.AvailabilityExpression, fact sema.ResolvedAvailabilityTest) (builtValue, error) {
	root, chain := memberRoot(test.Place)
	if root == nil {
		return builtValue{}, fb.unsupported("run-time availability of a computed Place", test.Token)
	}
	binding, bound := fb.owner.analyzer.ResolvedBindingOf(root)
	state := fb.availability[binding.ID]
	if !bound || state == nil || state.inDefer != fb.inDeferBody {
		return builtValue{}, fb.unsupported("run-time availability of a binding of another scope kind", test.Token)
	}
	path, _ := fact.Place.FieldPath()
	loc := location(test.Token)
	boolType := fb.owner.module.Types.Intern(Type{Kind: TypeBool, Name: "bool", BitWidth: 1})
	var operands []ValueID
	for _, flag := range state.flags {
		if startsWith(path, flag.path) || startsWith(flag.path, path) {
			operands = append(operands, fb.result(Operation{Kind: OpStorageLoad, Storage: flag.storage, Location: loc}, boolType).id)
		}
	}
	if len(operands) == 0 {
		return builtValue{}, fb.unsupported("run-time availability without a recorded end", test.Token)
	}
	if owned, stored := fb.ownedStorages[binding.ID]; stored && !fb.owner.triviallyDestructible(fact.Place.Type) {
		place, err := fb.storedFieldPlace(owned, root, chain)
		if err != nil {
			return builtValue{}, err
		}
		operands = append(operands, place.id)
	} else if held := fb.bindings[binding.ID]; !stored && len(chain) == 0 && held.storage == 0 && held.value != 0 && held.typ != boolType {
		// An owner held as a value is named by that value.
		operands = append(operands, held.value)
	}
	answer := fb.result(Operation{Kind: OpOwnIsAvailable, Operands: operands, Ownership: &OwnershipFacts{}, Location: loc}, boolType)
	if fact.Negated {
		return fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{answer.id}, Location: loc}, boolType), nil
	}
	return answer, nil
}

// checkAvailabilityEnds refuses a function in which some end of a tested value
// was not built as a state change; the test could then give a wrong answer.
// Rules: rules/memory/ownership.md — § 21.3.
func (fb *functionBuilder) checkAvailabilityEnds() error {
	for binding, state := range fb.availability {
		for _, end := range fb.owner.analyzer.AvailabilityEndsOf(binding) {
			path, _ := end.Place.FieldPath()
			relevant := slices.ContainsFunc(state.flags, func(flag availabilityFlag) bool { return slices.Equal(flag.path, path) })
			if relevant && !fb.builtEnds[sourceKey{end.Token.Line, end.Token.Column}] {
				return fb.unsupported("run-time availability after this kind of ownership end", end.Token)
			}
		}
	}
	return nil
}

// verifyAvailabilityTest checks the operands of own.is-available: at least one
// state, then at most the tested Place or value.
// Rules: rules/compiler/semantic_ir.md — § 38.
func verifyAvailabilityTest(module *Module, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) == 0 || len(op.Results) != 1 || len(op.Successors) != 0 || !typeHasKind(module.Types, op.Results[0].Type, TypeBool) {
		return fmt.Errorf("own.is-available takes states and produces bool")
	}
	for index, operand := range op.Operands {
		typ, ok := module.Types.Lookup(values[operand].Type)
		if ok && (typ.Kind == TypeBool || index > 0 && index == len(op.Operands)-1) {
			continue
		}
		return fmt.Errorf("own.is-available operand %d is neither a state nor the tested owner", index)
	}
	return nil
}
