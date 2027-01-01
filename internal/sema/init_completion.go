package sema

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Staged construction inside `init`. A stored field whose type has a default
// value holds it from the start of the body, exactly like `let mut x: T`. A
// field without a default holds nothing until init assigns it: it cannot be
// read, and every successful completion must have set it. A custom free and a
// default value are independent (owner decision 2026-12-26): a field that
// reaches a custom free starts with its default when some path reads it or
// completes without setting it. When every path sets it first, that
// assignment is its initialization, so no free runs for a default nobody
// asked for. Each field owns its
// value separately until the instance is complete, so a failing init cleans up
// only the fields it had set, in reverse order of being set, and never runs the
// type's custom free.
//
// Rules:
//   - rules/declarations/impl.md — §§ 15.5, 17, 18
//   - rules/memory/destruction.md — §§ 4(4), 14.1–14.3
//   - rules/types/default_values.md — § 2

// fieldNotSet is the unavailability reason of a field init has not set yet.
const fieldNotSet = "not set"

// ResolvedInitializerField is one stored field of the instance an init builds,
// as the separate Place it is until construction completes. Owned fields carry
// the registration template their assignments use; a Defaulted one is
// registered with it on entry.
type ResolvedInitializerField struct {
	Index        uint32
	Name         string
	Type         Type
	Binding      BindingID
	Place        Place
	Defaulted    bool
	Owned        bool
	Registration ResolvedOwnedCleanupRegistration
}

// initializerState is the init body being analyzed.
type initializerState struct {
	function Function
	fields   []ResolvedInitializerField
	// errors is the number of errors reported before the body.
	errors int
}

// initializedFields are the fields an init of target sets, in declaration
// order. A detached register is built field by field like a struct; its reserved
// bits have no name and stay zero, and its index is the register field's.
// Rules: rules/declarations/impl.md — §§ 15.5, 18; rules/declarations/registers.md — §§ 5, 12.3.
func initializedFields(target Type) []StructField {
	if target.Kind != RegisterType {
		return target.Fields
	}
	fields := make([]StructField, len(target.RegisterFields))
	for index, field := range target.RegisterFields {
		fields[index] = StructField{Name: field.Name, Type: field.Type, Token: field.Token}
	}
	return fields
}

// enterInitializer marks every field without a default value as not set for
// the body of an init; the returned function restores the enclosing state.
// Event storage starts without subscribers and has no value an init could
// assign, so it counts as set.
// Rules: rules/declarations/impl.md — §§ 15.5, 18; rules/types/default_values.md — § 2.
func (a *Analyzer) enterInitializer(function Function) func() {
	previous := a.currentInitializer
	a.currentInitializer = nil
	restore := func() { a.currentInitializer = previous }
	if !function.Initializer || function.ConstructionType == nil {
		return restore
	}
	target, ok := a.types[a.currentImplTarget]
	if !ok || target.Kind != StructType && target.Kind != RegisterType {
		return restore
	}
	state := &initializerState{function: function, errors: len(a.errors)}
	for index, field := range initializedFields(target) {
		// The field is its own storage until completion, so it has a
		// binding identity of its own beside the source field's.
		site := lexer.Token{File: fmt.Sprintf("%s#init:%d:%d", function.Token.File, function.Token.Line, function.Token.Column), Line: index + 1, Column: 1, Lexeme: field.Name}
		key := sourceTokenLocation(site)
		if _, exists := a.bindingIDs[key]; !exists {
			a.bindingIDs[key] = a.nextBindingID
			a.nextBindingID++
		}
		resolved := ResolvedInitializerField{
			Index: uint32(index), Name: field.Name, Type: field.Type, Binding: a.bindingIDs[key],
			Defaulted: IsDefaultable(field.Type) && (!runsCustomFree(field.Type) || a.initializerDefaults[a.bindingIDs[key]]) || isEventFamilyName(field.Type.Name), Owned: mayRequireDestruction(field.Type),
			Place: Place{Root: field.Name, RootToken: site, RootID: a.placeRootID(site), RootKind: PlaceRootLocal,
				Type: field.Type, StorageOrigin: StorageOriginAutomatic, Mutable: true, Addressable: true},
		}
		state.fields = append(state.fields, resolved)
		if resolved.Defaulted || target.Kind == RegisterType && field.Name == "_" {
			continue
		}
		unset := initializerFieldKey(field.Name)
		a.availabilityStates[unset] = unavailableState(fieldNotSet, function.Token)
	}
	a.currentInitializer = state
	return restore
}

