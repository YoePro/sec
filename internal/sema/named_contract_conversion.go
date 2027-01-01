package sema

import (
	"math"
	"math/big"

	"sec/internal/ast"
)

// ResolvedContractPredicate is one runtime check of a constrained named
// type, in effective declaration order. Kind is the core ContractKind member
// a violation reports and DeclarationIndex its zero-based source-order index
// (contracts.md § 13.1).
type ResolvedContractPredicate struct {
	Kind             string
	DeclarationIndex int
	// EffectiveIndex links this predicate to the ordered proof sequence; it
	// is separate from the public declaration-local failure payload index.
	EffectiveIndex int
	Origin         *ResolvedContractOrigin
	// Length is the exact resolved scalar/UTF-8 byte bound, never host-sized.
	Length *big.Int
	// Min and Max bound a Range check; nil is an open side.
	Min, Max  *big.Int
	Exclusive bool
	// Values are the allowed members of an In check.
	Values []*big.Int
	// Divisor is the MultipleOf divisor.
	Divisor *big.Int
	// FormatBits is the binary format (32 or 64) of a float carrier. A float
	// Range compares against MinBits with an ordered >= and against MaxBits
	// with an ordered <= (or < when MaxStrict). Each bound is a value of the
	// base type (contracts.md § 6(2)), so it is shaped like a literal of that
	// format, nearest-even; ordered comparison makes NaN fail.
	FormatBits       uint16
	MinBits, MaxBits *uint64
	MaxStrict        bool
	// FloatValues are the canonical carrier bits of a float In check's
	// ordered-equal members; FloatNaN admits NaN by classification, never by
	// an equality comparison.
	FloatValues []uint64
	FloatNaN    bool
	// DecimalValues are the exact members of an In check on a variable-scale
	// decimal carrier, each at its smallest exact scale; the check compares
	// numerically, so a member matches every scale of its value.
	DecimalValues []ResolvedDecimalValue
	// Texts are the escape-decoded members of an In check on a string
	// carrier, in declaration order; the check is ordinal content equality.
	Texts []string
	// Variants are the declared positions of the members of an In check on a
	// union without payloads.
	Variants []int
	// Members are the values of an In check on a struct, fixed array or union
	// with payloads, as resolved construction trees in declaration order.
	Members []DefaultResolution
	// Equality compares two direct elements of a Unique check, or the whole
	// value of an In check over Members, with their own `==`; nil when that
	// equality has no runtime plan.
	Equality *ResolvedStructEqualityField
}

// ResolvedDecimalValue is the exact value Coefficient × 10^(-Scale).
type ResolvedDecimalValue struct {
	Coefficient *big.Int
	Scale       int32
}

// ResolvedNamedContractConversion is Sema's detached plan for a runtime
// conversion into a constrained named type: the intrinsic conversion from
// the source into the carrier first, then every declared contract in order,
// then nominal construction. Unavailable names a part this plan cannot
// represent yet, so lowering stops at a named boundary instead of guessing.
//
// Rules:
//   - rules/types/contracts.md — §§ 12, 13, 13.1
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–13, 18–19
type ResolvedNamedContractConversion struct {
	SourceType, CarrierType, TargetType Type
	// Intrinsic is the integer conversion from the source into the carrier,
	// or nil when the source already has the carrier type.
	Intrinsic  *ResolvedIntegerConversion
	Predicates []ResolvedContractPredicate
	// ContractProofs retains all effective contracts, including checks discharged
	// by constants or fixed extents; Predicates remains the runtime operand plan.
	ContractProofs []ResolvedContractProof
	ErrorType      Type
	Unavailable    string
	// FixedScale is the grid S of a fixed-scale decimal carrier and
	// DecimalChecks its value contracts in source order (MD-049 § 15(3)):
	// the exact source value is placed at S, its coefficient checked
	// against the carrier, then every contract. Nil for other carriers.
	FixedScale    *int32
	DecimalChecks []FixedScaleDecimalCheck
}

