package sema

import (
	"math/big"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// BindingID is the stable identity assigned by one successful analysis to a
// parameter or local declaration. Zero is reserved for unresolved bindings.
type BindingID uint32

type BindingKind string

const (
	BindingParameter BindingKind = "parameter"
	BindingLocal     BindingKind = "local"
)

type ResolvedBinding struct {
	ID      BindingID
	Kind    BindingKind
	Name    string
	Type    Type
	Mutable bool
	// EmptyInitialization marks a mutable NonDefaultable union binding
	// declared without an initializer: it starts in the compiler-known
	// `empty` initialization state, which is not a union value
	// (unions.md § 7.1–7.3).
	EmptyInitialization bool
}

// TestIdentity is the structured semantic identity of a test invocation. A
// top-level test has one path component; future subtests extend Path rather
// than defining identity through concatenated display or linker names.
//
// Rules:
//   - rules/tooling/testing.md — § 6 "Test identity"
type TestIdentity struct {
	Module string
	Path   []string
}

// TestSourceLocation identifies the source declaration independently of any
// generated harness entry or backend symbol.
//
// Rules:
//   - rules/tooling/testing.md — § 33.1 "Explicit semantic identity"
type TestSourceLocation struct {
	File      string
	Line      int
	Column    int
	EndLine   int
	EndColumn int
}

// TestCategory distinguishes same-module white-box tests from project tests/
// integration modules. It is compiler metadata, never a generated symbol kind.
// Rules: rules/tooling/testing.md §§4.3,8.1,39.4.
type TestCategory string

const (
	TestWhiteBox    TestCategory = "white-box"
	TestIntegration TestCategory = "integration"
)

// ResolvedTestMetadata is the compiler-owned frontend description consumed by
// later test planning, canonical IR, and tooling integrations.
//
// Rules:
//   - rules/tooling/testing.md — § 6 "Test identity"
//   - rules/tooling/testing.md — § 33.1 "Explicit semantic identity"
//   - rules/tooling/testing.md — § 39.4 "Runnable test metadata"
type ResolvedTestMetadata struct {
	Category    TestCategory
	Identity    TestIdentity
	Name        string
	Source      TestSourceLocation
	Declaration *ast.TestDeclaration
}

type TestingOperationKind string

const (
	TestingOperationPass         TestingOperationKind = "pass"
	TestingOperationFail         TestingOperationKind = "fail"
	TestingOperationSkip         TestingOperationKind = "skip"
	TestingOperationExpect       TestingOperationKind = "expect"
	TestingOperationRequire      TestingOperationKind = "require"
	TestingOperationLog          TestingOperationKind = "log"
	TestingOperationExpectEqual  TestingOperationKind = "expect-equal"
	TestingOperationRequireEqual TestingOperationKind = "require-equal"
	// TestingOperationRun creates a synchronous subtest (testing.md § 22).
	TestingOperationRun TestingOperationKind = "run"
)

// ResolvedTestingOperation records a compiler-known testing call validated in
// its owning source-test context. Tooling and later compiler stages consume
// this fact instead of treating testing as an imported module or ordinary value.
//
// Rules:
//   - rules/tooling/testing.md — §11 "Compiler-known testing namespace"
//   - rules/tooling/testing.md — §§12–18 test operations and expectations
type ResolvedTestingOperation struct {
	Kind      TestingOperationKind
	Test      *ast.TestDeclaration
	Condition ast.Expression
	Expected  ast.Expression
	Actual    ast.Expression
	Message   ast.Expression
	// Equality is the comparison plan of ExpectEqual/RequireEqual.
	Equality *TestingEqualityPlan
	// Name and Body are the runtime subtest name and the subtest body of a
	// testing.Run (testing.md §§ 22.2-22.4).
	Name ast.Expression
	Body *ast.LambdaExpression
}

// TestingEqualityPlan is the resolved comparison of an equality expectation
// (testing.md §§ 18.5-18.6): Comparison is the compiler-owned
// `expected == actual` over the source operands, analyzed with the facts of an
// ordinary == expression (operand shaping, unit comparison and the resolved
// operator) without inferring either operand again, so lowering evaluates
// each operand exactly once through canonical Sec equality. OperandType is
// the shaped expected operand type, named by a failure that cannot render the
// values (§ 19.4).
type TestingEqualityPlan struct {
	Comparison  *ast.InfixExpression
	OperandType Type
}

type InterpolationFormatKind string

const (
	InterpolationFormatDirectText    InterpolationFormatKind = "direct-text"
	InterpolationFormatCompilerKnown InterpolationFormatKind = "compiler-known-tostring"
	InterpolationFormatUserToString  InterpolationFormatKind = "user-tostring"
)

// ResolvedInterpolationHole records the canonical formatter selected for one
// source-order interpolation expression. Exactly one of CompilerKnownID or
// UserFunction is populated for conversion-backed holes.
type ResolvedInterpolationHole struct {
	SourceIndex     int
	ValueType       Type
	Kind            InterpolationFormatKind
	CompilerKnownID string
	UserFunction    *Function
}

// ResolvedInterpolationPlan is the complete frontend validation result for an
// interpolated literal. Runtime concatenation planning consumes this fact
// instead of repeating member lookup.
type ResolvedInterpolationPlan struct {
	Holes []ResolvedInterpolationHole
}

// StringConcatSegmentKind identifies one source-ordered operation in the
// canonical maximal string-concatenation plan.
type StringConcatSegmentKind string

const (
	StringConcatConstantString   StringConcatSegmentKind = "constant-string"
	StringConcatString           StringConcatSegmentKind = "string"
	StringConcatChar             StringConcatSegmentKind = "char"
	StringConcatRune             StringConcatSegmentKind = "rune"
	StringConcatBuiltinFormatted StringConcatSegmentKind = "builtin-formatted"
	StringConcatMaterialized     StringConcatSegmentKind = "materialized-string"
	// StringConcatRepeatCount is the unsigned count after the one text segment
	// that string fill repeats (compiler_known_members.md § 50(2)).
	StringConcatRepeatCount StringConcatSegmentKind = "repeat-count"
	// StringConcatFallibleText is a Result[string, StringError] operand, such
	// as a ToString() call, whose failure joins the plan's single StringError
	// failure channel handled by the try around the whole concatenation.
	StringConcatFallibleText StringConcatSegmentKind = "fallible-text"
)

// StringConcatSegment preserves one exact-once expression or constant text
// segment. Conversion-backed interpolation segments carry the formatter that
// Sema already selected; later stages must not repeat member lookup.
type StringConcatSegment struct {
	Kind            StringConcatSegmentKind
	Expression      ast.Expression
	Text            string
	ValueType       Type
	CompilerKnownID string
	UserFunction    *Function
	SourceIndex     int
}

// StringConcatPlan is the canonical maximal frontend plan for one contiguous
// concatenation/interpolation expression. Segments are in evaluation order.
type StringConcatPlan struct {
	Segments []StringConcatSegment
	// Runtime is false for a plan fully resolved at compile time, which folds
	// to static string data and is not fallible (MD-004).
	Runtime bool
	// FoldedText is the exact decoded result when Runtime is false. Later
	// stages consume this value directly and never rebuild it from the AST.
	FoldedText string
	// Allocation is the resolved allocation context and failure channel of a
	// runtime plan.
	Allocation StringMaterializationAllocation
	// Interpolated marks a plan holding an interpolation, whose materialization
	// keeps the mandatory try of MD-004 (MD-039 § 1(4)).
	Interpolated bool
	// Failure is the failure mode the source selected for a runtime plan.
	Failure StringMaterializationFailureMode
}

type ResolvedForIterationKind string

const (
	// ForIterationCompilerKnownIterator is the explicit, statically dispatched
	// Iterator[T] protocol from rules/control-flow/flowcontrol_for.md section 37.
	ForIterationCompilerKnownIterator ResolvedForIterationKind = "compiler-known-iterator"
)

// ResolvedForIteration records the operation selected by Sema for a protocol-
// based loop. Lowering and tooling consume this fact instead of rediscovering
// iteration from member names. It is compile-time metadata only.
type ResolvedForIteration struct {
	Kind                    ResolvedForIterationKind
	SourceType              Type
	ElementType             Type
	Next                    Function
	RequiresMutableReceiver bool
	// Conformance is the concrete compiler-known Iterator[T] interface
	// instance through which the source type participates.
	Conformance Type
	// NextCallable is the call-graph identity of the resolved concrete Next
	// target; its effect, allocation, and reachability facts are queried
	// through the call graph rather than re-derived. It is empty only when
	// conformance itself is invalid and Next could not be resolved.
	NextCallable CallableID
	// Source distinguishes reusable iterator storage, advanced in place
	// through mutable authority, from a fresh owned temporary retained as
	// compiler-generated loop state.
	Source      ForIteratorSourceKind
	SourcePlace Place
	// Binding is the single owned value binding or the discard binding.
	Binding ForIteratorBindingKind
	// DestroysTemporary records that the fresh temporary iterator is not
	// trivially destructible and is destroyed when the loop exits.
	DestroysTemporary bool
}

// ForIteratorSourceKind classifies the iterator state used by one loop.
type ForIteratorSourceKind string

const (
	ForIteratorReusableStorage ForIteratorSourceKind = "reusable-storage"
	// ForIteratorBorrowedView is a `ref mut Iterator[T]` borrowed interface
	// view: Next is dispatched at runtime through the view, never owned
	// (flowcontrol_for.md § 37.1; MD-057).
	ForIteratorBorrowedView   ForIteratorSourceKind = "borrowed-interface-view"
	ForIteratorFreshTemporary ForIteratorSourceKind = "fresh-temporary"
)

// ForIteratorBindingKind classifies the single Iterator[T] loop binding.
type ForIteratorBindingKind string

const (
	ForIteratorOwnedValueBinding ForIteratorBindingKind = "owned-value"
	ForIteratorDiscardBinding    ForIteratorBindingKind = "discard"
)

// CallableCapabilityFact is the compiler-owned editor/lowering view of the
// invocation authority defined by rules/declarations/lambda-functions.md.
// Tooling consumes these facts instead of reconstructing capability semantics
// from source prefixes.
type CallableCapabilityFact struct {
	Capability            CallableCapability
	Spelling              string
	InvocationRequirement string
	ConsumesCallable      bool
	// CopyRestriction says why a value may move but not be copied, or is empty.
	CopyRestriction string
}

// ResolvedConstruction records the init overload selected by a new
// expression. Construction remains distinct from both calls and conversions.
type ResolvedConstruction struct {
	Initializer Function
	Target      Type
	ErrorType   *Type
	Implicit    bool
	// Call is the call of Initializer this construction makes.
	Call *ast.CallExpression
}

type ResolvedOperatorKind string

const (
	ResolvedIntegerUnaryPlus                 ResolvedOperatorKind = "integer-unary-plus"
	ResolvedIntegerNegateChecked             ResolvedOperatorKind = "integer-negate-checked"
	ResolvedIntegerBitNot                    ResolvedOperatorKind = "integer-bit-not"
	ResolvedIntegerAddChecked                ResolvedOperatorKind = "integer-add-checked"
	ResolvedIntegerSubtractChecked           ResolvedOperatorKind = "integer-subtract-checked"
	ResolvedIntegerMultiplyChecked           ResolvedOperatorKind = "integer-multiply-checked"
	ResolvedIntegerDivideChecked             ResolvedOperatorKind = "integer-divide-checked"
	ResolvedIntegerRemainderChecked          ResolvedOperatorKind = "integer-remainder-checked"
	ResolvedIntegerBitAnd                    ResolvedOperatorKind = "integer-bit-and"
	ResolvedIntegerBitOr                     ResolvedOperatorKind = "integer-bit-or"
	ResolvedIntegerBitXor                    ResolvedOperatorKind = "integer-bit-xor"
	ResolvedIntegerShiftLeftUnsignedChecked  ResolvedOperatorKind = "integer-shift-left-unsigned-checked"
	ResolvedIntegerShiftLeftSignedChecked    ResolvedOperatorKind = "integer-shift-left-signed-checked"
	ResolvedIntegerShiftRightUnsignedChecked ResolvedOperatorKind = "integer-shift-right-unsigned-checked"
	ResolvedIntegerShiftRightSignedChecked   ResolvedOperatorKind = "integer-shift-right-signed-checked"
	ResolvedIntegerCompareEQ                 ResolvedOperatorKind = "integer-compare-eq"
	ResolvedIntegerCompareNE                 ResolvedOperatorKind = "integer-compare-ne"
	ResolvedIntegerCompareLT                 ResolvedOperatorKind = "integer-compare-lt"
	ResolvedIntegerCompareLE                 ResolvedOperatorKind = "integer-compare-le"
	ResolvedIntegerCompareGT                 ResolvedOperatorKind = "integer-compare-gt"
	ResolvedIntegerCompareGE                 ResolvedOperatorKind = "integer-compare-ge"
	// Character comparisons compare char by unsigned 8-bit value and rune by
	// Unicode scalar value (operators.md "Character ordering", "Rune
	// ordering"); both operands have the same character type (MD-105).
	ResolvedCharacterCompareEQ ResolvedOperatorKind = "character-compare-eq"
	ResolvedCharacterCompareNE ResolvedOperatorKind = "character-compare-ne"
	ResolvedCharacterCompareLT ResolvedOperatorKind = "character-compare-lt"
	ResolvedCharacterCompareLE ResolvedOperatorKind = "character-compare-le"
	ResolvedCharacterCompareGT ResolvedOperatorKind = "character-compare-gt"
	ResolvedCharacterCompareGE ResolvedOperatorKind = "character-compare-ge"
	// Duration comparisons order two core durations by their signed int64
	// nanosecond count (temporal.md § 5.5; owner decision 2026-11-08).
	ResolvedDurationCompareEQ ResolvedOperatorKind = "duration-compare-eq"
	ResolvedDurationCompareNE ResolvedOperatorKind = "duration-compare-ne"
	ResolvedDurationCompareLT ResolvedOperatorKind = "duration-compare-lt"
	ResolvedDurationCompareLE ResolvedOperatorKind = "duration-compare-le"
	ResolvedDurationCompareGT ResolvedOperatorKind = "duration-compare-gt"
	ResolvedDurationCompareGE ResolvedOperatorKind = "duration-compare-ge"
	ResolvedEnumCompareEQ     ResolvedOperatorKind = "enum-compare-eq"
	ResolvedEnumCompareNE     ResolvedOperatorKind = "enum-compare-ne"
	// Derived struct equality (struct.md § 13; operators.md § 51): the
	// field-by-field plan is ResolvedStructEqualityOf.
	ResolvedStructCompareEQ          ResolvedOperatorKind = "struct-compare-eq"
	ResolvedStructCompareNE          ResolvedOperatorKind = "struct-compare-ne"
	ResolvedUnionCompareEQ           ResolvedOperatorKind = "union-compare-eq"
	ResolvedUnionCompareNE           ResolvedOperatorKind = "union-compare-ne"
	ResolvedArrayCompareEQ           ResolvedOperatorKind = "array-compare-eq"
	ResolvedArrayCompareNE           ResolvedOperatorKind = "array-compare-ne"
	ResolvedMembershipCompare        ResolvedOperatorKind = "membership-compare"
	ResolvedBoolNot                  ResolvedOperatorKind = "bool-not"
	ResolvedNegatedMembershipCompare ResolvedOperatorKind = "negated-membership-compare"
	ResolvedMatrixMultiply           ResolvedOperatorKind = "matrix-multiply"
	// Binary floating operators over one built-in float type (float,
	// float32, float64): nearest-even rounding, IEEE NaN/infinity/signed-zero
	// behavior, no checked failure; `%` is the truncation remainder and
	// comparisons are ordered except `!=` (package20.md §§ 20–26).
	ResolvedFloatUnaryPlus ResolvedOperatorKind = "float-unary-plus"
	ResolvedFloatNegate    ResolvedOperatorKind = "float-negate"
	ResolvedFloatAdd       ResolvedOperatorKind = "float-add"
	ResolvedFloatSubtract  ResolvedOperatorKind = "float-subtract"
	ResolvedFloatMultiply  ResolvedOperatorKind = "float-multiply"
	ResolvedFloatDivide    ResolvedOperatorKind = "float-divide"
	ResolvedFloatRemainder ResolvedOperatorKind = "float-remainder"
	ResolvedFloatCompareEQ ResolvedOperatorKind = "float-compare-eq"
	ResolvedFloatCompareNE ResolvedOperatorKind = "float-compare-ne"
	ResolvedFloatCompareLT ResolvedOperatorKind = "float-compare-lt"
	ResolvedFloatCompareLE ResolvedOperatorKind = "float-compare-le"
	ResolvedFloatCompareGT ResolvedOperatorKind = "float-compare-gt"
	ResolvedFloatCompareGE ResolvedOperatorKind = "float-compare-ge"
	// Decimal operators (MD-066/MD-067): checked exact arithmetic with
	// nearest-scale selection, rounded division and scale-independent
	// comparison.
	ResolvedDecimalNegateChecked ResolvedOperatorKind = "decimal-negate-checked"
	// ResolvedDecimalUnaryPlus keeps the decimal value, scale and type
	// (operators.md § 15.1) and cannot fail.
	ResolvedDecimalUnaryPlus        ResolvedOperatorKind = "decimal-unary-plus"
	ResolvedDecimalAddChecked       ResolvedOperatorKind = "decimal-add-checked"
	ResolvedDecimalSubtractChecked  ResolvedOperatorKind = "decimal-subtract-checked"
	ResolvedDecimalMultiplyChecked  ResolvedOperatorKind = "decimal-multiply-checked"
	ResolvedDecimalDivideChecked    ResolvedOperatorKind = "decimal-divide-checked"
	ResolvedDecimalRemainderChecked ResolvedOperatorKind = "decimal-remainder-checked"
	ResolvedDecimalCompareEQ        ResolvedOperatorKind = "decimal-compare-eq"
	ResolvedDecimalCompareNE        ResolvedOperatorKind = "decimal-compare-ne"
	ResolvedDecimalCompareLT        ResolvedOperatorKind = "decimal-compare-lt"
	ResolvedDecimalCompareLE        ResolvedOperatorKind = "decimal-compare-le"
	ResolvedDecimalCompareGT        ResolvedOperatorKind = "decimal-compare-gt"
	ResolvedDecimalCompareGE        ResolvedOperatorKind = "decimal-compare-ge"
)

type OperatorFailureBehavior string

const (
	OperatorDoesNotFail       OperatorFailureBehavior = "none"
	OperatorArithmeticFailure OperatorFailureBehavior = "ordinary-arithmetic-failure"
)

type ResolvedOperator struct {
	// Float publishes immutable P20 operator facts; zero for non-float operators.
	Float      ResolvedFloatOperation
	Kind       ResolvedOperatorKind
	LeftType   Type
	RightType  *Type
	ResultType Type
	// OperandType is the common operand type of a mixed-width operator
	// (operators.md § 17(7)–(8)): LeftType and RightType keep the source
	// operand types and the narrower one converts exactly to OperandType
	// before the operation. Nil when both operands already share a type.
	OperandType  *Type
	RuntimeCheck bool
	// ArithmeticProvenSafe records an overflow impossibility proof for this
	// integer operation. Checked representation/source try eligibility are
	// retained; a containing failure set need not invent an impossible failure.
	ArithmeticProvenSafe bool
	FailureBehavior      OperatorFailureBehavior
	// ShiftCountProven marks a shift whose count is a compile-time constant
	// inside 0..<width and which cannot otherwise fail (right shift, unsigned
	// left shift, or signed left shift of a constant whose result fits): it
	// needs no runtime check, is no try failure point and has no panic
	// effect. Semantic IR has only a checked shift operation, so lowering
	// keeps that form and its failure edge is dead.
	ShiftCountProven bool
	// NegatedIntegerConstant is the exact representable value of a signed
	// integer literal negation. An immutable decimal spelling carries the
	// static proof to IR without exposing a mutable big.Int or a runtime check.
	NegatedIntegerConstant string
	// Decimal publishes the immutable MD-066 operator plan of a decimal
	// operator; nil for every other family.
	Decimal *ResolvedDecimalOperation
}

// ResolvedDecimalPreferredScale names the preferred result scale rule of a
// decimal operation (MD-066 § 3(2)).
type ResolvedDecimalPreferredScale string

const (
	DecimalPreferredMaxScale     ResolvedDecimalPreferredScale = "max-operand-scale"
	DecimalPreferredSumScale     ResolvedDecimalPreferredScale = "sum-of-operand-scales"
	DecimalPreferredOperandScale ResolvedDecimalPreferredScale = "operand-scale"
)

// ResolvedDecimalOperation is the immutable operator plan of one decimal
// operation: coefficient width, preferred scale rule, the nearest exact legal
// scale for exact results, nearest-even rounding for an inexact quotient,
// scale-independent comparison, the ArithmeticError variants the operation
// can produce, and the exact folded result of constant operands.
//
// Rules:
//   - rules/foundations/operators.md — "Decimal arithmetic", "Decimal result scale", "Decimal division"
//   - rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 3–7
type ResolvedDecimalOperation struct {
	CoefficientBits int
	PreferredScale  ResolvedDecimalPreferredScale
	// RoundsInexactQuotient marks division: an inexact quotient rounds once
	// with nearest-even at the finest admissible scale and succeeds.
	RoundsInexactQuotient bool
	// TruncatingRemainder marks `%`: q = trunc(a / b), r = a - q*b exactly.
	TruncatingRemainder bool
	// ScaleIndependentComparison marks comparisons of mathematical values.
	ScaleIndependentComparison bool
	// PossibleFailures lists the ArithmeticError variants the operation can
	// produce, most specific by cause (MD-067 § 7(3)).
	PossibleFailures []string
	// Constant is the exact folded result of constant operands, or nil.
	Constant *DecimalValue
	// ConstantFailure is the proven ArithmeticError variant of constant
	// operands that always fail, or "".
	ConstantFailure string
	// FixedScale is the required scale S of a fixed-scale named result type
	// T (MD-049 § 12(3)-(4)): the exact result is placed on S without
	// rounding (division never rounds) or fails with PrecisionExhausted, and
	// T's value contracts are checked after the intrinsic checks.
	FixedScale *int32
	// ContractChecked marks a result type whose value contracts must be
	// checked before the T is published (contracts.md § 12, MD-049 § 12(4)).
	ContractChecked bool
	// IntegerOperand is the operand that is a typed built-in integer widened
	// to the decimal type before the operation (operators.md § 17(9a)):
	// 0 none, 1 left, 2 right. IntegerOperandExact reports that every
	// value of that integer type, under the active plan, is exact in the
	// decimal coefficient at scale 0.
	IntegerOperand      int
	IntegerOperandExact bool
}

type ResolvedConditionFactKind string

const (
	ConditionFactBranchTrue       ResolvedConditionFactKind = "branch-true"
	ConditionFactAssertionSuccess ResolvedConditionFactKind = "assertion-success"
	ConditionFactLogicalRHSTrue   ResolvedConditionFactKind = "logical-rhs-true"
	ConditionFactLogicalRHSFalse  ResolvedConditionFactKind = "logical-rhs-false"
)

// ResolvedConditionFact is the shared compiler-owned truth fact introduced by
// a successful assertion, entry into an if true branch, or the selected true
// edge of &&, or the selected false edge of ||. Consumers use the kind both
// for provenance and for the truth value of the condition.
//
// Rules:
//   - rules/errors/panic.md — § 15.6 "Assertion refinement"
//   - rules/control-flow/flowcontrol_if.md — § 27 "Sema and flow-analysis requirements"
//   - rules/foundations/operators.md — "Short-circuit evaluation"
type ResolvedConditionFact struct {
	Kind      ResolvedConditionFactKind
	Condition ast.Expression
	Source    lexer.Token
}

// ResolvedOptionIfBinding is the compiler-owned decision for the narrow
// `if option is Some(binding)` exception. Consumers must not infer a general
// pattern-binding facility from the source spelling.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests" and §13 "No pattern binding in if"
//   - rules/corrections/applied/if-errorhandling-correction-20260824.md — "Positive Some binding"
type ResolvedOptionIfBinding struct {
	SubjectType   Type
	PayloadType   Type
	BindingName   string
	VariantIndex  uint32
	BindingAction ResolvedMatchBindingAction
}

// ResolvedAvailabilityTest records the exact ownership Place and whether Sema
// can fold its query without runtime ownership state.
//
// Rules:
//   - rules/memory/ownership.md — §21 "is available and is not available"
//   - rules/corrections/applied/correction30-20260828.md — §§1–3
type ResolvedAvailabilityTest struct {
	Place           Place
	Negated         bool
	StaticallyKnown bool
	Value           bool
}

// PanicReason names a canonical, stable panic category without assigning the
// numeric PanicID owned by the separate diagnostics/panic registry.
type PanicReason string

const (
	PanicReasonAssertionFailed PanicReason = "AssertionFailed"
	PanicReasonExplicitPanic   PanicReason = "ExplicitPanic"
)

// ResolvedAssertion is the immutable frontend fact for one valid assertion.
// It preserves static diagnostic metadata and proof state for tooling and
// later compiler stages without reconstructing semantics from the AST.
//
// Rules:
//   - rules/errors/panic.md — § 13(1)–(3) "Panic information and reason IDs"
//   - rules/errors/panic.md — §§ 15.3–15.5 "Meaning", "Messages", "Assertions are always active"
type ResolvedAssertion struct {
	Reason     PanicReason
	ReasonID   diagnostics.PanicReasonID
	Condition  ast.Expression
	Message    string
	HasMessage bool
	File       string
	Line       int
	Column     int
	Function   string
	Proven     bool
	// AlwaysFails is the literal `assert false`: nothing after it is reached.
	AlwaysFails bool
	Refinement  ResolvedConditionFact
}

// ResolvedExplicitPanic is the immutable frontend fact for one canonical
// panic statement. The optional literal remains static diagnostic metadata;
// the stable reason ID and portable PanicInfo provenance are independent of it.
//
// Rules:
//   - rules/errors/panic.md — § 13 "Panic information and reason IDs"
//   - rules/errors/panic.md — § 17 "Explicit panic"
type ResolvedExplicitPanic struct {
	Reason     PanicReason
	ReasonID   diagnostics.PanicReasonID
	Message    string
	HasMessage bool
	File       string
	Line       int
	Column     int
	Function   string
}

type ResolvedTryKind string

const (
	ResolvedTryResultPropagation      ResolvedTryKind = "result-propagation"
	ResolvedTryResultReturnForwarding ResolvedTryKind = "result-return-forwarding"
	ResolvedTryHandledResult          ResolvedTryKind = "handled-result"
	ResolvedTryHandledArithmetic      ResolvedTryKind = "handled-arithmetic"
	ResolvedTryArithmeticPropagation  ResolvedTryKind = "arithmetic-propagation"
	ResolvedTryHandledBounds          ResolvedTryKind = "handled-bounds"
	ResolvedTryBoundsPropagation      ResolvedTryKind = "bounds-propagation"
	ResolvedTryOptionPropagation      ResolvedTryKind = "option-propagation"
	// ResolvedTryHandledOption is a try over Option[T] with local None
	// handlers (rules/errors/errorhandling.md §15, §16).
	ResolvedTryHandledOption ResolvedTryKind = "handled-option"
	// ResolvedTryFailureSetPropagation and ResolvedTryHandledFailureSet
	// protect an expression whose fallible points are recorded in Failures
	// (rules/errors/errorhandling.md §11).
	ResolvedTryFailureSetPropagation ResolvedTryKind = "failure-set-propagation"
	ResolvedTryHandledFailureSet     ResolvedTryKind = "handled-failure-set"
	// ResolvedTryInfallibleLiteral is a directly protected array, empty list
	// or empty set literal with no failure state: try has only its success
	// path and no alternate channel (Sec 0.1.1, MD-137;
	// rules/errors/errorhandling.md §9 Amendment MD-137).
	ResolvedTryInfallibleLiteral ResolvedTryKind = "infallible-literal"
)

// ResolvedTry records the exact success/alternate contract selected by Sema,
// including either a Result error channel or an Option None propagation path.
// Lowering consumers must not reconstruct this decision from source syntax.
type ResolvedTry struct {
	Kind                ResolvedTryKind
	SuccessType         Type
	ErrorType           Type
	EnclosingResultType Type
	EnclosingOptionType Type
	// Failures is the ordered compiler-internal failure set of a failure-set
	// try; it is empty for the dedicated single-source kinds.
	Failures []TryFailurePoint
	// TestBoundary marks a bodyless propagation whose Err reaches the
	// enclosing test invocation instead of a Result return. The test then
	// fails with the unexpected error after ordinary cleanup; the test has no
	// source-visible Result, so EnclosingResultType is empty.
	//
	// Rules:
	//   - rules/errors/errorhandling.md — §41 "Test propagation boundary"
	//   - rules/tooling/testing.md — §10 "Error propagation at a test boundary"
	TestBoundary bool
	// SuccessTransfer is how the success value leaves its carrier: a copy of
	// a trivially copyable payload or a move of an owned one (P17-35). It is
	// empty when the success type's copyability is not resolved.
	SuccessTransfer TransferAction
}

type ResolvedTryAssignmentKind string

const (
	ResolvedTryAssignmentPropagation ResolvedTryAssignmentKind = "propagation"
	ResolvedTryAssignmentHandled     ResolvedTryAssignmentKind = "handled"
)

// ResolvedTryAssignment records whether a fallible assignment propagates or
// uses local handlers and preserves the exact error-channel decision for IR.
type ResolvedTryAssignment struct {
	// Failures preserves the protected RHS checks of a string append (the
	// append materialization's StringError is recorded by ErrorType) and the
	// intrinsic and contract points of a checked conversion assigned into a
	// constrained target, which share its ConversionError channel.
	Failures            []TryFailurePoint
	Callable            CallableID
	Kind                ResolvedTryAssignmentKind
	ErrorType           Type
	EnclosingResultType Type
	HandlerPlan         ResolvedTryPlan
	// TestBoundary marks a propagation to the enclosing test invocation (see
	// ResolvedTry.TestBoundary).
	TestBoundary bool
}

type ResolvedTryHandlerPatternKind string

const (
	TryHandlerErrVariant  ResolvedTryHandlerPatternKind = "err-variant"
	TryHandlerErrCatchAll ResolvedTryHandlerPatternKind = "err-catch-all"
	// TryHandlerOptionNone handles the None absence state of an Option try.
	TryHandlerOptionNone ResolvedTryHandlerPatternKind = "option-none"
)

type ResolvedTryHandlerFlow string

const (
	TryHandlerInvalidFlow   ResolvedTryHandlerFlow = "invalid"
	TryHandlerProducesValue ResolvedTryHandlerFlow = "produces-value"
	TryHandlerReturns       ResolvedTryHandlerFlow = "returns"
	TryHandlerTerminates    ResolvedTryHandlerFlow = "terminates"
)

type ResolvedTryHandler struct {
	PatternKind ResolvedTryHandlerPatternKind
	Variant     string
	BindingName string
	BindingType Type
	// PayloadDiscard implements explicit Err(_) handling from
	// rules/errors/errorhandling.md §17 and correction20.md.
	PayloadDiscard bool
	Flow           ResolvedTryHandlerFlow
	ResultType     Type
	SourceIndex    int
	// Guarded records a `where` condition; a guarded handler never covers its
	// complete pattern (rules/errors/errorhandling.md §19).
	Guarded bool
	// BlockValue records that a handler block produces its recovery value from
	// its final expression (rules/errors/errorhandling.md §21.1).
	BlockValue bool
	// OpenErrorNarrowing records a concrete error variant (Variant holds the
	// qualified Type.Variant) selected from an open `error` channel
	// (rules/errors/errorhandling.md §27.2).
	OpenErrorNarrowing bool
	// BindingCopies records that a named payload binding copies the error
	// payload; otherwise the binding takes ownership of it by move
	// (rules/errors/errorhandling.md §20 "Handler ownership and guards").
	BindingCopies bool
	// ErrorPayload records an MD-029 error-variant payload pattern: Variant
	// names the selected variant and BindingName, when set, binds that
	// variant's payload rather than the whole error. FieldBindings records a
	// shallow field pattern (rules/errors/errorhandling.md § 15.3).
	ErrorPayload  bool
	FieldBindings bool
	// FieldBindingList is the resolved shallow field bindings of an
	// `Err(E.Variant { ... })` handler.
	FieldBindingList []ResolvedMatchFieldBinding
}

// ResolvedTryPlan is the source-ordered local handler decision of one try.
// A non-exhaustive plan is partial: ResidualPropagates records that the
// unmatched failures propagate to EnclosingResultType through normal try
// propagation; for an Option try that field holds the enclosing Option return
// through which an unhandled None propagates.
//
// Rules:
//   - rules/errors/errorhandling.md — §16 "Partial handlers and implicit propagation", §18 "Handler order and reachability"
type ResolvedTryPlan struct {
	SuccessType        Type
	ErrorType          Type
	Exhaustive         bool
	ResidualPropagates bool
	// ResidualTestBoundary marks residual failures that propagate to the
	// enclosing test invocation boundary (errorhandling.md §41) rather than
	// through an enclosing Result return.
	ResidualTestBoundary bool
	EnclosingResultType  Type
	Handlers             []ResolvedTryHandler
	// Failures is the ordered failure set protected by a failure-set try.
	Failures []TryFailurePoint
}

type ResolvedMatchSubjectKind string

const (
	MatchSubjectEnum   ResolvedMatchSubjectKind = "enum"
	MatchSubjectUnion  ResolvedMatchSubjectKind = "union"
	MatchSubjectResult ResolvedMatchSubjectKind = "result"
	MatchSubjectOption ResolvedMatchSubjectKind = "option"
)

type ResolvedMatchPatternKind string

const (
	MatchPatternEnumValue    ResolvedMatchPatternKind = "enum-value"
	MatchPatternUnionVariant ResolvedMatchPatternKind = "union-variant"
	MatchPatternResultOk     ResolvedMatchPatternKind = "result-ok"
	MatchPatternResultErr    ResolvedMatchPatternKind = "result-err"
	MatchPatternOptionSome   ResolvedMatchPatternKind = "option-some"
	MatchPatternOptionNone   ResolvedMatchPatternKind = "option-none"
	MatchPatternCatchAll     ResolvedMatchPatternKind = "catch-all"
	// MatchPatternEmptyState is the compiler-known `empty` initialization
	// state of a possibly-empty union binding; it is not a union variant.
	MatchPatternEmptyState ResolvedMatchPatternKind = "empty-state"
	// MatchPatternResultErrNarrowed selects one concrete error variant from an
	// open Result[T, error] channel (UnionVariantName holds Type.Variant).
	MatchPatternResultErrNarrowed ResolvedMatchPatternKind = "result-err-narrowed"
	// MatchPatternResultErrVariant selects one variant of a closed concrete
	// error channel Result[T, ConcreteError] (UnionVariantName holds
	// Type.Variant); such arms participate in closed exhaustiveness (MD-008).
	MatchPatternResultErrVariant ResolvedMatchPatternKind = "result-err-variant"
)

type ResolvedMatchBindingAction string

const (
	MatchBindingNone          ResolvedMatchBindingAction = "none"
	MatchBindingDiscard       ResolvedMatchBindingAction = "discard"
	MatchBindingCopyTrivial   ResolvedMatchBindingAction = "copy-trivial"
	MatchBindingBorrowShared  ResolvedMatchBindingAction = "borrow-shared"
	MatchBindingBorrowMutable ResolvedMatchBindingAction = "borrow-mutable"
	MatchBindingMove          ResolvedMatchBindingAction = "move"
	MatchBindingConditional   ResolvedMatchBindingAction = "copy-conditional"
)

type ResolvedMatchArmFlow string

const (
	MatchArmProducesValue ResolvedMatchArmFlow = "produces-value"
	MatchArmContinues     ResolvedMatchArmFlow = "continues"
	MatchArmReturns       ResolvedMatchArmFlow = "returns"
	MatchArmTerminates    ResolvedMatchArmFlow = "terminates"
	MatchArmLoopControl   ResolvedMatchArmFlow = "loop-control"
)

type ResolvedMatchArm struct {
	SourceIndex       int
	PatternKind       ResolvedMatchPatternKind
	EnumNumericValue  *big.Int
	EnumCaseName      string
	UnionVariantIndex uint32
	UnionVariantName  string
	BindingName       string
	BindingType       Type
	BindingAction     ResolvedMatchBindingAction
	// FieldBindings are the arm's shallow named-field bindings, in source
	// order (flowcontrol_match.md § 10).
	FieldBindings         []ResolvedMatchFieldBinding
	Guarded               bool
	Flow                  ResolvedMatchArmFlow
	ResultType            Type
	ResidualAlwaysMatches bool
	// ProvenInactive marks a legal variant arm that the proven reachable
	// subset of ResolvedMatchPlan.ProvenActive excludes (MD-042, A2008). The
	// arm keeps its type-checked body and ownership facts.
	ProvenInactive bool
}

// ResolvedMatchPlan is the source-order match decision. EmptyStateReachable
// records that the subject is a union binding that may still be empty, so the
// plan includes the compiler-known empty state alongside declared variants.
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — patterns, exhaustiveness and value arms
//   - rules/declarations/unions.md — §10 "Matching `empty`"
type ResolvedMatchPlan struct {
	SubjectKind         ResolvedMatchSubjectKind
	SubjectType         Type
	ValueContext        bool
	ResultType          Type
	Exhaustive          bool
	EmptyStateReachable bool
	Arms                []ResolvedMatchArm
	// ProvenActiveVariant is the union variant soundly proven active at the
	// match point (MD-042); Exhaustive may then rest on that reachable subset
	// instead of the declared domain (flowcontrol_match.md §§ 5, 25A).
	ProvenActiveVariant string
	// ProvenActive is the provenance of ProvenActiveVariant; nil when no
	// reachable-state proof exists.
	ProvenActive *ResolvedVariantProof
}

// ResolvedVariantProofBasis names how an active union variant was proven.
type ResolvedVariantProofBasis string

const (
	// VariantProofConstruction: the immutable binding was initialized with
	// the variant.
	VariantProofConstruction ResolvedVariantProofBasis = "construction"
	// VariantProofStateTest: a dominating, unmutated `is` test established
	// the variant.
	VariantProofStateTest ResolvedVariantProofBasis = "state-test"
)

// ResolvedVariantProof is the soundly proven reachable subset of a union
// match subject (one active variant) with its source provenance: the
// immutable binding, the proof basis and the token that established it
// (semantic_ir.md § 71(6); md029-md042-md102 correction § 15(2)).
type ResolvedVariantProof struct {
	Binding string
	Variant string
	Basis   ResolvedVariantProofBasis
	Source  lexer.Token
}

type ResolvedEnumCase struct {
	EnumType    Type
	Name        string
	Ordinal     uint32
	Value       *big.Int
	StringValue *string
	Token       lexer.Token
}

type ResolvedEnumConversionKind string

const (
	ResolvedIntegerToEnum ResolvedEnumConversionKind = "integer-to-enum"
	ResolvedEnumToInteger ResolvedEnumConversionKind = "enum-to-integer"
	// A string-backed enum converts from and to its string values
	// (rules/declarations/enums.md §§ 12.5-12.6).
	ResolvedStringToEnum ResolvedEnumConversionKind = "string-to-enum"
	ResolvedEnumToString ResolvedEnumConversionKind = "enum-to-string"
)

// ResolvedEnumConversion retains the analyzed direction, fallibility and proof.
// Type fields are detached conversion-relevant identity/domain projections;
// declaration bodies remain owned by their separate Sema plans.
// Rules: rules/compiler/semantic_ir.md — §124; rules/types/types.md — Exact integer conversion proof.
type ResolvedEnumConversion struct {
	Kind     ResolvedEnumConversionKind
	EnumType Type
	// IntegerType is the other side: the integer type, or the string type of
	// a string-backed enum's conversion.
	IntegerType Type
	Fallible    bool
	// Proof is the exactness contract of an infallible enum-to-integer
	// conversion (MD-104): closed enums by their declared value classes,
	// open bit[N] enums by 0..2^N-1, for the selected plan.
	Proof IntegerConversionProof
	// ProvenStrings lists every value a runtime string can have when the path
	// proves them all declared by the string-backed enum (enums.md § 12.6).
	ProvenStrings []string
}

// ResolvedArrayLiteralEntryKind identifies one source entry in the compact
// fixed-array construction plan required by SEC-MLIR Package 14 sections 14-15.
// A spread remains one entry regardless of its conceptual element count.
type ResolvedArrayLiteralEntryKind string

const (
	ArrayLiteralElement ResolvedArrayLiteralEntryKind = "element"
	ArrayLiteralSpread  ResolvedArrayLiteralEntryKind = "spread"
	// ArrayLiteralRange is a `lower..upper` or `lower..<upper` segment that
	// contributes every value between compile-time bounds
	// (rules/collections/collections.md § 5.6a).
	ArrayLiteralRange ResolvedArrayLiteralEntryKind = "range"
)

// ResolvedArrayTransferAction records the ownership decision already made by
// Sema. SEC-MLIR Package 14 sections 14 and 21 require later IR consumers to
// consume this fact rather than reconstruct transfer behavior from syntax.
type ResolvedArrayTransferAction string

const (
	ArrayTransferConstructDirect ResolvedArrayTransferAction = "construct-direct"
	ArrayTransferCopyTrivial     ResolvedArrayTransferAction = "copy-trivial"
	ArrayTransferMove            ResolvedArrayTransferAction = "move"
	ArrayTransferBorrowShared    ResolvedArrayTransferAction = "borrow-shared"
	ArrayTransferBorrowMutable   ResolvedArrayTransferAction = "borrow-mutable"
)

// ResolvedArrayLiteralEntry is one source-ordered fixed-array literal entry.
// Per SEC-MLIR Package 14 sections 15 and 20-23, it deliberately stores no
// AST expression: source syntax remains in the keyed ast.ArrayLiteral, while
// this fact retains only the semantic decision and exact contribution length.
type ResolvedArrayLiteralEntry struct {
	SourceIndex int
	Kind        ResolvedArrayLiteralEntryKind
	Type        Type
	Length      *big.Int
	Action      ResolvedArrayTransferAction
	// RangeLower and RangeUpper are the inclusive compile-time bounds of a
	// range segment; an empty exclusive segment has Length zero.
	RangeLower *big.Int
	RangeUpper *big.Int
}

// ResolvedArrayLiteralPlan is the compiler-owned compact fixed-array literal
// plan from SEC-MLIR Package 14 sections 14-16. Length and entry lengths are
// arbitrary-precision facts; the plan has one entry per source element/spread,
// never one entry per expanded array element.
type ResolvedArrayLiteralPlan struct {
	ElementType Type
	Length      *big.Int
	Entries     []ResolvedArrayLiteralEntry
}

// ArrayIndexCheckKind records whether a fixed-array projection needs the
// runtime predicate required by SEC-MLIR Package 14 sections 31-36.
type ArrayIndexCheckKind string

const (
	ArrayIndexProvenSafe   ArrayIndexCheckKind = "proven-safe"
	ArrayIndexRuntimeCheck ArrayIndexCheckKind = "runtime-check"
)

// ArrayIndexUseKind preserves the source use selected before Semantic IR
// chooses extraction, replacement, or a later-package borrow operation.
type ArrayIndexUseKind string

const (
	ArrayIndexRead      ArrayIndexUseKind = "read"
	ArrayIndexWrite     ArrayIndexUseKind = "write"
	ArrayIndexBorrow    ArrayIndexUseKind = "borrow"
	ArrayIndexMutBorrow ArrayIndexUseKind = "mut-borrow"
)

// ArrayIndexProofKind is compiler provenance for a proven-safe projection,
// as defined by SEC-MLIR Package 14 section 32.
type ArrayIndexProofKind string

const (
	ArrayIndexProofConstant  ArrayIndexProofKind = "constant"
	ArrayIndexProofRange     ArrayIndexProofKind = "range"
	ArrayIndexProofBranch    ArrayIndexProofKind = "branch"
	ArrayIndexProofAssertion ArrayIndexProofKind = "assertion"
	ArrayIndexProofContract  ArrayIndexProofKind = "contract"
	ArrayIndexProofOther     ArrayIndexProofKind = "analysis"
)

// ArrayIndexFailureMode distinguishes ordinary terminating bounds failure
// from the typed fallible path introduced later in Package 14 sections 48-53.
type ArrayIndexFailureMode string

const (
	ArrayIndexFailureNone     ArrayIndexFailureMode = "none"
	ArrayIndexFailureOrdinary ArrayIndexFailureMode = "ordinary"
	ArrayIndexFailureFallible ArrayIndexFailureMode = "fallible"
)

// ResolvedArrayIndexPlan is the immutable Sema authority required by
// SEC-MLIR Package 14 sections 31-36. Exact values are never narrowed to a
// host integer, and downstream builders must not reconstruct this decision.
type ResolvedArrayIndexPlan struct {
	ArrayType     Type
	ArrayLength   *big.Int
	ElementType   Type
	IndexType     Type
	IndexSigned   bool
	ConstantIndex *big.Int
	CheckKind     ArrayIndexCheckKind
	ProofKind     ArrayIndexProofKind
	UseKind       ArrayIndexUseKind
	Action        ResolvedArrayTransferAction
	FailureMode   ArrayIndexFailureMode
	ErrorType     Type
}

// ResolvedListIndexPlan is the frontend-only authority for list[T] indexing.
// List length is runtime state, so every accepted access retains a runtime
// bounds check even when the source index itself is constant. It is separate
// from ResolvedArrayIndexPlan to prevent accidental array lowering.
//
// Rules:
//   - rules/collections/collections.md — §8 "Indexing"
type ResolvedListIndexPlan struct {
	ListType      Type
	ElementType   Type
	IndexType     Type
	IndexSigned   bool
	ConstantIndex *big.Int
	CheckKind     ArrayIndexCheckKind
	UseKind       ArrayIndexUseKind
	Action        ResolvedArrayTransferAction
	FailureMode   ArrayIndexFailureMode
	ErrorType     Type
}

// ResolvedStructEntryKind and the adjacent struct plan types implement the
// read-only facts from rules/mlir/semantic-ir/sec_semantic_ir_struct_v1.md
// sections 7-15.
type ResolvedStructEntryKind string

const (
	StructEntryExplicit ResolvedStructEntryKind = "explicit"
	StructEntrySpread   ResolvedStructEntryKind = "spread"
)

type ResolvedStructFieldSourceKind string

const (
	StructFieldSourceExplicit ResolvedStructFieldSourceKind = "explicit"
	StructFieldSourceSpread   ResolvedStructFieldSourceKind = "spread"
	StructFieldSourceDefault  ResolvedStructFieldSourceKind = "default"
)

// ResolvedStructFieldAction uses the current P13 plus P17 action vocabulary.
// Later lowering must consume this fact and may reject actions outside the
// package subset it implements; it must not reconstruct ownership from syntax.
type ResolvedStructFieldAction string

const (
	StructFieldConstructDirect ResolvedStructFieldAction = "construct-direct"
	StructFieldCopyTrivial     ResolvedStructFieldAction = "copy-trivial"
	StructFieldMove            ResolvedStructFieldAction = "move"
	StructFieldBorrowShared    ResolvedStructFieldAction = "borrow-shared"
	StructFieldBorrowMutable   ResolvedStructFieldAction = "borrow-mutable"
)

type ResolvedStructEntry struct {
	SourceIndex int
	Kind        ResolvedStructEntryKind
	FieldName   string
	FieldID     uint32
	Expression  ast.Expression
	Type        Type
}

type ResolvedStructFinalField struct {
	FieldID          uint32
	FieldName        string
	FieldType        Type
	SourceKind       ResolvedStructFieldSourceKind
	SourceEntryIndex int
	SpreadFieldID    uint32
	Action           ResolvedStructFieldAction
	Default          DefaultResolution
	// DefaultExpression is the analyzed default of an omitted field whose
	// default contains a builtin Arena: each Arena {} in it has its own fresh
	// domain and creation plan (MD-136, arena.md § 131(15)); nil otherwise.
	DefaultExpression ast.Expression
}

type ResolvedStructLiteralPlan struct {
	StructType       Type
	Entries          []ResolvedStructEntry
	FinalFields      []ResolvedStructFinalField
	FullyInitialized bool
}

type ResolvedMemberKind string

const (
	MemberStoredField ResolvedMemberKind = "stored-field"
	MemberProperty    ResolvedMemberKind = "property"
	MemberOther       ResolvedMemberKind = "other"
)

type ResolvedStructMemberPlan struct {
	Kind       ResolvedMemberKind
	OwnerType  Type
	MemberType Type
	FieldID    uint32
	FieldName  string
	Tags       []StructTag
	Action     ResolvedStructFieldAction
}

// ResolvedPropertyAccessKind preserves the language-visible property operation
// selected by Sema. Later stages must not infer this distinction from field-like
// source spelling.
//
// Rules:
//   - rules/declarations/properties.md — §§4–7 and §15
//   - rules/corrections/applied/semantic-ir-properties-correction-20260813.md
type ResolvedPropertyAccessKind string

const (
	PropertyRead           ResolvedPropertyAccessKind = "read"
	PropertyWrite          ResolvedPropertyAccessKind = "write"
	PropertyFallibleWrite  ResolvedPropertyAccessKind = "fallible-write"
	PropertyCompoundUpdate ResolvedPropertyAccessKind = "compound-update"
)

// ResolvedPropertyAccess is the immutable frontend plan for one successfully
// validated property use. Fallible remains explicit for compound updates,
// whose Kind describes their required getter-plus-setter execution shape.
type ResolvedPropertyAccess struct {
	Kind         ResolvedPropertyAccessKind
	OwnerType    Type
	PropertyType Type
	Name         string
	Static       bool
	Fallible     bool
	Operator     string
}

// ResolvedStructFieldMetadata exposes the open, ordered field metadata required
// by rules/declarations/struct.md section 4 and the P13 Semantic IR amendment,
// rules/mlir/semantic-ir/sec_semantic_ir_struct_v1.md sections 1-2.
type ResolvedStructFieldMetadata struct {
	// ForeignUnion marks a member of a C union (rules/platform/ffi.md § 18).
	ForeignUnion  bool
	OwnerTypeName string
	FieldID       uint32
	Field         StructField
}

// ResolvedTypeOf returns only facts recorded by the completed analysis. It
// never invokes inference and does not mutate Analyzer state.
func (a *Analyzer) ResolvedTypeOf(expr ast.Expression) (Type, bool) {
	if a == nil || expr == nil {
		return Type{}, false
	}
	typ, ok := a.expressionTypes[expr]
	return typ, ok && typ.Kind != InvalidType
}

// ResolvedForIterationOf returns the immutable compiler-owned iteration plan
// selected for stmt. Built-in collection loops currently retain their existing
// lowering paths; protocol-based loops always publish this fact.
func (a *Analyzer) ResolvedForIterationOf(stmt *ast.ForStatement) (ResolvedForIteration, bool) {
	if a == nil || stmt == nil {
		return ResolvedForIteration{}, false
	}
	resolved, ok := a.resolvedForIterations[stmt]
	return resolved, ok
}

// CallableCapabilityFactOf returns the normalized capability contract for a
// resolved FunctionType, including legacy shared-capability zero values.
func CallableCapabilityFactOf(typ Type) (CallableCapabilityFact, bool) {
	if typ.Kind != FunctionType {
		return CallableCapabilityFact{}, false
	}
	switch normalizedCallableCapability(typ.FunctionCapability) {
	case CallableMutable:
		return CallableCapabilityFact{
			Capability:            CallableMutable,
			Spelling:              "mut fn",
			InvocationRequirement: "mutable/exclusive callable access",
			CopyRestriction:       callableCopyRestriction(typ),
		}, true
	case CallableConsuming:
		return CallableCapabilityFact{
			Capability:            CallableConsuming,
			Spelling:              "-> fn",
			InvocationRequirement: "owned callable access",
			ConsumesCallable:      true,
			CopyRestriction:       callableCopyRestriction(typ),
		}, true
	default:
		return CallableCapabilityFact{
			Capability:            CallableShared,
			Spelling:              "fn",
			InvocationRequirement: "shared reusable callable access",
			CopyRestriction:       callableCopyRestriction(typ),
		}, true
	}
}

// ResolvedCallableCapabilityOf reads an immutable expression type fact from a
// completed analysis and exposes its callable capability to compiler clients.
func (a *Analyzer) ResolvedCallableCapabilityOf(expr ast.Expression) (CallableCapabilityFact, bool) {
	typ, ok := a.ResolvedTypeOf(expr)
	if !ok {
		return CallableCapabilityFact{}, false
	}
	return CallableCapabilityFactOf(typ)
}

// ResolvedStructLiteralPlanOf returns the immutable construction decision
// recorded during Sema according to the current struct/spread/default rules.
func (a *Analyzer) ResolvedStructLiteralPlanOf(expr *ast.StructLiteral) (ResolvedStructLiteralPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedStructLiteralPlan{}, false
	}
	plan, ok := a.resolvedStructLiteralPlans[expr]
	if !ok {
		return ResolvedStructLiteralPlan{}, false
	}
	plan.Entries = append([]ResolvedStructEntry(nil), plan.Entries...)
	plan.FinalFields = append([]ResolvedStructFinalField(nil), plan.FinalFields...)
	return plan, true
}