// initializerFieldKey is the availability key of one field of the instance
// being built. An implicit member `f` resolves to the same Place as `self.f`.
// Rules: rules/declarations/impl.md — §§ 8, 18.
func initializerFieldKey(name string) string { return "self." + name }

// implicitMemberPlace resolves an implicit member `f` of the receiver to the
// Place `self.f`, so both spellings share one state.
// Rules: rules/declarations/impl.md — §§ 8, 18.
func (a *Analyzer) implicitMemberPlace(expr *ast.Identifier) (Place, bool) {
	if symbol, ok := a.symbols.lookup(expr.Value); !ok || !symbol.ImplicitMember {
		return Place{}, false
	}
	return a.resolvePlace(&ast.MemberExpression{Token: expr.Token, Object: &ast.Identifier{Token: expr.Token, Value: "self"}, Property: expr})
}

// summarizesInitializerDefaults selects the inits whose bodies are summarized
// to learn which fields rely on a default value: those with a defaultable
// field that reaches a custom free.
// Rules: rules/declarations/impl.md — §§ 15.5, 18; rules/types/default_values.md — §§ 2, 37.
func (a *Analyzer) summarizesInitializerDefaults(function Function) bool {
	if !function.Initializer || function.ConstructionType == nil {
		return false
	}
	target := a.types[a.currentImplTarget]
	return target.Kind == StructType && slices.ContainsFunc(target.Fields, func(field StructField) bool {
		return IsDefaultable(field.Type) && runsCustomFree(field.Type)
	})
}

// needInitializerDefault records, while bodies are summarized, that an init
// relies on the default value of a field that reaches a custom free. The final
// analysis then starts the field with that default.
// Rules: rules/declarations/impl.md — §§ 15.5, 18; rules/types/default_values.md — §§ 2, 37.
func (a *Analyzer) needInitializerDefault(name string) {
	for _, field := range a.currentInitializer.fields {
		if field.Name != name || !IsDefaultable(field.Type) {
			continue
		}
		if a.initializerDefaults == nil {
			a.initializerDefaults = map[BindingID]bool{}
		}
		a.initializerDefaults[field.Binding] = true
	}
}

// runsCustomFree reports a type whose default value would reach a custom free.
// Rules: rules/types/default_values.md — § 37(1),(3); rules/declarations/impl.md — § 18.
func runsCustomFree(typ Type) bool {
	plans := ResolveDestructionPlans(typ)
	if plans.Plans[plans.Root].CustomFree {
		return true
	}
	switch typ.Kind {
	case StructType:
		for _, field := range typ.Fields {
			if runsCustomFree(field.Type) {
				return true
			}
		}
	case ArrayType:
		// An empty dynamic array holds no element.
		length, fixed := exactFixedArrayLength(typ)
		return fixed && length.Sign() != 0 && typ.Element != nil && runsCustomFree(*typ.Element)
	case UnionType:
		variant, ok := unionVariantByName(typ, typ.UnionDefault)
		if !ok {
			return false
		}
		if variant.Payload != nil && runsCustomFree(*variant.Payload) {
			return true
		}
		for _, field := range variant.PayloadFields {
			if runsCustomFree(field.Type) {
				return true
			}
		}
	}
	return false
}

