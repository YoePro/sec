package sema

import (
	"sort"
	"strings"

	"sec/internal/ast"
)

// CleanupPreviousValue records the destination availability already resolved
// by Sema after RHS preparation. Conditional/partial states retain their own
// cleanup planning boundary; neither may be treated as a complete old value.
// Rules: rules/memory/copy_move.md — §§12.1–12.3;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§31–33,59.
type CleanupPreviousValue string

const (
	CleanupPreviousAvailable   CleanupPreviousValue = "available"
	CleanupPreviousUnavailable CleanupPreviousValue = "unavailable"
	CleanupPreviousConditional CleanupPreviousValue = "conditional"
	CleanupPreviousPartial     CleanupPreviousValue = "partial"
)

// ResolvedCleanupRegistrationEffect separates a new value incarnation from
// registration in the common cleanup order. Inherit identifies the destination
// whose CURRENT live obligation retains its position, not its declaration's
// action (which may already have been canceled and reinitialized). Register is
// a prospective new action, used only on paths without that live obligation.
// Both nonzero means inherit on available paths and register on unavailable
// paths; these alternatives are exclusive, never two registrations on one path.
// Rules: rules/memory/destruction.md — §§6.1(4–5),13.2(5–8),13.3(5);
// rules/compiler/semantic_ir.md — §40(7–9) (MD-125).
type ResolvedCleanupRegistrationEffect struct {
	Inherit  BindingID
	Register CleanupActionID
}

// ResolvedOwnedCleanupAssignment preserves success-only replacement/reinit.
// Available requires immediate old-value destruction, without cancellation of
// the destination's final obligation. Unavailable requires no old destruction.
// Conditional/Partial retain their path/subobject plans. Registration describes
// the destination's lifetime/destruction and the new incarnation's source site;
// its Action is a potential registration, NOT an instruction to register it.
// Cleanup determines whether to inherit, register, or choose per path. Inherited
// obligations retain their current position even across inner-block assignments.
// Rules: rules/memory/destruction.md — §6.1(2–5), §13;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§31–33,38,55,79–80.
type ResolvedOwnedCleanupAssignment struct {
	Previous     CleanupPreviousValue
	Registration ResolvedOwnedCleanupRegistration
	Cleanup      ResolvedCleanupRegistrationEffect
	Executor     CallableID
	// ExecutionScope locates the assignment, independently of the destination's
	// lifetime scope. Reinit in an inner loop registers once per execution.
	ExecutionScope CleanupScopeID
	// Moved lists, for a Partial previous value, the stored-field paths that
	// moved out, by field name in canonical order; a moved active payload counts
	// as its whole union field. MovedConditional reports one that moved on only
	// some paths.
	Moved            [][]string
	MovedConditional bool
	// EmptyDeclaration is the never-registered action of an owned union
	// declared empty: the inherited incarnation of an assignment where no
	// earlier one may be live (default_values.md § 33(5); MD-125).
	EmptyDeclaration CleanupActionID
}