// ResolvedInterpolationPlanOf returns an immutable copy of the formatting
// contracts selected for a successfully validated interpolated literal.
//
// Rules:
//   - rules/foundations/operators.md — "Interpolation and formatting"
//   - rules/compiler/compiler_known_members.md — "ToString()"
func (a *Analyzer) ResolvedInterpolationPlanOf(expr *ast.InterpolatedStringLiteral) (ResolvedInterpolationPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedInterpolationPlan{}, false
	}
	plan, ok := a.resolvedInterpolationPlans[expr]
	if !ok {
		return ResolvedInterpolationPlan{}, false
	}
	plan.Holes = append([]ResolvedInterpolationHole(nil), plan.Holes...)
	for index := range plan.Holes {
		if plan.Holes[index].UserFunction != nil {
			function := *plan.Holes[index].UserFunction
			plan.Holes[index].UserFunction = &function
		}
	}
	return plan, true
}

// StringConcatPlanOf returns an immutable copy of the maximal concat plan
// rooted at expr. Nested compatible concat/interpolation nodes are consumed by
// their outer plan; bindings remain independent plan boundaries.
//
// Rules:
//   - rules/foundations/operators.md — "Maximal concatenation plan"
//   - rules/foundations/operators.md — "Interpolation and formatting"
func (a *Analyzer) StringConcatPlanOf(expr ast.Expression) (StringConcatPlan, bool) {
	if a == nil || expr == nil {
		return StringConcatPlan{}, false
	}
	plan, ok := a.stringConcatPlans[expr]
	if !ok {
		return StringConcatPlan{}, false
	}
	plan.Segments = append([]StringConcatSegment(nil), plan.Segments...)
	for index := range plan.Segments {
		if plan.Segments[index].UserFunction != nil {
			function := *plan.Segments[index].UserFunction
			plan.Segments[index].UserFunction = &function
		}
	}
	return plan, true
}

