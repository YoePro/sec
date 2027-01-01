package sema

import (
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// collectionGrowthContract classifies backing growth by canonical member ID,
// never by the spelling of a user method. Bounded collection mutation does not
// grow backing; independent element/callback effects remain separate.
// Rules: rules/collections/collections.md — §§6.4,6.7,13.2,13.10,13.12,14.7,14.8,15.3-15.5;
// rules/memory/allocation.md — §§3(1),24(2)-(3).
func collectionGrowthContract(typ Type, member CompilerKnownMember) AllocationKnowledge {
	switch member.ID {
	case "CKM-DYNAMIC-ARRAY-APPEND":
		return AllocationMayAllocate
	case "CKM-STRING-TOBYTEARRAY", "CKM-STRING-TOCHARARRAY", "CKM-STRING-TORUNEARRAY":
		// core-library.md § 5.3: materialization allocates through the
		// active context (MD-072, MD-073).
		return AllocationMayAllocate
	case "CKM-LIST-APPEND", "CKM-LIST-INSERT", "CKM-SET-ADD":
		if dynamicCollection(dereferenceType(typ)) {
			return AllocationMayAllocate
		}
		return AllocationFree
	case "CKM-SET-UNION", "CKM-SET-INTERSECTION", "CKM-SET-DIFFERENCE", "CKM-SET-SYMMETRIC-DIFFERENCE":
		// § 15.3: set algebra builds a new owning set of the receiver's
		// identity; a dynamic result needs backing storage.
		if dynamicCollection(dereferenceType(typ)) {
			return AllocationMayAllocate
		}
		return AllocationFree
	case "CKM-LIST-RESERVE", "CKM-MAP-RESERVE", "CKM-SET-RESERVE",
		"CKM-LIST-WITHCAPACITY", "CKM-MAP-WITHCAPACITY", "CKM-SET-WITHCAPACITY":
		return AllocationMayAllocate
	}
	return member.AllocationBehavior
}

// recordCollectionGrowth records a potential backing allocation after successful
// resolution. Proven empty requests need no backing, but argument evaluation
// retains its own effects. No capacity is guessed for an existing collection.
// Rules: rules/collections/collections.md — §§6.7,13.12,14.8,15.5;
// rules/memory/allocation.md — §§3(2a),24(1)-(6).
func (a *Analyzer) recordCollectionGrowth(call *ast.CallExpression) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return
	}
	contract, known := a.CompilerKnownMemberAt(member.Property.Token.File, member.Property.Token.Line, member.Property.Token.Column)
	if !known || contract.AllocationBehavior != AllocationMayAllocate {
		return
	}
	if _, text := a.stringMaterializerSites[call]; text {
		return // a string materialization, published by reportStringMaterializations
	}
	a.recordDynamicArrayAllocation(call, member, contract)
	a.recordRuneArrayMaterialization(call, member, contract)
	a.recordStringArrayMaterialization(call, member, contract)
	a.recordCoreArrayMaterializationSite(member, contract)
	if (contract.Name == "Reserve" || contract.Name == "WithCapacity") && len(call.Arguments) == 1 {
		if count, constant := a.integerConstantValue(call.Arguments[0]); constant && count.Sign() == 0 {
			return
		}
	}
	if entry, rangeAppend := a.resolvedRangeAppends[call]; rangeAppend && entry.Length != nil && entry.Length.Sign() == 0 {
		return
	}
	a.recordArenaEffect(ArenaEffectCollectionGrowth, "", "", member.Property.Token, true)
}

// inferCompilerKnownMemberCall publishes allocation effects only after the
// compiler-owned member call has passed its argument and receiver checks.
// Rules: rules/memory/allocation.md — §§3(1),24(1)-(6);
// rules/collections/collections.md — §§6.5,19.
func (a *Analyzer) inferCompilerKnownMemberCall(expr *ast.CallExpression) (Type, expressionValue, bool) {
	typ, value, handled := a.inferValidatedCompilerKnownMemberCall(expr)
	if handled {
		a.invalidateDynamicArrayLengthFacts(expr)
	}
	if handled && typ.Kind != InvalidType {
		if a.checkStructuralMutationBorrow(expr) {
			delete(a.resolvedRangeAppends, expr)
			return Type{Kind: InvalidType}, value, true
		}
		if a.storeInCollection(expr) {
			return Type{Kind: InvalidType}, value, true
		}
		a.recordCollectionGrowth(expr)
		a.recordCollectionCallableEscape(expr)
	}
	return typ, value, handled
}