// recordNamedContractConversion publishes the plan of a runtime-checked
// conversion into a constrained named integer, float, fixed-array or string
// type. Bounds come from resolved contract facts and shared string plans;
// unsupported carriers and unresolved operands remain explicitly unavailable.
// Rules: rules/types/contracts.md — §§ 13, 13.1; rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–15.
func (a *Analyzer) recordNamedContractConversion(call *ast.CallExpression, target, source Type) {
	if call == nil {
		return
	}
	delete(a.resolvedNamedContractConversions, call)
	runtime := a.runtimeContractConversion(call)
	if !runtime && a.recordStringLiteralContractConversion(call, target, source) {
		return
	}
	if !runtime {
		// A constant argument was already proved against every contract
		// (contracts.md § 12(1)); its plan has no runtime predicate.
		decided := len(call.Arguments) == 1 && fixedArrayContractsDecided(target)
		if !decided && len(call.Arguments) == 1 && hasContracts(target) {
			_, decided = a.constantAggregateConversion(target, call.Arguments[0])
		}
		if !decided && (len(call.Arguments) != 1 || !hasContracts(target) || !isIntegerType(target) && target.Kind != FloatType) {
			return
		}
		if _, constant := a.integerConstantValue(call.Arguments[0]); !constant && !decided {
			return
		}
	}
	carrier := target
	for carrier.Named && carrier.NamedBase != nil {
		carrier = *carrier.NamedBase
	}
	plan := ResolvedNamedContractConversion{SourceType: source, CarrierType: carrier, TargetType: target, ErrorType: a.types["ConversionError"]}
	if carrier.Kind == StringType {
		a.recordStringContractConversion(&plan, source)
		a.publishNamedContractProofs(call, plan)
		return
	}
	if carrier.Kind == ArrayType {
		a.recordFixedArrayContractConversion(call, &plan, source, runtime)
		a.publishNamedContractProofs(call, plan)
		return
	}
	if carrier.Kind == DecimalType {
		if _, fixed := fixedDecimalScaleContract(target); !fixed {
			recordVariableScaleDecimalConversion(&plan, runtime)
			a.publishNamedContractProofs(call, plan)
			return
		}
		recordFixedScaleDecimalConversion(&plan)
		a.resolvedNamedContractConversions[call] = plan
		return
	}
	if payloadlessUnion(carrier) {
		recordUnionContractConversion(&plan, a.namedRepresentation(source))
		a.publishNamedContractProofs(call, plan)
		return
	}
	if carrier.Kind == StructType || carrier.Kind == UnionType {
		if !sameConcreteType(a.namedRepresentation(source), carrier) {
			plan.Unavailable = "intrinsic conversion from " + typeDisplayName(source) + " to " + typeDisplayName(carrier)
		} else if runtime {
			a.completeAggregateContractPlan(&plan)
		}
		a.publishNamedContractProofs(call, plan)
		return
	}
	a.completeScalarContractPlan(&plan, source, runtime, call.Arguments[0])
	a.publishNamedContractProofs(call, plan)
}

// recordUnionContractConversion completes the plan of a runtime conversion into
// a constrained union without payloads: each membership contract tests the
// active variant against its members.
// Rules: rules/types/contracts.md — §§ 5, 7(5), 12, 13.1; rules/declarations/unions.md — § 14.
func recordUnionContractConversion(plan *ResolvedNamedContractConversion, source Type) {
	if !sameConcreteType(source, plan.CarrierType) {
		plan.Unavailable = "intrinsic conversion from " + typeDisplayName(plan.SourceType) + " to " + typeDisplayName(plan.CarrierType)
		return
	}
	for index, contract := range plan.TargetType.Contracts {
		membership, ok := contract.(MembershipContract)
		if !ok {
			plan.Unavailable = contractProofKind(contract) + " contract on a union carrier"
			return
		}
		predicate := resolvedContractPredicate(plan.TargetType, index)
		predicate.Kind = "In"
		for _, member := range membership.Values {
			for position, variant := range plan.CarrierType.UnionVariants {
				if variant.Name == member.Nominal.Member {
					predicate.Variants = append(predicate.Variants, position)
				}
			}
		}
		if len(predicate.Variants) != len(membership.Values) {
			plan.Unavailable = "union membership value without a declared variant"
			return
		}
		plan.Predicates = append(plan.Predicates, predicate)
	}
}