// ResolvedArrayLiteralPlanOf returns the immutable compact construction fact
// recorded during Sema. SEC-MLIR Package 14 section 17 requires this query to
// perform no inference or expansion and to expose no mutable plan storage.
func (a *Analyzer) ResolvedArrayLiteralPlanOf(expr *ast.ArrayLiteral) (ResolvedArrayLiteralPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedArrayLiteralPlan{}, false
	}
	plan, ok := a.resolvedArrayLiteralPlans[expr]
	if !ok {
		return ResolvedArrayLiteralPlan{}, false
	}
	return cloneResolvedArrayLiteralPlan(plan), true
}

// recordResolvedArrayLiteralPlan retains an immutable Sema-owned copy of a
// Package 14 sections 14-16 literal-plan fact. Literal analysis will populate
// this map in the P14-20 migration; cloning here already prevents a caller's
// temporary big.Int values or entry slice from becoming mutable analyzer state.
func (a *Analyzer) recordResolvedArrayLiteralPlan(expr *ast.ArrayLiteral, plan ResolvedArrayLiteralPlan) {
	if a == nil || expr == nil {
		return
	}
	if a.resolvedArrayLiteralPlans == nil {
		a.resolvedArrayLiteralPlans = map[*ast.ArrayLiteral]ResolvedArrayLiteralPlan{}
	}
	a.resolvedArrayLiteralPlans[expr] = cloneResolvedArrayLiteralPlan(plan)
}

