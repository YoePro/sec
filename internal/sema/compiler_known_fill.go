package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// inferCompilerKnownFill resolves contextual fixed-array, owning-array and
// string construction. Array elements must support ordinary infallible copying,
// independently of the destination extent or requested runtime count.
// Rules: rules/compiler/compiler_known_members.md — "Contextual fill";
// rules/collections/collections.md — §§5,6,7.9;
// rules/memory/copy_move.md — §§3.1–3.4 copy classification.
func (a *Analyzer) inferCompilerKnownFill(expr *ast.CallExpression, expected Type, hasExpected bool) (Type, expressionValue, bool) {
	result := expressionValue{Display: expr.String()}
	if len(expr.GenericArguments) > 0 {
		a.addErrorAtToken(expr.Token, "fill uses target context and does not accept generic arguments")
		return Type{Kind: InvalidType}, result, true
	}
	if !hasExpected || expected.Kind == InvalidType || expected.Kind == "" {
		a.addErrorAtToken(expr.Token, "fill requires an explicit array or string target type")
		return Type{Kind: InvalidType}, result, true
	}
	if expected.Kind == ArrayType && expected.Element != nil {
		if arrayShapeOf(expected) == ArrayShapeFixed {
			if !a.checkCompilerKnownCallArity(expr, "fill", 1, 1) {
				return Type{Kind: InvalidType}, result, true
			}
			valueType, _ := a.inferExpressionWithExpected(expr.Arguments[0], *expected.Element)
			if a.rejectImplicitBorrow(*expected.Element, valueType, expr.Arguments[0]) {
				return Type{Kind: InvalidType}, result, true
			}
			if !a.canInitialize(*expected.Element, valueType, expr.Arguments[0]) {
				a.addErrorAtToken(expressionToken(expr.Arguments[0]), "fill value must be %s, got %s", typeDisplayName(*expected.Element), typeDisplayName(valueType))
				return Type{Kind: InvalidType}, result, true
			}
			if a.rejectNonCopyableFillElement(*expected.Element, expr.Token, "fill") {
				return Type{Kind: InvalidType}, result, true
			}
			if !a.summaryPass {
				if a.fixedArrayFillCalls == nil {
					a.fixedArrayFillCalls = map[*ast.CallExpression]bool{}
				}
				a.fixedArrayFillCalls[expr] = true
			}
			if a.recordConstrainedConstruction(expr, expected) {
				return Type{Kind: InvalidType}, result, true
			}
			return expected, result, true
		}
		if !a.checkCompilerKnownCallArity(expr, "fill", 2, 2) {
			return Type{Kind: InvalidType}, result, true
		}
		valueType, _ := a.inferExpressionWithExpected(expr.Arguments[0], *expected.Element)
		if a.rejectImplicitBorrow(*expected.Element, valueType, expr.Arguments[0]) {
			return Type{Kind: InvalidType}, result, true
		}
		if !a.canInitialize(*expected.Element, valueType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "fill value must be %s, got %s", typeDisplayName(*expected.Element), typeDisplayName(valueType))
			return Type{Kind: InvalidType}, result, true
		}
		if a.rejectNonCopyableFillElement(*expected.Element, expr.Token, "fill") {
			return Type{Kind: InvalidType}, result, true
		}
		constantCount, countOK := a.fillCountArgument(expr.Arguments[1])
		if !countOK {
			return Type{Kind: InvalidType}, result, true
		}
		resultType := compilerKnownResult(expected, a.types["CollectionError"])
		a.recordDynamicArrayFill(expr, expected, resultType, constantCount)
		return resultType, result, true
	}
	if expected.Kind == StringType {
		if !a.checkCompilerKnownCallArity(expr, "fill", 2, 2) {
			return Type{Kind: InvalidType}, result, true
		}
		fragmentType, _ := a.inferExpressionWithExpected(expr.Arguments[0], expected)
		if fragmentType.Kind != StringType && fragmentType.Kind != CharType && fragmentType.Kind != RuneType {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "string fill fragment must be string, char, or rune, got %s", typeDisplayName(fragmentType))
			return Type{Kind: InvalidType}, result, true
		}
		constantCount, countOK := a.fillCountArgument(expr.Arguments[1])
		if !countOK {
			return Type{Kind: InvalidType}, result, true
		}
		// § 50(2): the string form materializes count repetitions; a zero
		// count is the empty string.
		count, constant := a.integerConstantValue(expr.Arguments[1])
		zero := constant && count.Sign() == 0
		if !zero {
			a.recordStringMaterializer(expr, true)
		}
		resultType := compilerKnownResult(expected, a.types["CollectionError"])
		if a.stringFills == nil {
			a.stringFills = map[*ast.CallExpression]ResolvedStringFillPlan{}
		}
		a.stringFills[expr] = ResolvedStringFillPlan{
			FragmentType: semanticSnapshotType(fragmentType), ResultType: semanticSnapshotType(resultType),
			FailureType: a.types["StringError"], ConstantCount: constantCount, ZeroCount: zero,
		}
		return resultType, result, true
	}
	a.addErrorAtToken(expr.Token, "fill target must be a fixed array, owning dynamic array, or string, got %s", typeDisplayName(expected))
	return Type{Kind: InvalidType}, result, true
}