// completeScalarContractPlan fills the intrinsic step and the ordered runtime
// predicates of a plan with an integer or float carrier. argument is the
// checked value's expression, or nil when it is the result of an operation in
// the carrier itself.
// Rules: rules/types/contracts.md — §§ 4–8, 12, 13; rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–15.
func (a *Analyzer) completeScalarContractPlan(plan *ResolvedNamedContractConversion, source Type, runtime bool, argument ast.Expression) {
	carrier, target := plan.CarrierType, plan.TargetType
	floating := carrier.Kind == FloatType
	format := uint16(0)
	if floating {
		switch {
		case carrier.Name == "float32":
			format = 32
		case carrier.Name == "float64":
			format = 64
		default:
			format = a.ScalarPlanWidthBits()
		}
	}
	switch {
	case floating && format != 32 && format != 64:
		plan.Unavailable = "float carrier without a resolved binary format"
	case floating && !sameConcreteType(source, carrier) && !a.namedOverCarrier(source, carrier):
		plan.Unavailable = "intrinsic conversion from " + typeDisplayName(source) + " to " + typeDisplayName(carrier)
	case !floating && !isBuiltinConversionInteger(carrier) && carrier.Name != "byte":
		plan.Unavailable = "constrained " + typeDisplayName(carrier) + " carrier"
	case sameConcreteType(source, carrier) || a.namedOverCarrier(source, carrier):
	case isBuiltinConversionInteger(source) || source.Name == "byte":
		var constant *big.Int
		if value, ok := a.integerConstantValue(argument); ok {
			constant = value
		}
		proof := a.integerConversionProof(carrier, source, constant)
		plan.Intrinsic = &ResolvedIntegerConversion{SourceType: source, TargetType: carrier, Exact: proof.Proven(), Proof: proof}
	default:
		plan.Unavailable = "intrinsic conversion from " + typeDisplayName(source) + " to " + typeDisplayName(carrier)
	}
	for index, contract := range target.Contracts {
		if plan.Unavailable != "" || !runtime {
			break
		}
		predicate := resolvedContractPredicate(target, index)
		predicate.FormatBits = format
		if floating {
			plan.Unavailable = floatContractPredicate(&predicate, contract)
			plan.Predicates = append(plan.Predicates, predicate)
			continue
		}
		switch c := contract.(type) {
		case RangeContract:
			predicate.Kind, predicate.Min, predicate.Max, predicate.Exclusive = "Range", c.Min, c.Max, c.Exclusive
			if c.Min == nil && c.MinLexeme != "" || c.Max == nil && c.MaxLexeme != "" {
				plan.Unavailable = "range bound established by compile-time evaluation"
			}
		case MembershipContract:
			predicate.Kind = "In"
			for _, value := range c.Values {
				if value.Integer == nil {
					plan.Unavailable = "non-integer membership value"
					break
				}
				predicate.Values = append(predicate.Values, new(big.Int).Set(value.Integer))
			}
		case MultipleOfContract:
			predicate.Kind, predicate.Divisor = "MultipleOf", c.Value
			if c.Value == nil || c.Value.Sign() == 0 {
				plan.Unavailable = "multipleOf without a resolved divisor"
			}
		case MarkerContract:
			switch c.Name {
			case "odd":
				predicate.Kind = "Odd"
			case "even":
				predicate.Kind = "Even"
			default:
				plan.Unavailable = c.Name + " contract on an integer carrier"
			}
		default:
			plan.Unavailable = "contract family without a runtime integer plan"
		}
		plan.Predicates = append(plan.Predicates, predicate)
	}
}

// namedOverCarrier reports a unit-free named source of the target's carrier: its
// value is read as the carrier before the contracts apply.
// Rules: rules/types/contracts.md — §§ 12, 13; rules/types/types.md — Named types.
func (a *Analyzer) namedOverCarrier(source, carrier Type) bool {
	return source.Named && !hasUnitSemantics(source) && source.Dimension.IsZero() && sameConcreteType(a.namedRepresentation(source), carrier)
}

// recordFixedScaleDecimalConversion completes the plan of a runtime
// conversion into a constrained decimal (MD-049 § 15(3)): an integer, binary
// float or unit-free decimal source is placed exactly at the target's fixed scale
// (PrecisionLoss when it cannot be without rounding, OutOfRange when the
// coefficient at that scale is too wide), then the value contracts run in
// source order. A named float source, a unit-bearing operand and a type
// without a fixed scale or with a contract this form cannot express stay
// explicitly unavailable.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — § 15(3);
// rules/types/contracts.md — § 13.
func recordFixedScaleDecimalConversion(plan *ResolvedNamedContractConversion) {
	checks, unavailable := FixedScaleDecimalChecksOf(plan.TargetType)
	source := plan.SourceType
	for source.Named && source.NamedBase != nil {
		source = *source.NamedBase
	}
	switch {
	case unavailable != "":
		plan.Unavailable = "constrained " + typeDisplayName(plan.CarrierType) + " carrier: " + unavailable
	case hasUnitSemantics(plan.SourceType) || hasUnitSemantics(plan.CarrierType) || !plan.SourceType.Dimension.IsZero():
		plan.Unavailable = "unit-bearing conversion into a fixed-scale decimal"
	case source.Kind != DecimalType && !isBuiltinConversionInteger(source) && (source.Kind != FloatType || plan.SourceType.Named):
		plan.Unavailable = "intrinsic conversion from " + typeDisplayName(plan.SourceType) + " to a fixed-scale decimal"
	default:
		scale, _ := fixedDecimalScaleContract(plan.TargetType)
		fixed := int32(scale.Value)
		plan.FixedScale, plan.DecimalChecks = &fixed, checks
	}
}