// invalidateDynamicArrayLengthFacts ends index refinements after a member
// call on an owning T[] other than a pure length observation: Append,
// Clear, RemoveAt and every later mutating member may change the length.
// Arguments were analyzed first, so an index inside them keeps its proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 13, 40-41, 49.
func (a *Analyzer) invalidateDynamicArrayLengthFacts(call *ast.CallExpression) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return
	}
	receiver, typed := a.expressionTypes[member.Object]
	if !typed {
		return
	}
	if _, dynamic := ResolveDynamicArrayPlan(dereferenceType(receiver)); !dynamic {
		return
	}
	switch member.Property.Value {
	case "Len", "IsEmpty", "SizeOf":
		return
	}
	a.bumpDynamicArrayLengthEpoch()
}

// reportCollectionGrowthWithoutContext rejects, once every growth site is
// published, each reachable collection-growth site (dynamic array and
// collection growth, nonzero WithCapacity/Reserve, core array
// materialization) and escaping closure environment on a target profile that
// provides no allocation context. Unknown allocation capabilities are no permission to allocate, and no
// global allocator is selected; CollectionError.AllocationFailed is only the
// runtime failure inside a valid context. A core body only a core caller
// reaches does not fail the build. A resolved allocation-disabled profile
// (noalloc) is left to validateNoAllocTargetRoots, which rejects every
// allocation reachable from a program root and gives unreached declarations
// no obligation. Set literals report their own context error in
// reportSetLiteralConstructions.
// Rules: rules/memory/allocation.md — §§ 3(2a), 17(9), 22;
// rules/collections/collections.md — §§ 13.12, 14.8, 15.5.
func (a *Analyzer) reportCollectionGrowthWithoutContext() {
	context := a.activeAllocationContext()
	if context.Available || a.callGraph == nil || a.AllocationCapabilities().ForbidsAllocation() {
		return
	}
	literals := map[sourceTokenKey]bool{}
	for _, site := range a.setLiteralSites {
		literals[sourceTokenLocation(site.token)] = true
	}
	reported := map[sourceTokenKey]bool{}
	var sites []ArenaEffectSite
	for _, node := range a.callGraph.Nodes() {
		for _, site := range a.callGraph.arenaEffects[node.ID] {
			key := sourceTokenLocation(site.Source)
			if site.Kind != ArenaEffectCollectionGrowth && site.Kind != ArenaEffectClosureEnvironment || !site.MayAllocate || literals[key] || reported[key] || !a.callableDemandedByProgram(node.ID) {
				continue
			}
			reported[key] = true
			sites = append(sites, site)
		}
	}
	sort.SliceStable(sites, func(left, right int) bool {
		l, r := sites[left].Source, sites[right].Source
		if l.File != r.File {
			return l.File < r.File
		}
		if l.Line != r.Line {
			return l.Line < r.Line
		}
		return l.Column < r.Column
	})
	for _, site := range sites {
		what := "collection growth"
		if site.Kind == ArenaEffectClosureEnvironment {
			what = "escaping closure environment storage"
		}
		a.reportCollectionContextMissing(site.Source, what, context.Profile)
	}
}

// reportCollectionContextMissing is the S1293 error for one allocating
// collection operation; what names it in the message.
// Rules: rules/memory/allocation.md — §§ 3(2a), 22.
func (a *Analyzer) reportCollectionContextMissing(source lexer.Token, what, profile string) {
	if missing := a.AllocationCapabilities().Missing; missing != "" {
		a.addErrorAtTokenWithMetadata(source, diagnostics.CollectionGrowthWithoutAllocationContext,
			unqualifiedHeapHelp, "%s needs an allocation context, but %s", what, a.missingHeapDisplay(missing))
		return
	}
	if !a.AllocationCapabilities().ProfileKnown {
		if profile == "" {
			profile = "unresolved"
		}
		a.addErrorAtTokenWithMetadata(source, diagnostics.CollectionGrowthWithoutAllocationContext,
			"Select a resolved allocation profile with a valid Arena context, or use fixed or bounded storage.",
			"%s needs an allocation context, but allocation capabilities for target profile %q are unresolved", what, profile)
		return
	}
	a.addErrorAtTokenWithMetadata(source, diagnostics.CollectionGrowthWithoutAllocationContext,
		"Use fixed or bounded storage or a caller-provided buffer, or select a target profile that provides an allocation context.",
		"%s needs an allocation context, but target profile %q provides none", what, profile)
}

// recordCollectionCallableEscape treats inserting a closure into a collection
// that outlives the frame (Append, Insert, Add on a receiver reached through a
// reference or a non-local holder) as an escape of its environment.
// Rules: rules/declarations/lambda-functions.md — §§ 24, 25; rules/memory/allocation.md — § 18(2a).
func (a *Analyzer) recordCollectionCallableEscape(call *ast.CallExpression) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil || len(call.Arguments) == 0 {
		return
	}
	switch member.Property.Value {
	case "Append", "Insert", "Add":
	default:
		return
	}
	if !a.receiverOutlivesFrame(member.Object) {
		return
	}
	a.recordCallableEnvironmentEscape(call.Arguments[len(call.Arguments)-1], member.Property.Token)
}
