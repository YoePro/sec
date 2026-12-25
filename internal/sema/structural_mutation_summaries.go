package sema

import (
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// A call can change the structure of a collection its caller iterates, through
// a `ref mut` argument or a mutable receiver. Each function records which
// storage below its own parameters it mutates structurally, directly or by
// passing it on; once every body is known, calls made inside an active
// iteration are checked against the result.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 7, 8, 16, 41
//   - rules/compiler/compiler_analysis.md — §§ 14, 18(2)

// structuralReceiver is the parameter position of a method's receiver.
const structuralReceiver = -1

// structuralPathLimit bounds a summary path. A longer path is cut to its
// prefix, which covers it, so recursive functions reach a fixed point.
const structuralPathLimit = 8

// structuralSlot is one parameter or receiver of one declared function.
type structuralSlot struct {
	function  sourceTokenKey
	parameter int
}

// structuralPass is one argument a function passes on from its own slot: what
// the callee mutates below target is mutated below path of the caller's slot.
type structuralPass struct {
	from   structuralSlot
	path   []string
	target structuralSlot
	open   bool
}

// structuralUse is one argument passed while a loop iterates active.
type structuralUse struct {
	place  Place
	active activeCollectionIteration
	target structuralSlot
	open   bool
	name   string
	token  lexer.Token
}

// structuralSummaries collects the facts of all bodies.
type structuralSummaries struct {
	mutated map[structuralSlot]map[string]bool
	passes  []structuralPass
	uses    []structuralUse
}

// structuralFunctionKey identifies a declaration, shared by its specializations.
// Rules: rules/compiler/compiler_analysis.md — § 14(2).
func structuralFunctionKey(function Function) sourceTokenKey {
	return sourceTokenLocation(function.Token)
}

// structuralSlotOf names the caller's slot that place lies below, with the
// path from it. An index step stands for any element.
// Rules: rules/control-flow/flowcontrol_for.md — § 8.
func (a *Analyzer) structuralSlotOf(place Place) (structuralSlot, []string, bool) {
	slot := structuralSlot{function: structuralFunctionKey(a.currentFunctionMetadata), parameter: structuralReceiver}
	if place.Root != "self" {
		slot.parameter = slices.IndexFunc(a.currentFunctionMetadata.Parameters, func(parameter FunctionParameter) bool { return parameter.Name == place.Root })
		if slot.parameter < 0 {
			return structuralSlot{}, nil, false
		}
	}
	var path []string
	for _, projection := range place.Projections {
		switch projection.Kind {
		case PlaceDereference:
		case PlaceField:
			path = append(path, projection.Name)
		case PlaceIndex:
			path = append(path, "[]")
		default:
			return slot, path, true
		}
	}
	return slot, path, true
}

// recordStructuralMutation notes that the current function changes the
// structure of the collection at place, or replaces storage enclosing one.
// Rules: rules/control-flow/flowcontrol_for.md — § 8; rules/compiler/compiler_analysis.md — § 18(2).
func (a *Analyzer) recordStructuralMutation(place Place) {
	if a.summaryPass || !a.inFunctionBody {
		return
	}
	for _, alternative := range placeOriginAlternatives(place) {
		if slot, path, ok := a.structuralSlotOf(alternative); ok {
			a.structural.add(slot, path)
		}
	}
}

// add records one mutated path and reports whether it was new.
// Rules: rules/compiler/compiler_analysis.md — § 14(2).
func (s *structuralSummaries) add(slot structuralSlot, path []string) bool {
	if len(path) > structuralPathLimit {
		path = path[:structuralPathLimit]
	}
	if s.mutated == nil {
		s.mutated = map[structuralSlot]map[string]bool{}
	}
	if s.mutated[slot] == nil {
		s.mutated[slot] = map[string]bool{}
	}
	key := strings.Join(path, ".")
	if s.mutated[slot][key] {
		return false
	}
	s.mutated[slot][key] = true
	return true
}

// recordStructuralCall notes the storage a call may mutate for its caller. An
// open call has no known body, so it may change all of it.
// Rules: rules/control-flow/flowcontrol_for.md — § 8; rules/compiler/compiler_analysis.md — §§ 14, 18(2).
func (a *Analyzer) recordStructuralCall(function Function, receiver ast.Expression, args []ast.Expression, open bool, token lexer.Token) {
	if a.summaryPass || !a.inFunctionBody {
		return
	}
	open = open || function.Token.Line == 0 && function.CompilerKnownID == ""
	if receiver == nil && function.ImplTarget != "" && !function.Static {
		// `Add()` in a method body is `self.Add()`.
		receiver = &ast.Identifier{Token: token, Value: "self"}
	}
	if receiver != nil && function.ReceiverMutable {
		a.recordStructuralArgument(function, structuralReceiver, receiver, open, token)
	}
	for index, argument := range args {
		position := min(index, len(function.Parameters)-1)
		if position < 0 {
			return
		}
		parameter := function.Parameters[position]
		if parameter.MutableRef || parameter.Type.Kind == ReferenceType && parameter.Type.ReferenceMutable {
			a.recordStructuralArgument(function, position, argument, open, token)
		}
	}
}

// recordStructuralArgument records one mutable argument or receiver.
// Rules: rules/control-flow/flowcontrol_for.md — § 8; rules/memory/borrowing.md — § 15.2.
func (a *Analyzer) recordStructuralArgument(function Function, position int, argument ast.Expression, open bool, token lexer.Token) {
	if reference, ok := argument.(*ast.RefExpression); ok {
		argument = reference.Value
	}
	place, ok := a.resolvePlace(argument)
	if !ok {
		return
	}
	if place.Type.Kind == ReferenceType && place.Type.Element != nil && !place.endsInProperty() {
		place = a.canonicalDereferencePlace(argument, place, place.Type)
	}
	target := structuralSlot{function: structuralFunctionKey(function), parameter: position}
	for _, alternative := range placeOriginAlternatives(place) {
		if slot, path, own := a.structuralSlotOf(alternative); own {
			a.structural.passes = append(a.structural.passes, structuralPass{from: slot, path: path, target: target, open: open})
		}
	}
	for _, active := range a.activeCollectionIterations {
		a.structural.uses = append(a.structural.uses, structuralUse{place: clonePlace(place), active: active, target: target, open: open, name: function.Name, token: token})
	}
}

// recordStructuralAccessor treats a getter or setter that may change its
// receiver as the method call it is.
// Rules: rules/declarations/properties.md — §§ 4-8; rules/control-flow/flowcontrol_for.md — § 8.
func (a *Analyzer) recordStructuralAccessor(expr ast.Expression, property Property, kind ResolvedPropertyAccessKind) {
	if property.Static {
		return
	}
	receiver, token := ast.Expression(&ast.Identifier{Token: expressionToken(expr), Value: "self"}), expressionToken(expr)
	if member, ok := expr.(*ast.MemberExpression); ok {
		receiver, token = member.Object, member.Property.Token
	}
	_, view := a.interfaceViewPropertyOwner(property)
	_, constraint := a.constraintPropertyOwner(property)
	if property.GetterCallable != nil && (kind == PropertyRead || kind == PropertyCompoundUpdate) {
		a.recordStructuralCall(*property.GetterCallable, receiver, nil, view || constraint, token)
	}
	if property.SetterCallable != nil && kind != PropertyRead {
		a.recordStructuralCall(*property.SetterCallable, receiver, nil, view || constraint, token)
	}
}

// solve propagates mutations through every recorded call until nothing changes.
// Rules: rules/compiler/compiler_analysis.md — §§ 14(2), 15(3).
func (s *structuralSummaries) solve() {
	for changed := true; changed; {
		changed = false
		for _, pass := range s.passes {
			if pass.open {
				changed = s.add(pass.from, pass.path) || changed
			}
			for mutated := range s.mutated[pass.target] {
				path := slices.Clone(pass.path)
				if mutated != "" {
					path = append(path, strings.Split(mutated, ".")...)
				}
				changed = s.add(pass.from, path) || changed
			}
		}
	}
}

// validateStructuralCalls rejects a call inside a loop that may change the
// structure of the collection the loop iterates.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 7, 8, 41.
func (a *Analyzer) validateStructuralCalls() {
	a.structural.solve()
	reported := map[sourceTokenKey]bool{}
	for _, use := range a.structural.uses {
		paths := []string{}
		for path := range a.structural.mutated[use.target] {
			paths = append(paths, path)
		}
		if use.open {
			paths = append(paths, "")
		}
		slices.Sort(paths)
		location := sourceTokenLocation(use.token)
		for _, path := range paths {
			if reported[location] {
				break
			}
			mutated := clonePlace(use.place)
			if path != "" {
				for _, step := range strings.Split(path, ".") {
					projection := PlaceProjection{Kind: PlaceField, Name: step, Token: use.token}
					if step == "[]" {
						projection = PlaceProjection{Kind: PlaceIndex, DynamicIndex: true, Token: use.token}
					}
					mutated = appendPlaceProjection(mutated, projection)
				}
			}
			if len(mutated.Projections) > len(use.active.place.Projections) || !Relationship(mutated, use.active.place).EnclosesOrMayEnclose() {
				continue
			}
			reported[location] = true
			a.addErrorAtTokenWithMetadataAndPrevious(use.token, use.active.token, diagnostics.StructuralMutationDuringIteration,
				"Record the change during the loop and apply it after the loop finishes.",
				"cannot call %s while the enclosing for loop iterates %s; the call may change the structure of %s",
				use.name, use.active.place.String(), mutated.String())
		}
	}
}