// ResolvedStringFillPlan is the read-only plan of one contextual string
// `try fill(fragment, count)`: the fragment (a string, char or rune) and the
// count are evaluated once, and count repetitions are materialized in one
// allocation. FailureType is the materialization's own StringError; the call
// reports it as CollectionError.AllocationFailed.
type ResolvedStringFillPlan struct {
	FragmentType Type
	ResultType   Type
	FailureType  Type
	// ConstantCount is the proven non-negative count of a signed constant
	// count argument; nil when the count is an unsigned value (MD-155).
	ConstantCount *big.Int
	// ZeroCount is a compile-time zero count: the empty string, which needs no
	// allocation and so no allocation context.
	ZeroCount bool
}

// ResolvedStringFillOf reads the plan of a string fill call; it infers
// nothing. The result is detached.
// Rules: rules/compiler/compiler_known_members.md — § 50(2)–(2A).
func (a *Analyzer) ResolvedStringFillOf(call *ast.CallExpression) (ResolvedStringFillPlan, bool) {
	if a == nil || call == nil {
		return ResolvedStringFillPlan{}, false
	}
	plan, ok := a.stringFills[call]
	if ok && plan.ConstantCount != nil {
		plan.ConstantCount = new(big.Int).Set(plan.ConstantCount)
	}
	return plan, ok
}

// fillCountArgument admits an unsigned count or a non-negative compile-time
// integer constant; a signed runtime count is a compile error, so a negative
// count can never reach fill (MD-155, owner decision 2026-11-28). The
// constant is returned for a signed constant count, nil otherwise.
// Rules: rules/compiler/compiler_known_members.md — § 50(2);
// rules/collections/collections.md — § 17.
func (a *Analyzer) fillCountArgument(expr ast.Expression) (*big.Int, bool) {
	if !a.compilerKnownCountArgument(expr, "fill") {
		return nil, false
	}
	typ, _ := a.inferExpression(expr)
	if typ.Kind == UintType {
		return nil, true
	}
	if value, ok := a.constantConditionIntegerValue(expr); ok {
		if value.Sign() >= 0 {
			return new(big.Int).Set(value), true
		}
		a.addErrorAtTokenWithMetadata(expressionToken(expr), diagnostics.FillCountSigned,
			"fill creates exactly count elements, and a negative count has no meaning. Pass a non-negative count.",
			"fill count must not be negative, got %s", value.String())
		return nil, false
	}
	a.addErrorAtTokenWithMetadata(expressionToken(expr), diagnostics.FillCountSigned,
		"A signed count could be negative at run time. Use an unsigned count, or convert explicitly first, for example `try uint(count)`.",
		"fill count must be unsigned or a non-negative constant, got %s", typeDisplayName(typ))
	return nil, false
}

// rejectNonCopyableFillElement enforces repeated-copy availability for both
// contextual construction and mutable-slice replacement.
// Rules: rules/compiler/compiler_known_members.md — "Contextual fill";
// rules/collections/collections.md — §7.9 "Slice Fill";
// rules/memory/copy_move.md — §§3.1–3.4 copy classification.
func (a *Analyzer) rejectNonCopyableFillElement(element Type, token lexer.Token, operation string) bool {
	classification := CopyClassificationOf(element)
	if classification == CopyTrivial {
		return false
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.FillElementNotCopyable,
		"fill evaluates its source once and copies it into each element. Construct move-only elements individually; a zero extent or count does not make this copy operation available.",
		"%s requires a copyable element type, got %s", operation, typeDisplayName(element))
	return true
}

// IsFixedArrayFillCall reports a resolved contextual fixed-array fill(value):
// the call's type is the target fixed array and its one argument the element
// value copied into every element.
// Rules: rules/compiler/compiler_known_members.md — "Contextual fill".
func (a *Analyzer) IsFixedArrayFillCall(call *ast.CallExpression) bool {
	return a != nil && a.fixedArrayFillCalls[call]
}