// recordInitializerFields completes the owned fields' registration templates
// when the body's root cleanup scope opens and publishes the field Places.
// Rules: rules/memory/destruction.md — §§ 6.1, 14.3.
func (a *Analyzer) recordInitializerFields(root CleanupScopeID) {
	state := a.currentInitializer
	if state == nil || root == 0 {
		return
	}
	for index := range state.fields {
		field := &state.fields[index]
		if !field.Owned {
			continue
		}
		field.Registration = ResolvedOwnedCleanupRegistration{
			Action: a.cleanupIdentities.owned(field.Binding, state.function.Token),
			Scope:  root, Invocation: a.currentCallable, Binding: field.Binding,
			Place: cloneSlicePlanPlace(field.Place), Activation: CleanupAtFunctionEntry,
			Destruction: ResolveDestructionPlans(field.Type),
		}
		a.noteCleanupOwner(field.Registration)
	}
	if a.summaryPass {
		return
	}
	if a.initializerFields == nil {
		a.initializerFields = map[sourceTokenKey][]ResolvedInitializerField{}
	}
	a.initializerFields[sourceTokenLocation(state.function.Token)] = state.fields
}

// ResolvedInitializerFieldsOf returns the separately owned fields of the
// instance an init builds, in declaration order.
// Rules: rules/declarations/impl.md — § 18; rules/memory/destruction.md — § 14.3.
func (a *Analyzer) ResolvedInitializerFieldsOf(function Function) ([]ResolvedInitializerField, bool) {
	if a == nil || !function.Initializer {
		return nil, false
	}
	stored, ok := a.initializerFields[sourceTokenLocation(function.Token)]
	fields := append([]ResolvedInitializerField(nil), stored...)
	for index := range fields {
		fields[index].Place = cloneSlicePlanPlace(fields[index].Place)
		if fields[index].Owned {
			fields[index].Registration = cloneOwnedCleanupRegistration(fields[index].Registration)
		}
	}
	return fields, ok
}

// ResolvedInitializerDeclaration returns the registered function of an init
// declared in an impl of owner.
// Rules: rules/declarations/impl.md — §§ 15.1, 16.
func (a *Analyzer) ResolvedInitializerDeclaration(owner string, initializer *ast.InitDeclaration) (Function, bool) {
	if a == nil || initializer == nil {
		return Function{}, false
	}
	return a.lookupFunctionByToken(initFunctionName(owner), initializer.Token)
}

// initializerFieldTarget is the field a whole-field assignment in an init
// writes, spelled `self.f` or `f`.
// Rules: rules/declarations/impl.md — §§ 8, 18.
func (a *Analyzer) initializerFieldTarget(target ast.Expression) (*ResolvedInitializerField, bool) {
	if a.currentInitializer == nil {
		return nil, false
	}
	name := ""
	switch target := target.(type) {
	case *ast.Identifier:
		if symbol, ok := a.symbols.lookup(target.Value); !ok || !symbol.ImplicitMember {
			return nil, false
		}
		name = target.Value
	case *ast.MemberExpression:
		if object, ok := target.Object.(*ast.Identifier); !ok || object.Value != "self" || target.Property == nil {
			return nil, false
		}
		name = target.Property.Value
	}
	for index := range a.currentInitializer.fields {
		if a.currentInitializer.fields[index].Name == name {
			return &a.currentInitializer.fields[index], true
		}
	}
	return nil, false
}