// cloneResolvedArrayLiteralPlan preserves the exact-length immutability
// boundary required by SEC-MLIR Package 14 sections 15-17. Type values are
// already resolved immutable Sema facts; mutable big.Int and slice storage is
// copied at the plan boundary.
func cloneResolvedArrayLiteralPlan(plan ResolvedArrayLiteralPlan) ResolvedArrayLiteralPlan {
	if plan.Length != nil {
		plan.Length = new(big.Int).Set(plan.Length)
	}
	plan.Entries = append([]ResolvedArrayLiteralEntry(nil), plan.Entries...)
	for index := range plan.Entries {
		if plan.Entries[index].Length != nil {
			plan.Entries[index].Length = new(big.Int).Set(plan.Entries[index].Length)
		}
	}
	return plan
}

// ResolvedArrayIndexPlanOf returns a defensive snapshot and performs no
// inference. This is the read-only query mandated by Package 14 section 34.
func (a *Analyzer) ResolvedArrayIndexPlanOf(expr *ast.IndexExpression) (ResolvedArrayIndexPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedArrayIndexPlan{}, false
	}
	plan, ok := a.resolvedArrayIndexPlans[expr]
	if !ok {
		return ResolvedArrayIndexPlan{}, false
	}
	return cloneResolvedArrayIndexPlan(plan), true
}