// prepareOwnedCleanupAssignment snapshots accepted destination facts after RHS
// checking and before assignment clears moved/partial state. This producer
// covers whole bindings with an existing owned registration, including owned
// parameters and pattern bindings. Projected stores and temporary ownership
// remain separate owners.
// Rules: rules/memory/copy_move.md — §12.1(2–3), §12.2, §12.3;
// rules/memory/destruction.md — §§6.1(4–5),13.2(5–8),13.3(5);
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§31–33,38.
func (a *Analyzer) prepareOwnedCleanupAssignment(stmt *ast.AssignmentStatement, errorsBefore int) *ResolvedOwnedCleanupAssignment {
	// `x <- y` replaces x like `x = y` with an explicit move of its source.
	if len(a.errors) != errorsBefore || stmt.Operator != "=" && stmt.Operator != "<-" {
		return nil
	}
	target, ok := stmt.Target.(*ast.Identifier)
	if !ok {
		return nil
	}
	place, ok := a.rootPlace(target.Value)
	if !ok || !mayRequireDestruction(place.Type) {
		return nil
	}
	binding := a.bindingIDs[sourceTokenLocation(place.RootToken)]
	initial, ok := a.ownedCleanupRegistrationForBinding(binding)
	if !ok {
		return nil
	}
	previous := CleanupPreviousAvailable
	if _, key, partial, unavailable := a.unavailablePlace(place); unavailable {
		switch {
		case partial && strings.HasPrefix(key, place.String()+".<"):
			// A moved active payload was all the union held, so only the path
			// that moved it differs (destruction.md § 13.3).
			previous = CleanupPreviousConditional
		case partial:
			previous = CleanupPreviousPartial
		case isConditionallyUnavailable(a.availabilityStates[key]):
			previous = CleanupPreviousConditional
		default:
			previous = a.reassignedPerIteration(key, CleanupPreviousUnavailable)
		}
	}
	// A union declared empty may hold a value on some paths only; a value
	// registers where none is live and replaces one where it is.
	emptyDeclaration := CleanupActionID(0)
	if declared, empty := a.ownedCleanupEmptyDeclarations[binding]; empty && !a.assigned[target.Value] {
		previous = CleanupPreviousConditional
		emptyDeclaration = declared.Action
	}
	initial.Action = a.cleanupIdentities.owned(binding, stmt.Token)
	initial.Place = cloneSlicePlanPlace(place)
	initial.Activation = CleanupAfterInitialization
	plan := &ResolvedOwnedCleanupAssignment{Previous: previous, Registration: initial, Executor: a.currentCallable, ExecutionScope: a.currentCleanupScope, EmptyDeclaration: emptyDeclaration}
	// Partial moves retain the enclosing owner's obligation; completing its
	// replacement must not relocate the cleanup of that root either.
	if previous != CleanupPreviousUnavailable {
		plan.Cleanup.Inherit = binding
	}
	if previous == CleanupPreviousUnavailable || previous == CleanupPreviousConditional {
		plan.Cleanup.Register = initial.Action
	}
	if previous == CleanupPreviousPartial {
		plan.Moved, plan.MovedConditional = a.movedFieldPaths(place)
	}
	return plan
}

// movedFieldPaths lists the stored-field paths moved out below place. A path
// through an active payload ends at its union field, which then holds nothing.
func (a *Analyzer) movedFieldPaths(place Place) ([][]string, bool) {
	prefix := place.String() + "."
	seen := map[string]bool{}
	var paths [][]string
	conditional := false
	for key := range a.availabilityStates {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		conditional = conditional || isConditionallyUnavailable(a.availabilityStates[key])
		var path []string
		for _, name := range strings.Split(key[len(prefix):], ".") {
			if strings.HasPrefix(name, "<") || strings.Contains(name, "[") {
				break
			}
			path = append(path, name)
		}
		if len(path) == 0 || seen[strings.Join(path, ".")] {
			continue
		}
		seen[strings.Join(path, ".")] = true
		paths = append(paths, path)
	}
	sort.Slice(paths, func(i, j int) bool { return strings.Join(paths[i], ".") < strings.Join(paths[j], ".") })
	return paths, conditional
}

// recordOwnedCleanupAssignment publishes only after assignment commit has
// succeeded. Earlier fallible RHS exits preserve the previous responsibility.
// Rules: rules/memory/copy_move.md — §12.1(2–3);
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§31–33,38.
func (a *Analyzer) recordOwnedCleanupAssignment(stmt *ast.AssignmentStatement, plan *ResolvedOwnedCleanupAssignment, errorsBefore int) {
	if plan == nil || len(a.errors) != errorsBefore {
		return
	}
	if a.ownedCleanupAssignments == nil {
		a.ownedCleanupAssignments = map[*ast.AssignmentStatement]ResolvedOwnedCleanupAssignment{}
	}
	a.ownedCleanupAssignments[stmt] = *plan
}