// recordVariableScaleDecimalConversion completes the plan of a runtime
// conversion into a constrained decimal type without a fixed scale (MD-049
// § 1(3)(d): no explicit, inherited or range-derived scale): the value keeps
// its own scale, and each membership contract compares it numerically with
// the exact members in source order. The source must already have the
// carrier type; another source, a unit-bearing operand and any other
// contract family stay explicitly unavailable.
// Rules: rules/types/contracts.md — §§ 5, 12, 13.1;
// rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 1(3), 9(1), 16(4);
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14, 25.
func recordVariableScaleDecimalConversion(plan *ResolvedNamedContractConversion, runtime bool) {
	switch {
	case hasUnitSemantics(plan.SourceType) || hasUnitSemantics(plan.CarrierType) || !plan.SourceType.Dimension.IsZero():
		plan.Unavailable = "unit-bearing conversion into a variable-scale decimal"
		return
	case !sameConcreteType(plan.SourceType, plan.CarrierType):
		plan.Unavailable = "intrinsic conversion from " + typeDisplayName(plan.SourceType) + " to " + typeDisplayName(plan.CarrierType)
		return
	case !runtime:
		return
	}
	for index, contract := range plan.TargetType.Contracts {
		membership, ok := contract.(MembershipContract)
		if !ok {
			plan.Unavailable = contractProofKind(contract) + " contract on a variable-scale decimal carrier"
			return
		}
		predicate := resolvedContractPredicate(plan.TargetType, index)
		predicate.Kind = "In"
		for _, member := range membership.Values {
			value, exact := exactDecimalValue(member.Exact)
			if !exact {
				plan.Unavailable = "membership value without an exact decimal value"
				return
			}
			predicate.DecimalValues = append(predicate.DecimalValues, value)
		}
		plan.Predicates = append(plan.Predicates, predicate)
	}
}

// exactDecimalValue writes a finite decimal rational at its smallest exact
// nonnegative scale.
// Rules: rules/types/contracts.md — § 5.
func exactDecimalValue(value *big.Rat) (ResolvedDecimalValue, bool) {
	if value == nil {
		return ResolvedDecimalValue{}, false
	}
	scaled := new(big.Rat).Set(value)
	for scale := int32(0); scale <= maxFixedScaleMagnitude; scale++ {
		if scaled.IsInt() {
			return ResolvedDecimalValue{Coefficient: new(big.Int).Set(scaled.Num()), Scale: scale}, true
		}
		scaled.Mul(scaled, big.NewRat(10, 1))
	}
	return ResolvedDecimalValue{}, false
}

// ResolvedNamedContractConversionOf returns a detached copy of the recorded
// plan; it never infers one.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–13 (read-only plan query).
func (a *Analyzer) ResolvedNamedContractConversionOf(call *ast.CallExpression) (ResolvedNamedContractConversion, bool) {
	if a == nil || call == nil {
		return ResolvedNamedContractConversion{}, false
	}
	plan, ok := a.resolvedNamedContractConversions[call]
	if !ok {
		return ResolvedNamedContractConversion{}, false
	}
	plan.Predicates = cloneContractPredicates(plan.Predicates)
	plan.ContractProofs = append([]ResolvedContractProof(nil), plan.ContractProofs...)
	if plan.Intrinsic != nil {
		intrinsic := *plan.Intrinsic
		plan.Intrinsic = &intrinsic
	}
	if plan.FixedScale != nil {
		scale := *plan.FixedScale
		plan.FixedScale = &scale
	}
	plan.DecimalChecks = append([]FixedScaleDecimalCheck(nil), plan.DecimalChecks...)
	return plan, true
}