// ResolvedListIndexPlanOf returns a defensive snapshot of a list indexing
// decision and never performs semantic inference.
//
// Rules:
//   - rules/collections/collections.md — §8 "Indexing"
func (a *Analyzer) ResolvedListIndexPlanOf(expr *ast.IndexExpression) (ResolvedListIndexPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedListIndexPlan{}, false
	}
	plan, ok := a.resolvedListIndexPlans[expr]
	if !ok {
		return ResolvedListIndexPlan{}, false
	}
	return cloneResolvedListIndexPlan(plan), true
}

// recordResolvedListIndexPlan retains an analyzer-owned copy of the resolved
// list indexing decision.
//
// Rules:
//   - rules/collections/collections.md — §8 "Indexing"
func (a *Analyzer) recordResolvedListIndexPlan(expr *ast.IndexExpression, plan ResolvedListIndexPlan) {
	if a == nil || expr == nil {
		return
	}
	if a.resolvedListIndexPlans == nil {
		a.resolvedListIndexPlans = map[*ast.IndexExpression]ResolvedListIndexPlan{}
	}
	a.resolvedListIndexPlans[expr] = cloneResolvedListIndexPlan(plan)
}

// cloneResolvedListIndexPlan prevents read-only fact queries from exposing the
// analyzer-owned arbitrary-precision constant index.
//
// Rules:
//   - rules/collections/collections.md — §8 "Indexing"
func cloneResolvedListIndexPlan(plan ResolvedListIndexPlan) ResolvedListIndexPlan {
	if plan.ConstantIndex != nil {
		plan.ConstantIndex = new(big.Int).Set(plan.ConstantIndex)
	}
	return plan
}

// recordResolvedArrayIndexPlan retains an analyzer-owned copy of the exact
// Package 14 sections 31-36 index decision.
func (a *Analyzer) recordResolvedArrayIndexPlan(expr *ast.IndexExpression, plan ResolvedArrayIndexPlan) {
	if a == nil || expr == nil {
		return
	}
	if a.resolvedArrayIndexPlans == nil {
		a.resolvedArrayIndexPlans = map[*ast.IndexExpression]ResolvedArrayIndexPlan{}
	}
	a.resolvedArrayIndexPlans[expr] = cloneResolvedArrayIndexPlan(plan)
}

func cloneResolvedArrayIndexPlan(plan ResolvedArrayIndexPlan) ResolvedArrayIndexPlan {
	if plan.ArrayLength != nil {
		plan.ArrayLength = new(big.Int).Set(plan.ArrayLength)
	}
	if plan.ConstantIndex != nil {
		plan.ConstantIndex = new(big.Int).Set(plan.ConstantIndex)
	}
	return plan
}