// AllocationDynamicArrayFill constructs `try fill(value, count)` into an
// owning dynamic array: a fresh owner grown through the active allocation
// context.
const AllocationDynamicArrayFill AllocationOperationKind = "dynamic-array-fill"

// ResolvedDynamicArrayFillPlan is the read-only plan of one contextual
// `try fill(value, count)` whose target is an owning dynamic array. Owner is
// the compiler-internal temporary owner the copies are appended to, with its
// own storage and backing domain; Allocation is its growth plan. The
// temporary never escapes: success moves it into Ok, failure destroys the
// initialized prefix and ends/reclaims its backing before
// Err(CollectionError.AllocationFailed).
type ResolvedDynamicArrayFillPlan struct {
	Owner      DynamicArrayOwner
	Allocation ResolvedAllocationOperationPlan
	ResultType Type
	// ConstantCount is the proven non-negative count of a signed constant
	// count argument; nil when the count is an unsigned value (MD-155).
	ConstantCount *big.Int
}

// recordDynamicArrayFill publishes the plan of a resolved dynamic-array fill.
// Rules: rules/compiler/compiler_known_members.md — § 50(2);
// rules/collections/collections.md — § 17;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 20-37.
func (a *Analyzer) recordDynamicArrayFill(call *ast.CallExpression, target, resultType Type, constantCount *big.Int) {
	if a.summaryPass || resultType.Kind != ResultType {
		return
	}
	array, dynamic := ResolveDynamicArrayPlan(target)
	if !dynamic {
		return
	}
	site := call.Token
	key := "dynamic-array-fill:" + referenceSiteKey(site)
	owner := DynamicArrayOwner{
		Place: Place{
			Root: "fill.result", RootToken: site, RootID: a.placeRootID(site), RootKind: PlaceRootLocal,
			StorageIdentity: a.placeIdentities.storageIdentity(key), StorageOrigin: StorageOriginAutomatic,
			AddressSpace: AddressSpaceOrdinary, Type: array.ArrayType, Mutable: true, Addressable: true,
		},
		OwnerOrigin: StorageOriginAutomatic,
	}
	owner.OwnerStorage = owner.Place.StorageIdentity
	owner.BackingDomain = a.placeIdentities.invalidationDomain("dynamic-array-backing:" + key)
	context := a.activeAllocationContext()
	plan := ResolvedAllocationOperationPlan{
		Operation: AllocationDynamicArrayFill, ArrayType: array.ArrayType, ElementType: array.ElementType,
		MayAllocate: true, Context: context, StorageOrigin: context.Origin,
		Fallible: true, FailureType: builtinType("CollectionError"), AllocationFailureType: builtinType("AllocationError"),
		Source: site, Receiver: &owner,
	}
	a.resolveAllocationIdentities(&plan, call)
	if a.allocationOperationPlans == nil {
		a.allocationOperationPlans = map[*ast.CallExpression]ResolvedAllocationOperationPlan{}
	}
	a.allocationOperationPlans[call] = plan
	if a.dynamicArrayFills == nil {
		a.dynamicArrayFills = map[*ast.CallExpression]ResolvedDynamicArrayFillPlan{}
	}
	a.dynamicArrayFills[call] = ResolvedDynamicArrayFillPlan{Owner: owner, Allocation: plan, ResultType: semanticSnapshotType(resultType), ConstantCount: constantCount}
	// § 50(2): the owning form allocates count elements; a zero count
	// allocates nothing.
	if count, constant := a.integerConstantValue(call.Arguments[1]); !constant || count.Sign() != 0 {
		a.recordArenaEffect(ArenaEffectCollectionGrowth, "", "", site, true)
	}
}

// ResolvedDynamicArrayFillOf reads the plan of a dynamic-array fill call; it
// allocates and infers nothing. The result is detached.
// Rules: rules/compiler/compiler_known_members.md — § 50(2).
func (a *Analyzer) ResolvedDynamicArrayFillOf(call *ast.CallExpression) (ResolvedDynamicArrayFillPlan, bool) {
	if a == nil || call == nil {
		return ResolvedDynamicArrayFillPlan{}, false
	}
	plan, ok := a.dynamicArrayFills[call]
	if !ok {
		return ResolvedDynamicArrayFillPlan{}, false
	}
	plan.Owner.Place = clonePlace(plan.Owner.Place)
	plan.Allocation.Receiver = &plan.Owner
	if plan.ConstantCount != nil {
		plan.ConstantCount = new(big.Int).Set(plan.ConstantCount)
	}
	return plan, true
}