// floatContractPredicate resolves one contract of a float carrier: Range
// with directed-rounded bounds and Finite. It returns the reason a contract
// family cannot be represented yet, or "".
// Rules: rules/types/contracts.md — §§ 4, 8, 13.1; rules/mlir/packages/sec-mlir-dialect_package22.md — § 14.
func floatContractPredicate(predicate *ResolvedContractPredicate, contract Contract) string {
	switch c := contract.(type) {
	case RangeContract:
		predicate.Kind, predicate.Exclusive = "Range", c.Exclusive
		if c.ExactMin == nil && c.MinLexeme != "" || c.ExactMax == nil && c.MaxLexeme != "" {
			return "range bound established by compile-time evaluation"
		}
		if c.ExactMin != nil {
			bits := baseFloatBits(c.ExactMin, predicate.FormatBits)
			predicate.MinBits = &bits
		}
		if c.ExactMax != nil {
			bits := baseFloatBits(c.ExactMax, predicate.FormatBits)
			predicate.MaxBits = &bits
			predicate.MaxStrict = c.Exclusive
		}
		return ""
	case MarkerContract:
		if c.Name == "finite" {
			predicate.Kind = "Finite"
			return ""
		}
		return c.Name + " contract on a float carrier"
	case MembershipContract:
		predicate.Kind = "In"
		for _, member := range c.Values {
			value, ok := floatConstantValue(member)
			if !ok {
				return "non-numeric membership value on a float carrier"
			}
			if math.IsNaN(value) {
				predicate.FloatNaN = true
				continue
			}
			bits := math.Float64bits(value)
			if predicate.FormatBits == 32 {
				bits = uint64(math.Float32bits(float32(value)))
			}
			predicate.FloatValues = append(predicate.FloatValues, bits)
		}
		return ""
	}
	return "contract family without a runtime float plan"
}

// baseFloatBits shapes an exact bound into the carrier format with
// round-to-nearest, ties-to-even, as a literal of that type
// (package20.md §§ 13–17).
func baseFloatBits(bound *big.Rat, format uint16) uint64 {
	if format == 32 {
		value, _ := bound.Float32()
		return uint64(math.Float32bits(value))
	}
	value, _ := bound.Float64()
	return math.Float64bits(value)
}

// recordFixedArrayContractConversion plans a runtime conversion into a
// constrained named fixed array (contracts.md § 9). The source must already
// be the carrier array. Its extent is part of the type, so every length and
// notEmpty contract is decided here (an unsatisfied one was rejected as an
// unsatisfiable contract set); unique compares every pair of direct elements
// (§ 9(8)) and membership the whole value (§ 5(3)).
// Rules: rules/types/contracts.md — §§ 9(4), 9(6)-(8), 13.1.
func (a *Analyzer) recordFixedArrayContractConversion(call *ast.CallExpression, plan *ResolvedNamedContractConversion, source Type, runtime bool) {
	_, fixed := FixedArrayLength(plan.CarrierType)
	switch {
	case !fixed:
		plan.Unavailable = "constrained " + typeDisplayName(plan.CarrierType) + " carrier requires named collection length/equality and failure-ownership plans"
		return
	case !sameConcreteType(a.namedRepresentation(source), plan.CarrierType):
		plan.Unavailable = "intrinsic conversion from " + typeDisplayName(source) + " to " + typeDisplayName(plan.CarrierType)
		return
	case !runtime:
		return
	}
	a.completeAggregateContractPlan(plan)
}

// fixedArrayContractsDecided reports a constrained named fixed array whose
// every contract its extent decides: length and notEmpty contracts, and
// unique over at most one element. Converting into it checks nothing at run
// time, so it is not a checked conversion (contracts.md § 12(1)).
// Rules: rules/types/contracts.md — §§ 9(4), 9(6), 9(8), 12(1).
func fixedArrayContractsDecided(target Type) bool {
	carrier := target
	for carrier.Named && carrier.NamedBase != nil {
		carrier = *carrier.NamedBase
	}
	length, fixed := FixedArrayLength(carrier)
	if carrier.Kind != ArrayType || !fixed {
		return false
	}
	for _, contract := range target.Contracts {
		switch c := contract.(type) {
		case LengthContract:
		case MarkerContract:
			if c.Name == "unique" && length.Cmp(big.NewInt(1)) > 0 || c.Name != "unique" && c.Name != "notEmpty" {
				return false
			}
		default:
			return false
		}
	}
	return true
}