// ResolvedStructMemberOf distinguishes stored fields from properties using
// compiler-owned facts. It never resolves a member again from its spelling.
func (a *Analyzer) ResolvedStructMemberOf(expr *ast.MemberExpression) (ResolvedStructMemberPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedStructMemberPlan{}, false
	}
	plan, ok := a.resolvedStructMemberPlans[expr]
	plan.Tags = cloneStructTags(plan.Tags)
	return plan, ok
}

// ResolvedPropertyAccessOf returns the Sema-owned operation selected for a
// property expression or assignment target without repeating property lookup.
//
// Rules:
//   - rules/declarations/properties.md — §15 "Lowering"
//   - rules/corrections/applied/semantic-ir-properties-correction-20260813.md
func (a *Analyzer) ResolvedPropertyAccessOf(expr ast.Expression) (ResolvedPropertyAccess, bool) {
	if a == nil || expr == nil {
		return ResolvedPropertyAccess{}, false
	}
	access, ok := a.resolvedPropertyAccesses[expr]
	return access, ok
}

// ResolvedStructFieldAt returns an immutable snapshot for tooling and other
// metadata consumers. It follows rules/tooling/lsp.md's one-semantic-source
// requirement instead of making clients reconstruct tags from source text.
func (a *Analyzer) ResolvedStructFieldAt(definition lexer.Token) (ResolvedStructFieldMetadata, bool) {
	if a == nil {
		return ResolvedStructFieldMetadata{}, false
	}
	wanted := sourceTokenLocation(definition)
	for _, owner := range a.types {
		for fieldID, field := range owner.Fields {
			if sourceTokenLocation(field.Token) != wanted {
				continue
			}
			field.Tags = cloneStructTags(field.Tags)
			return ResolvedStructFieldMetadata{OwnerTypeName: typeDisplayName(owner), FieldID: uint32(fieldID), Field: field, ForeignUnion: owner.ForeignUnion}, true
		}
	}
	return ResolvedStructFieldMetadata{}, false
}

// cloneStructTags preserves the source order and raw values defined by
// rules/declarations/struct.md section 4 while isolating consumer mutations.
func cloneStructTags(tags []StructTag) []StructTag {
	return append([]StructTag(nil), tags...)
}

// ResolvedFunctionForDeclaration returns the already registered declaration.
func (a *Analyzer) ResolvedFunctionForDeclaration(decl *ast.FunctionDeclaration) (Function, bool) {
	if a == nil || decl == nil || decl.Name == nil {
		return Function{}, false
	}
	return a.lookupFunctionByToken(decl.Name.Value, decl.Name.Token)
}

// ResolvedMethodForDeclaration returns the resolved signature of a method
// declared in an impl block of target, registered under its qualified
// `Target.Name` identity (impl.md § 11).
func (a *Analyzer) ResolvedMethodForDeclaration(target string, decl *ast.FunctionDeclaration) (Function, bool) {
	if a == nil || decl == nil || decl.Name == nil || target == "" {
		return Function{}, false
	}
	return a.lookupFunctionByToken(target+"."+decl.Name.Value, decl.Name.Token)
}

// ResolvedTestingOperationOf returns the compiler-known test operation selected
// for a validated call without re-resolving its source spelling.
//
// Rules:
//   - rules/tooling/testing.md — §11 "Compiler-known testing namespace"
func (a *Analyzer) ResolvedTestingOperationOf(call *ast.CallExpression) (ResolvedTestingOperation, bool) {
	if a == nil || call == nil {
		return ResolvedTestingOperation{}, false
	}
	operation, ok := a.resolvedTestingOperations[call]
	return operation, ok
}

// ResolvedTestMetadataOf returns the stable identity and source metadata for a
// valid top-level test retained by the latest analysis.
//
// Rules:
//   - rules/tooling/testing.md — § 6 "Test identity"
//   - rules/tooling/testing.md — § 33.1 "Explicit semantic identity"
func (a *Analyzer) ResolvedTestMetadataOf(declaration *ast.TestDeclaration) (ResolvedTestMetadata, bool) {
	if a == nil || declaration == nil {
		return ResolvedTestMetadata{}, false
	}
	metadata, ok := a.resolvedTestMetadata[declaration]
	return cloneResolvedTestMetadata(metadata), ok
}

// ResolvedTests returns valid top-level tests in source order for test-plan and
// tooling consumers, without exposing mutable identity path storage.
//
// Rules:
//   - rules/tooling/testing.md — § 6 "Test identity"
//   - rules/tooling/testing.md — § 39.4 "Runnable test metadata"
func (a *Analyzer) ResolvedTests() []ResolvedTestMetadata {
	if a == nil {
		return nil
	}
	resolved := make([]ResolvedTestMetadata, len(a.resolvedTests))
	for index, metadata := range a.resolvedTests {
		resolved[index] = cloneResolvedTestMetadata(metadata)
	}
	return resolved
}

// cloneResolvedTestMetadata preserves structured identity immutability at the
// compiler-consumer boundary.
//
// Rules:
//   - rules/tooling/testing.md — § 6.4 "Hierarchical identity"
func cloneResolvedTestMetadata(metadata ResolvedTestMetadata) ResolvedTestMetadata {
	metadata.Identity.Path = append([]string(nil), metadata.Identity.Path...)
	return metadata
}

// ResolvedBindingOf returns the declaration identity selected by Sema for an
// identifier occurrence.
func (a *Analyzer) ResolvedBindingOf(identifier *ast.Identifier) (ResolvedBinding, bool) {
	if a == nil || identifier == nil {
		return ResolvedBinding{}, false
	}
	return a.ResolvedBindingAt(identifier.Token.File, identifier.Token.Line, identifier.Token.Column)
}

// ResolvedBindingAt returns the local or parameter binding selected for one
// source position without invoking inference or mutating analyzer state.
func (a *Analyzer) ResolvedBindingAt(file string, line int, column int) (ResolvedBinding, bool) {
	if a == nil {
		return ResolvedBinding{}, false
	}
	use := sourceTokenKey{File: file, Line: line, Column: column}
	definitions := a.definitionTokens[use]
	if len(definitions) != 1 {
		return ResolvedBinding{}, false
	}
	declaration := definitions[0]
	key := sourceTokenLocation(declaration)
	id, ok := a.bindingIDs[key]
	if !ok {
		return ResolvedBinding{}, false
	}
	fact := a.bindingFacts[key]
	fact.ID = id
	return fact, true
}

// ResolvedBindingDeclaredAt returns the local or parameter binding whose
// declaring name token starts at one source position, so tooling can present
// a declaration without resolving its name through a module-wide table.
func (a *Analyzer) ResolvedBindingDeclaredAt(file string, line int, column int) (ResolvedBinding, bool) {
	if a == nil {
		return ResolvedBinding{}, false
	}
	key := sourceTokenKey{File: file, Line: line, Column: column}
	id, ok := a.bindingIDs[key]
	if !ok {
		return ResolvedBinding{}, false
	}
	fact := a.bindingFacts[key]
	fact.ID = id
	return fact, true
}

// ResolvedBindingDeclaration is one local or parameter binding together with
// the source position of its declaring name token.
type ResolvedBindingDeclaration struct {
	Binding ResolvedBinding
	File    string
	Line    int
	Column  int
}

// ResolvedBindingDeclarations returns every local and parameter binding of
// the analyzed program in source order (file, line, column). Unlike Symbols,
// which keeps one entry per name, same-named bindings of different functions
// and files remain distinct, so tooling can select the binding declared at
// or visible from a position.
func (a *Analyzer) ResolvedBindingDeclarations() []ResolvedBindingDeclaration {
	if a == nil {
		return nil
	}
	declarations := make([]ResolvedBindingDeclaration, 0, len(a.bindingFacts))
	for key, fact := range a.bindingFacts {
		fact.ID = a.bindingIDs[key]
		declarations = append(declarations, ResolvedBindingDeclaration{Binding: fact, File: key.File, Line: key.Line, Column: key.Column})
	}
	sort.Slice(declarations, func(i, j int) bool {
		left, right := declarations[i], declarations[j]
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		return left.Column < right.Column
	})
	return declarations
}

// ResolvedOptionIfBindingOf returns the immutable Sema plan for one valid
// positive Option presence-binding if statement.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests"
func (a *Analyzer) ResolvedOptionIfBindingOf(stmt *ast.IfStatement) (ResolvedOptionIfBinding, bool) {
	if a == nil || stmt == nil {
		return ResolvedOptionIfBinding{}, false
	}
	fact, ok := a.resolvedOptionIfBindings[stmt]
	return fact, ok
}

// ResolvedAvailabilityTestOf returns Sema's immutable ownership-state query
// decision without reconstructing Place identity from source syntax.
//
// Rules:
//   - rules/memory/ownership.md — §§20–21 control-flow availability and tests
func (a *Analyzer) ResolvedAvailabilityTestOf(expr *ast.AvailabilityExpression) (ResolvedAvailabilityTest, bool) {
	if a == nil || expr == nil {
		return ResolvedAvailabilityTest{}, false
	}
	fact, ok := a.resolvedAvailabilityTests[expr]
	fact.Place.Projections = clonePlaceProjections(fact.Place.Projections)
	fact.Place.AlternativeOrigins = clonePlaces(fact.Place.AlternativeOrigins)
	return fact, ok
}

// ResolvedConstructionOf returns the exact initializer selection recorded for
// a successfully analyzed new expression. Tooling and lowering consume this
// fact instead of reconstructing lifecycle overload resolution from syntax.
func (a *Analyzer) ResolvedConstructionOf(expr *ast.NewExpression) (ResolvedConstruction, bool) {
	if a == nil || expr == nil {
		return ResolvedConstruction{}, false
	}
	resolved, ok := a.resolvedConstructions[expr]
	if !ok {
		return ResolvedConstruction{}, false
	}
	resolved.Initializer.GenericParameters = append([]string(nil), resolved.Initializer.GenericParameters...)
	resolved.Initializer.Parameters = append([]FunctionParameter(nil), resolved.Initializer.Parameters...)
	if resolved.ErrorType != nil {
		errorType := *resolved.ErrorType
		resolved.ErrorType = &errorType
	}
	return resolved, true
}

// ResolvedOperatorOf returns operator metadata recorded by successful Sema.
// It performs no inference or resolution and never mutates Analyzer state.
func (a *Analyzer) ResolvedOperatorOf(expr ast.Expression) (ResolvedOperator, bool) {
	if a == nil || expr == nil {
		return ResolvedOperator{}, false
	}
	resolved, ok := a.resolvedOperators[expr]
	if !ok {
		return ResolvedOperator{}, false
	}
	if resolved.RightType != nil {
		right := *resolved.RightType
		resolved.RightType = &right
	}
	if resolved.OperandType != nil {
		operand := *resolved.OperandType
		resolved.OperandType = &operand
	}
	return resolved, true
}

// ResolvedAssertionOf returns the compiler-owned assertion reason, static
// message, source provenance, and current proof state. Unknown or invalid AST
// nodes do not acquire facts as a side effect of querying.
//
// Rules:
//   - rules/errors/panic.md — § 13(1)–(3) "Panic information and reason IDs"
//   - rules/errors/panic.md — §§ 15.3–15.5 "Meaning", "Messages", "Assertions are always active"
func (a *Analyzer) ResolvedAssertionOf(stmt *ast.AssertStatement) (ResolvedAssertion, bool) {
	if a == nil || stmt == nil {
		return ResolvedAssertion{}, false
	}
	fact, ok := a.resolvedAssertions[stmt]
	return fact, ok
}

// ResolvedExplicitPanicOf returns the compiler-owned reason, optional static
// message, and source provenance for a valid explicit panic statement. Querying
// unknown syntax performs no inference and does not mutate analyzer state.
//
// Rules:
//   - rules/errors/panic.md — § 13 "Panic information and reason IDs"
//   - rules/errors/panic.md — § 17 "Explicit panic"
func (a *Analyzer) ResolvedExplicitPanicOf(stmt *ast.PanicStatement) (ResolvedExplicitPanic, bool) {
	if a == nil || stmt == nil {
		return ResolvedExplicitPanic{}, false
	}
	fact, ok := a.resolvedExplicitPanics[stmt]
	return fact, ok
}