// ResolvedOwnedCleanupAssignmentOf returns a detached replacement/reinit fact
// without repeating ownership inference or changing the destination state.
// Rules: rules/mlir/packages/sec-mlir-dialect_package17.md — §§31–33,79–80.
func (a *Analyzer) ResolvedOwnedCleanupAssignmentOf(stmt *ast.AssignmentStatement) (ResolvedOwnedCleanupAssignment, bool) {
	if a == nil || stmt == nil {
		return ResolvedOwnedCleanupAssignment{}, false
	}
	plan, ok := a.ownedCleanupAssignments[stmt]
	if !ok {
		return ResolvedOwnedCleanupAssignment{}, false
	}
	plan.Registration = cloneOwnedCleanupRegistration(plan.Registration)
	plan.Moved = cloneCleanupMovedPaths(plan.Moved)
	return plan, true
}

// cloneCleanupMovedPaths detaches the subobject masks in an assignment fact.
// Rules: rules/compiler/semantic_ir.md — §40(9);
// rules/memory/destruction.md — §13.3.
func cloneCleanupMovedPaths(paths [][]string) [][]string {
	if paths == nil {
		return nil
	}
	copy := make([][]string, len(paths))
	for i, path := range paths {
		copy[i] = append([]string(nil), path...)
	}
	return copy
}

// recordOwnedFieldAssignment retains what a stored field of an owned local holds
// before `p.f = v` commits: a value to replace, nothing (reinitialization), or a
// value on some paths only. The owner's registration covers the field throughout
// (package17 §§ 13, 64; destruction.md § 13).
func (a *Analyzer) recordOwnedFieldAssignment(stmt *ast.AssignmentStatement, place Place) {
	if len(place.Projections) == 0 {
		return
	}
	for _, projection := range place.Projections {
		if projection.Kind != PlaceField {
			return
		}
	}
	root, ok := a.rootPlace(place.Root)
	if !ok || !mayRequireDestruction(dereferenceType(root.Type)) {
		return
	}
	// A method's receiver is owned by the caller and keeps its fields there.
	if _, owned := a.ownedCleanupRegistrationForBinding(a.bindingIDs[sourceTokenLocation(root.RootToken)]); !owned && place.Root != "self" {
		return
	}
	previous := CleanupPreviousAvailable
	if _, key, partial, unavailable := a.unavailablePlace(place); unavailable {
		switch {
		case partial && strings.HasPrefix(key, place.String()+".<"):
			// A moved active payload was all the union field held.
			previous = CleanupPreviousConditional
		case partial:
			previous = CleanupPreviousPartial
		case isConditionallyUnavailable(a.availabilityStates[key]):
			previous = CleanupPreviousConditional
		default:
			previous = CleanupPreviousUnavailable
		}
	}
	if a.ownedFieldAssignments == nil {
		a.ownedFieldAssignments = map[*ast.AssignmentStatement]CleanupPreviousValue{}
	}
	a.ownedFieldAssignments[stmt] = previous
	_, conditional := a.movedFieldPaths(place)
	if previous == CleanupPreviousConditional || previous == CleanupPreviousPartial && conditional {
		if a.runtimeFieldReplacements == nil {
			a.runtimeFieldReplacements = map[*ast.AssignmentStatement]Place{}
		}
		a.runtimeFieldReplacements[stmt] = cloneSlicePlanPlace(place)
	}
}

// ResolvedOwnedFieldAssignmentOf reads what an assigned stored field of an owned
// local held, without repeating ownership inference.
func (a *Analyzer) ResolvedOwnedFieldAssignmentOf(stmt *ast.AssignmentStatement) (CleanupPreviousValue, bool) {
	if a == nil {
		return "", false
	}
	previous, ok := a.ownedFieldAssignments[stmt]
	return previous, ok
}