// commitInitializerField records what an assigned field of the instance being
// built held before, and marks it set.
// Rules: rules/memory/destruction.md — §§ 13.1–13.3, 14.3.
func (a *Analyzer) commitInitializerField(stmt *ast.AssignmentStatement) {
	field, ok := a.initializerFieldTarget(stmt.Target)
	if !ok {
		return
	}
	previous := CleanupPreviousAvailable
	key := initializerFieldKey(field.Name)
	if _, unavailable := a.availabilityStates[key]; unavailable {
		previous = a.reassignedPerIteration(key, CleanupPreviousUnavailable)
		if isConditionallyUnavailable(a.availabilityStates[key]) {
			previous = CleanupPreviousConditional
		}
	}
	clearRootPlaceStateMaps(a.availabilityStates, key)
	if !field.Owned || stmt.Operator != "=" && stmt.Operator != "<-" {
		return
	}
	registration := field.Registration
	registration.Action = a.cleanupIdentities.owned(field.Binding, stmt.Token)
	registration.Activation = CleanupAfterInitialization
	plan := ResolvedOwnedCleanupAssignment{Previous: previous, Registration: registration, Executor: a.currentCallable,
		ExecutionScope: a.currentCleanupScope, EmptyDeclaration: field.Registration.Action}
	if previous != CleanupPreviousUnavailable {
		plan.Cleanup.Inherit = field.Binding
	}
	if previous != CleanupPreviousAvailable {
		plan.Cleanup.Register = registration.Action
	}
	if a.ownedCleanupAssignments == nil {
		a.ownedCleanupAssignments = map[*ast.AssignmentStatement]ResolvedOwnedCleanupAssignment{}
	}
	a.ownedCleanupAssignments[stmt] = plan
}

// checkInitializerComplete rejects a successful end of init that may leave a
// field without a value.
// Rules: rules/declarations/impl.md — § 15.5.
func (a *Analyzer) checkInitializerComplete(token lexer.Token) {
	a.recordConstructedOrigin()
	if a.currentInitializer == nil {
		return
	}
	if a.summaryPass {
		for _, field := range a.currentInitializer.fields {
			if _, unset := a.availabilityStates[initializerFieldKey(field.Name)]; unset {
				a.needInitializerDefault(field.Name)
			}
		}
		return
	}
	for _, reported := range a.errors[min(a.currentInitializer.errors, len(a.errors)):] {
		if reported.ID != diagnostics.InitializerFieldNotSet && reported.Severity == diagnostics.SeverityError {
			// A rejected assignment already explains why its field is not set.
			return
		}
	}
	for _, field := range a.currentInitializer.fields {
		key := initializerFieldKey(field.Name)
		if _, unset := a.availabilityStates[key]; !unset {
			continue
		}
		problem := "init completes without setting field %s"
		if isConditionallyUnavailable(a.availabilityStates[key]) {
			problem = "init may complete without setting field %s"
		}
		a.addErrorAtTokenWithMetadata(token, diagnostics.InitializerFieldNotSet,
			fmt.Sprintf("Assign self.%s on every path that completes init. Type %s has no default value, so the field holds nothing until then.", field.Name, typeDisplayName(field.Type)),
			problem, field.Name)
	}
}

// reportUnsetInitializerField explains a use of a field, or of the whole
// instance, that init has not set yet.
// Rules: rules/declarations/impl.md — §§ 15.5, 18.
func (a *Analyzer) reportUnsetInitializerField(place Place, movedKey string, token lexer.Token) bool {
	state := a.availabilityStates[movedKey]
	if !strings.Contains(availabilityReasonSeparator+state.Reasons+availabilityReasonSeparator, availabilityReasonSeparator+fieldNotSet+availabilityReasonSeparator) {
		return false
	}
	name := strings.TrimPrefix(movedKey, "self.")
	if a.summaryPass && a.currentInitializer != nil {
		if place.Root == "self" && len(place.Projections) == 0 {
			for _, field := range a.currentInitializer.fields {
				if _, unset := a.availabilityStates[initializerFieldKey(field.Name)]; unset {
					a.needInitializerDefault(field.Name)
				}
			}
		}
		a.needInitializerDefault(name)
	}
	message := fmt.Sprintf("field %s is used before init sets it", name)
	if isConditionallyUnavailable(state) {
		message = fmt.Sprintf("field %s may be used before init sets it", name)
	}
	if place.Root == "self" && len(place.Projections) == 0 {
		message = fmt.Sprintf("self is used as a whole before init sets field %s", name)
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.InitializerFieldNotSet,
		fmt.Sprintf("Assign self.%s first. A field whose type has no default value holds nothing until init assigns it.", name), "%s", message)
	return true
}