// ResolvedConditionFactOf returns the canonical refinement provenance recorded
// for an assertion condition or if true-branch condition without re-analysis.
//
// Rules:
//   - rules/errors/panic.md — § 15.6 "Assertion refinement"
//   - rules/control-flow/flowcontrol_if.md — § 27 "Sema and flow-analysis requirements"
func (a *Analyzer) ResolvedConditionFactOf(condition ast.Expression) (ResolvedConditionFact, bool) {
	if a == nil || condition == nil {
		return ResolvedConditionFact{}, false
	}
	fact, ok := a.resolvedConditionFacts[condition]
	return fact, ok
}

// ResolvedTryOf returns the completed Sema decision for a try expression.
func (a *Analyzer) ResolvedTryOf(expr *ast.TryExpression) (ResolvedTry, bool) {
	if a == nil || expr == nil {
		return ResolvedTry{}, false
	}
	resolved, ok := a.resolvedTries[expr]
	if ok {
		resolved.SuccessTransfer, _ = transferActionOf(resolved.SuccessType)
		resolved.SuccessType.ReferenceOriginAlternatives = append([]ReferenceOriginAlternative(nil), resolved.SuccessType.ReferenceOriginAlternatives...)
	}
	return resolved, ok
}

// ResolvedTryPlanOf returns the immutable handler plan recorded by successful
// Sema. It performs no pattern resolution, exhaustiveness checking or inference.
func (a *Analyzer) ResolvedTryPlanOf(expr *ast.TryExpression) (ResolvedTryPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedTryPlan{}, false
	}
	plan, ok := a.resolvedTryPlans[expr]
	if !ok {
		return ResolvedTryPlan{}, false
	}
	plan.SuccessType.ReferenceOriginAlternatives = append([]ReferenceOriginAlternative(nil), plan.SuccessType.ReferenceOriginAlternatives...)
	plan.Handlers = append([]ResolvedTryHandler(nil), plan.Handlers...)
	return plan, true
}

// ResolvedTryAssignmentOf returns the compiler-owned control-flow decision for
// a successfully analyzed fallible assignment.
//
// Rules:
//   - rules/errors/errorhandling.md — §23 "Fallible assignment"
func (a *Analyzer) ResolvedTryAssignmentOf(stmt *ast.TryAssignmentStatement) (ResolvedTryAssignment, bool) {
	if a == nil || stmt == nil {
		return ResolvedTryAssignment{}, false
	}
	fact, ok := a.resolvedTryAssignments[stmt]
	if !ok {
		return ResolvedTryAssignment{}, false
	}
	fact.HandlerPlan.Handlers = append([]ResolvedTryHandler(nil), fact.HandlerPlan.Handlers...)
	fact.Failures = append([]TryFailurePoint(nil), fact.Failures...)
	return fact, true
}

// ResolvedMatchPlanOf returns the immutable source-order match decision recorded
// by successful Sema. It performs no inference or coverage analysis.
func (a *Analyzer) ResolvedMatchPlanOf(expr *ast.MatchExpression) (ResolvedMatchPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedMatchPlan{}, false
	}
	plan, ok := a.resolvedMatchPlans[expr]
	if !ok {
		return ResolvedMatchPlan{}, false
	}
	plan.Arms = append([]ResolvedMatchArm(nil), plan.Arms...)
	for index := range plan.Arms {
		if plan.Arms[index].EnumNumericValue != nil {
			plan.Arms[index].EnumNumericValue = new(big.Int).Set(plan.Arms[index].EnumNumericValue)
		}
	}
	return plan, true
}

// recordResolvedOperator publishes compiler-owned operand, result, check, and
// failure facts for successfully analyzed operators; tooling and lowering must
// consume these facts instead of reconstructing semantics from spelling.
//
// Rules:
//   - rules/foundations/operators.md — "Compiler semantic facts" and "Operator tooling"
//   - rules/tooling/lsp.md — "Hover"
func (a *Analyzer) recordResolvedOperator(expr ast.Expression, result Type) {
	if a == nil || expr == nil || result.Kind == InvalidType {
		return
	}
	var resolved ResolvedOperator
	var widenedFrom *[2]Type
	switch expression := expr.(type) {
	case *ast.PrefixExpression:
		operand, ok := a.expressionTypes[expression.Right]
		if ok && expression.Operator == "!" && operand.Kind == BoolType && result.Kind == BoolType {
			// rules/foundations/operators.md — "Logical operators": `!`
			// negates a bool and cannot fail.
			resolved = ResolvedOperator{Kind: ResolvedBoolNot, LeftType: operand, ResultType: result, FailureBehavior: OperatorDoesNotFail}
			break
		}
		if ok && (isBuiltinFloatOperatorType(operand) || isNamedFloatOperatorType(operand) || operand.Kind == FloatType && isPlainQuantityType(operand)) && (expression.Operator == "+" || expression.Operator == "-") {
			kind := ResolvedFloatUnaryPlus
			if expression.Operator == "-" {
				kind = ResolvedFloatNegate
			}
			resolved = ResolvedOperator{Kind: kind, LeftType: operand, ResultType: result, FailureBehavior: OperatorDoesNotFail}
			break
		}
		if ok && expression.Operator == "-" && dereferenceType(operand).Kind == DecimalType {
			resolved = a.resolvedDecimalNegate(expression, operand, result)
			break
		}
		if ok && expression.Operator == "+" && dereferenceType(operand).Kind == DecimalType {
			// operators.md § 15.1: unary plus is valid for every numeric
			// value and preserves value and resolved type.
			resolved = ResolvedOperator{Kind: ResolvedDecimalUnaryPlus, LeftType: operand, ResultType: result, FailureBehavior: OperatorDoesNotFail}
			break
		}
		if ok {
			if constrained, planned := a.recordConstrainedOperator(expression, expression.Operator, operand, nil, result); planned {
				resolved = constrained
				break
			}
		}
		if !ok || !isBuiltinIntegerOperatorType(operand) && !isNamedIntegerOperatorType(operand) && !(isIntegerType(operand) && isPlainQuantityType(operand) && expression.Operator != "~") {
			return
		}
		resolved = ResolvedOperator{LeftType: operand, ResultType: result, FailureBehavior: OperatorDoesNotFail}
		switch expression.Operator {
		case "+":
			resolved.Kind = ResolvedIntegerUnaryPlus
		case "-":
			if operand.Kind != IntType {
				return
			}
			resolved.Kind = ResolvedIntegerNegateChecked
			resolved.RuntimeCheck = true
			resolved.FailureBehavior = OperatorArithmeticFailure
		case "~":
			resolved.Kind = ResolvedIntegerBitNot
		default:
			return
		}
	case *ast.InfixExpression:
		left, leftOK := a.expressionTypes[expression.Left]
		right, rightOK := a.expressionTypes[expression.Right]
		if !leftOK || !rightOK {
			return
		}
		// operators.md § 17(7)–(8): resolve a mixed-width operator over its
		// common wider operand type, keeping the source operand types.
		if wide, ok := a.widenedNumericOperandType(expression.Operator, left, right); ok {
			widenedFrom = &[2]Type{left, right}
			left, right = wide, wide
		}
		right = a.convertedQuantityOperand(expression.Operator, left, right, expression.Right)
		resolved = ResolvedOperator{LeftType: left, RightType: &right, ResultType: result, FailureBehavior: OperatorDoesNotFail}
		switch expression.Operator {
		case "in":
			resolved.Kind = ResolvedMembershipCompare
			a.recordMembershipEquality(expression, right)
			a.recordTemporaryArrayOwner(expression.Right)
			break
		case "not in":
			resolved.Kind = ResolvedNegatedMembershipCompare
			a.recordMembershipEquality(expression, right)
			a.recordTemporaryArrayOwner(expression.Right)
			break
		case "x":
			resolved.Kind = ResolvedMatrixMultiply
			// Element arithmetic failure metadata is not yet complete for the
			// shaped lowering, so tooling must omit rather than invent it.
			resolved.FailureBehavior = ""
			break
		}
		if resolved.Kind != "" {
			break
		}
		if boolean, ok := resolvedBooleanEquality(expression.Operator, left, right, result); ok {
			resolved = boolean
			break
		}
		if pointers, ok := resolvedRawPointerEquality(expression.Operator, left, right, result); ok {
			resolved = pointers
			break
		}
		if text, ok := resolvedStringEquality(expression.Operator, left, right, result); ok {
			resolved = text
			break
		}
		if isCoreDurationType(left) && isCoreDurationType(right) && result.Kind == BoolType {
			kind, ok := map[string]ResolvedOperatorKind{"==": ResolvedDurationCompareEQ, "!=": ResolvedDurationCompareNE, "<": ResolvedDurationCompareLT, "<=": ResolvedDurationCompareLE, ">": ResolvedDurationCompareGT, ">=": ResolvedDurationCompareGE}[expression.Operator]
			if !ok {
				return
			}
			resolved.Kind = kind
			break
		}
		if kind, ok := a.recordStructEquality(expression, left, right, result); ok {
			resolved.Kind = kind
			break
		}
		if left.Kind == EnumType && right.Kind == EnumType && sameConcreteType(left, right) {
			switch expression.Operator {
			case "==":
				resolved.Kind = ResolvedEnumCompareEQ
			case "!=":
				resolved.Kind = ResolvedEnumCompareNE
			default:
				return
			}
			break
		}
		if (left.Kind == CharType || left.Kind == RuneType) && sameConcreteType(left, right) {
			kind, ok := map[string]ResolvedOperatorKind{"==": ResolvedCharacterCompareEQ, "!=": ResolvedCharacterCompareNE, "<": ResolvedCharacterCompareLT, "<=": ResolvedCharacterCompareLE, ">": ResolvedCharacterCompareGT, ">=": ResolvedCharacterCompareGE}[expression.Operator]
			if !ok {
				return
			}
			resolved.Kind = kind
			break
		}
		if floating, ok := resolvedFloatInfixOperator(expression.Operator, left, right, result); ok {
			resolved = floating
			break
		}
		if decimal, ok := a.resolvedDecimalInfixOperator(expression, left, right, result); ok {
			resolved = decimal
			break
		}
		if widenedFrom == nil {
			if constrained, ok := a.recordConstrainedOperator(expression, expression.Operator, left, &right, result); ok {
				resolved = constrained
				break
			}
		}
		integer, ok := resolvedIntegerInfixOperator(expression.Operator, left, right, result)
		if !ok {
			return
		}
		resolved = integer
	default:
		return
	}
	if resolved.Kind != "" && widenedFrom != nil {
		wide := resolved.LeftType
		resolved.OperandType = &wide
		resolved.LeftType = widenedFrom[0]
		sourceRight := widenedFrom[1]
		resolved.RightType = &sourceRight
	}
	if resolved.Kind != "" {
		if prefix, ok := expr.(*ast.PrefixExpression); ok {
			resolved = a.proveIntegerLiteralNegation(resolved, prefix)
		}
		if infix, ok := expr.(*ast.InfixExpression); ok {
			resolved = a.proveShiftCount(resolved, infix.Left, infix.Right)
			// A constrained operator carries the proof of its carrier operation.
			if _, constrained := a.constrainedOperators[expr]; !constrained {
				resolved.ArithmeticProvenSafe = a.proveIntegerArithmeticSafe(infix, resolved)
			}
		}
		resolved.Float = a.resolvedFloatOperationFacts(resolved)
		a.resolvedOperators[expr] = resolved
	}
}

// proveShiftCount discharges the runtime check of a shift whose validity is
// compile-time known. Invalid constant counts and overflowing constant signed
// left shifts are already compile errors (validateShiftExpression).
//
// Rules:
//   - rules/foundations/operators.md — "Shift count": "When invalidity is
//     compile-time known, compilation fails. Otherwise the program performs a
//     deterministic arithmetic failure"; "Unsigned left shift" is defined bit
//     behavior; right shifts are defined for every valid count
func (a *Analyzer) proveShiftCount(resolved ResolvedOperator, left, right ast.Expression) ResolvedOperator {
	switch resolved.Kind {
	case ResolvedIntegerShiftLeftUnsignedChecked, ResolvedIntegerShiftLeftSignedChecked,
		ResolvedIntegerShiftRightUnsignedChecked, ResolvedIntegerShiftRightSignedChecked:
	default:
		return resolved
	}
	count, known := a.integerConstantValue(right)
	if !known {
		return resolved
	}
	representation, width, ok := a.integerRepresentation(resolved.LeftType)
	if !ok || count.Sign() < 0 || !count.IsUint64() || count.Uint64() >= uint64(width) {
		return resolved
	}
	if resolved.Kind == ResolvedIntegerShiftLeftSignedChecked {
		value, constant := a.integerConstantValue(left)
		if !constant || representation.MinInteger == nil || representation.MaxInteger == nil {
			return resolved
		}
		shifted := new(big.Int).Lsh(new(big.Int).Set(value), uint(count.Uint64()))
		if shifted.Cmp(representation.MinInteger) < 0 || shifted.Cmp(representation.MaxInteger) > 0 {
			return resolved
		}
	}
	resolved.RuntimeCheck = false
	resolved.FailureBehavior = OperatorDoesNotFail
	resolved.ShiftCountProven = true
	return resolved
}

// resolvedIntegerInfixOperator classifies one binary operator over built-in
// integer operands. Binary expressions and compound assignments share it, so
// `x op= y` applies exactly the operation and checks of `x op y`.
//
// Rules:
//   - rules/foundations/operators.md — "Compound arithmetic failure"
//   - rules/errors/runtime_checks.md — checked integer arithmetic
func resolvedIntegerInfixOperator(operator string, left Type, right Type, result Type) (ResolvedOperator, bool) {
	builtin := isBuiltinIntegerOperatorType(left) && isBuiltinIntegerOperatorType(right)
	named := (isNamedIntegerOperatorType(left) || isComparisonOperator(operator) && (isNamedIntegerComparableType(left) || isIntegerQuantityComparableType(left))) && sameConcreteType(left, right)
	// A shift count is an integer of its own type: it is never shaped to the
	// left operand, and the result keeps the left operand's type
	// (operators.md § 37(2)–(3) "Shift operators"). A constrained count is
	// read as its integer value, so its contracts need no new check.
	shift := (operator == "<<" || operator == ">>") &&
		(isBuiltinIntegerOperatorType(left) || isNamedIntegerOperatorType(left)) &&
		(isBuiltinIntegerOperatorType(right) || isNamedIntegerComparableType(right))
	if !builtin && !named && !shift && !(isIntegerType(left) && (quantityArithmeticOperands(operator, left, right) || quantityComparisonOperands(operator, left, right))) {
		return ResolvedOperator{}, false
	}
	resolved := ResolvedOperator{LeftType: left, RightType: &right, ResultType: result, FailureBehavior: OperatorDoesNotFail}
	switch operator {
	case "+":
		resolved.Kind = ResolvedIntegerAddChecked
	case "-":
		resolved.Kind = ResolvedIntegerSubtractChecked
	case "*":
		resolved.Kind = ResolvedIntegerMultiplyChecked
	case "/":
		resolved.Kind = ResolvedIntegerDivideChecked
	case "%":
		resolved.Kind = ResolvedIntegerRemainderChecked
	case "&":
		resolved.Kind = ResolvedIntegerBitAnd
	case "|":
		resolved.Kind = ResolvedIntegerBitOr
	case "^":
		resolved.Kind = ResolvedIntegerBitXor
	case "<<":
		if left.Kind == UintType {
			resolved.Kind = ResolvedIntegerShiftLeftUnsignedChecked
		} else {
			resolved.Kind = ResolvedIntegerShiftLeftSignedChecked
		}
	case ">>":
		if left.Kind == UintType {
			resolved.Kind = ResolvedIntegerShiftRightUnsignedChecked
		} else {
			resolved.Kind = ResolvedIntegerShiftRightSignedChecked
		}
	case "==":
		resolved.Kind = ResolvedIntegerCompareEQ
	case "!=":
		resolved.Kind = ResolvedIntegerCompareNE
	case "<":
		resolved.Kind = ResolvedIntegerCompareLT
	case "<=":
		resolved.Kind = ResolvedIntegerCompareLE
	case ">":
		resolved.Kind = ResolvedIntegerCompareGT
	case ">=":
		resolved.Kind = ResolvedIntegerCompareGE
	default:
		return ResolvedOperator{}, false
	}
	switch resolved.Kind {
	case ResolvedIntegerAddChecked, ResolvedIntegerSubtractChecked,
		ResolvedIntegerMultiplyChecked, ResolvedIntegerDivideChecked,
		ResolvedIntegerRemainderChecked, ResolvedIntegerShiftLeftUnsignedChecked,
		ResolvedIntegerShiftLeftSignedChecked, ResolvedIntegerShiftRightUnsignedChecked,
		ResolvedIntegerShiftRightSignedChecked:
		resolved.RuntimeCheck = true
		resolved.FailureBehavior = OperatorArithmeticFailure
	}
	return resolved, true
}

// compoundAssignmentOperators maps each arithmetic compound assignment to
// its underlying binary operator.
var compoundAssignmentOperators = map[string]string{
	"+=": "+", "-=": "-", "*=": "*", "/=": "/", "%=": "%",
	"&=": "&", "|=": "|", "^=": "^", "<<=": "<<", ">>=": ">>",
}

// ResolvedRangeMembership is the compiler-owned plan for `value in range` and
// `value not in range`: the value is evaluated first, then the present bounds
// left to right, each exactly once, and compared with the range's inclusive
// or exclusive upper-bound semantics. Untyped numeric literal bounds carry the
// value's type.
//
// Rules:
//   - rules/foundations/operators.md — "Membership expression", "Range membership", "Inclusive range", "Exclusive upper range"
type ResolvedRangeMembership struct {
	Negated   bool
	ValueType Type
	HasStart  bool
	HasEnd    bool
	Exclusive bool
}

// ResolvedRangeMembershipOf returns the range-membership plan of an `in` or
// `not in` expression whose right operand is a contextual range.
func (a *Analyzer) ResolvedRangeMembershipOf(expr *ast.InfixExpression) (ResolvedRangeMembership, bool) {
	if a == nil || expr == nil {
		return ResolvedRangeMembership{}, false
	}
	plan, ok := a.resolvedRangeMemberships[expr]
	return plan, ok
}

// resolvedFloatInfixOperator classifies one binary operator over two
// operands of the same built-in float type.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 21–26
//   - rules/foundations/operators.md — floating arithmetic and comparison
func resolvedFloatInfixOperator(operator string, left Type, right Type, result Type) (ResolvedOperator, bool) {
	builtin := isBuiltinFloatOperatorType(left) && isBuiltinFloatOperatorType(right)
	named := isNamedFloatOperatorType(left) && isNamedFloatOperatorType(right) ||
		isComparisonOperator(operator) && isNamedFloatComparableType(left) && isNamedFloatComparableType(right) ||
		isComparisonOperator(operator) && isFloatQuantityComparableType(left) && isFloatQuantityComparableType(right)
	quantity := left.Kind == FloatType && (quantityArithmeticOperands(operator, left, right) || quantityComparisonOperands(operator, left, right))
	if (!builtin && !named || !sameConcreteType(left, right)) && !quantity {
		return ResolvedOperator{}, false
	}
	kind, ok := map[string]ResolvedOperatorKind{
		"+": ResolvedFloatAdd, "-": ResolvedFloatSubtract, "*": ResolvedFloatMultiply,
		"/": ResolvedFloatDivide, "%": ResolvedFloatRemainder,
		"==": ResolvedFloatCompareEQ, "!=": ResolvedFloatCompareNE, "<": ResolvedFloatCompareLT,
		"<=": ResolvedFloatCompareLE, ">": ResolvedFloatCompareGT, ">=": ResolvedFloatCompareGE,
	}[operator]
	if !ok {
		return ResolvedOperator{}, false
	}
	return ResolvedOperator{Kind: kind, LeftType: left, RightType: &right, ResultType: result, FailureBehavior: OperatorDoesNotFail}, true
}

// isBuiltinFloatOperatorType admits float, float32 and float64 without unit,
// contract or nominal semantics.
func isBuiltinFloatOperatorType(typ Type) bool {
	return typ.Kind == FloatType && !typ.Named && !typ.Declared && typ.Unit == "" && typ.Dimension.IsZero() && len(typ.Contracts) == 0
}

// isNamedFloatOperatorType admits a named (possibly chained) binary float
// without units or contracts: its operators keep the named identity on both
// operands and apply the base float semantics exactly (MD-150; a unit-bearing
// float needs the unit-quantity representation, a constrained one a contract
// check on the result).
// Rules: rules/foundations/operators.md — "Named types", "Contracts";
// rules/library/core-library.md — § 9.4(1)-(2); rules/compiler/semantic_ir.md — § 7(4).
func isNamedFloatOperatorType(typ Type) bool {
	return typ.Kind == FloatType && typ.Named && typ.Unit == "" && typ.Dimension.IsZero() && len(typ.Contracts) == 0
}

func isBuiltinIntegerOperatorType(typ Type) bool {
	return isIntegerType(typ) && !typ.Named && !typ.Declared && typ.Unit == "" && typ.Dimension.IsZero() && len(typ.Contracts) == 0
}

// isNamedIntegerOperatorType admits a named integer type without units or
// contracts: its operators keep the named identity on both operands and apply
// the base integer semantics. A contract-bearing result needs validation and a
// unit-bearing one its own algebra, so both stay outside this plan.
// Rules: rules/foundations/operators.md — "Named types", "Contracts";
// rules/compiler/semantic_ir.md — § 7(4).
func isNamedIntegerOperatorType(typ Type) bool {
	return isIntegerType(typ) && typ.Named && typ.Unit == "" && typ.Dimension.IsZero() && len(typ.Contracts) == 0
}

// isNamedIntegerComparableType admits a named integer with contracts but
// without units for comparison: a comparison reads two already valid values
// and yields bool, so no contract check is needed and the carrier semantics
// apply exactly as for an unconstrained named integer.
// Rules: rules/foundations/operators.md — "Named types", "Contracts";
// rules/types/contracts.md — § 13.1.
func isNamedIntegerComparableType(typ Type) bool {
	return isIntegerType(typ) && typ.Named && typ.Unit == "" && typ.Dimension.IsZero()
}

// isIntegerQuantityComparableType admits an unnamed unit-bearing integer for
// comparison with an operand of the same concrete quantity type: both values
// share one unit identity, so the carrier order is the order of the
// quantities and the result is a plain bool without unit algebra. A unit
// with a negative Scale reverses coordinate order (§ 21.1(2)) and stays out.
// Rules: rules/types/units.md — §§ 21.1(2), 27.4(1); rules/compiler/semantic_ir.md — § 20(1).
func isIntegerQuantityComparableType(typ Type) bool {
	return isIntegerType(typ) && !typ.Named && !typ.Declared && (typ.Unit != "" || !typ.Dimension.IsZero()) && quantityScaleOrdered(typ)
}

// quantityScaleOrdered reports a unit whose coordinates increase with the
// quantity (no negative Scale).
// Rules: rules/types/units.md — § 21.1(2).
func quantityScaleOrdered(typ Type) bool {
	return typ.UnitSemantics.Scale == nil || typ.UnitSemantics.Scale.Sign() > 0
}

// isFloatQuantityComparableType is the float counterpart of
// isIntegerQuantityComparableType.
// Rules: rules/types/units.md — §§ 21.1(2), 27.4(1); rules/compiler/semantic_ir.md — § 20(1).
func isFloatQuantityComparableType(typ Type) bool {
	return typ.Kind == FloatType && !typ.Named && !typ.Declared && (typ.Unit != "" || !typ.Dimension.IsZero()) && quantityScaleOrdered(typ)
}

// isNamedFloatComparableType is the float counterpart of
// isNamedIntegerComparableType (MD-150: a constrained named float compares
// with the exact semantics of its carrier).
// Rules: rules/foundations/operators.md — "Contracts"; rules/library/core-library.md — § 9.4(1).
func isNamedFloatComparableType(typ Type) bool {
	return typ.Kind == FloatType && typ.Named && typ.Unit == "" && typ.Dimension.IsZero()
}

func (a *Analyzer) recordBinding(token lexer.Token, kind BindingKind, name string, typ Type, mutable bool) {
	key := sourceTokenLocation(token)
	if !validDefinitionToken(token) {
		return
	}
	if _, exists := a.bindingIDs[key]; exists {
		return
	}
	a.bindingIDs[key] = a.nextBindingID
	a.bindingFacts[key] = ResolvedBinding{ID: a.nextBindingID, Kind: kind, Name: name, Type: typ, Mutable: mutable}
	a.nextBindingID++
}
