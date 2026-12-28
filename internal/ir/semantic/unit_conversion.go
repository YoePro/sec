package semantic

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/sema"
)

// OpUnitConvert applies one implicit fixed unit conversion Sema proved exact
// (units.md § 28): result = value*Factor + Offset in the unchanged numeric
// carrier. The operand and result are the carrier values of the source and
// target quantities; the plan names both quantity types.
//
//   - integer carrier (proof integer-value-range): the proven interval
//     [Minimum, Maximum] of the converted value fits the carrier, so the
//     conversion cannot fail; one result.
//   - binary-float carrier (proof floating-value-range): value*Factor and
//     the final value are exact for every admitted value; one result.
//   - decimal carrier (proof exact-decimal): the owner's decision of
//     2026-12-14 defines it as the operators value * factor + offset with
//     their decimal scale rules, so it yields (value, failed, reason) and a
//     coefficient overflow without an exact smaller scale fails like that
//     multiplication would.
//
// Rules: rules/compiler/semantic_ir.md — § 20(5)-(6); rules/types/units.md — §§ 28-29.
const OpUnitConvert OpKind = "unit.convert"

// OpUnitToInteger rounds the exact rational value*Factor + Offset of an
// integer or decimal carrier once by its RoundingMode and range-checks the
// integral result against the integer candidate: results candidate, failed
// and the OutOfRange reason flag (units.md § 30). The kind "exact" (a
// duration conversion without a RoundingMode, temporal.md § 5.7(2)) does not
// round: a fractional result is the PrecisionLoss reason after OutOfRange.
//
// Rules: rules/types/units.md — § 30(4)-(5); rules/compiler/semantic_ir.md — § 20(5)-(6).
const OpUnitToInteger OpKind = "unit.to-integer"

// unitExactMode is the unit.to-integer kind of a conversion without rounding.
const unitExactMode = "exact"

// UnitConversionFacts is the explicit plan of a unit conversion operation:
// the quantity type identities of source and target ("" for a plain carrier),
// the exact factor and offset of target = source*Factor + Offset, the
// exactness proof (unit.convert) and the proven integer interval.
//
// Rules: rules/compiler/semantic_ir.md — § 20(5)-(6).
type UnitConversionFacts struct {
	Source, Target   string
	Factor, Offset   string
	Proof            string `json:",omitempty"`
	Minimum, Maximum string `json:",omitempty"`
	// FixedScale is the grid a decimal candidate is rounded to, instead of the
	// finest scale that holds the value (contracts.md § 16).
	FixedScale *int32 `json:",omitempty"`
}

var unitConversionProofs = map[TypeKind]string{
	TypeInt:        string(sema.UnitConversionIntegerValueRange),
	TypeUint:       string(sema.UnitConversionIntegerValueRange),
	TypeFloat:      string(sema.UnitConversionFloatingValueRange),
	TypeDecimal:    string(sema.UnitConversionExactDecimal),
	TypeDecimal128: string(sema.UnitConversionExactDecimal),
}

// quantityOf is the unnamed quantity type below a type: the type itself, or
// the quantity a named type such as `type Length float64<m>` is declared over.
// Rules: rules/compiler/semantic_ir.md — § 20(1)-(3).
func quantityOf(types *TypeTable, id TypeID) (Type, bool) {
	for depth := 0; depth < 64; depth++ {
		t, ok := types.Lookup(id)
		if !ok || t.Kind != TypeNamed || t.Quantity != nil {
			return t, ok && t.Quantity != nil
		}
		id = t.Base
	}
	return Type{}, false
}

// quantityIdentity is the quantity type identity of a type, or "" for a
// plain carrier.
// Rules: rules/compiler/semantic_ir.md — § 20(2).
func quantityIdentity(types *TypeTable, id TypeID) string {
	if t, ok := quantityOf(types, id); ok {
		return t.Identity
	}
	return ""
}

// readCarrier reads a quantity or named value as its numeric carrier with
// one named.convert (unit and nominal identity have no bits).
// Rules: rules/compiler/semantic_ir.md — § 20(4).
func (fb *functionBuilder) readCarrier(value builtValue, loc Location) builtValue {
	carrier := integerCarrierOf(fb.owner.module.Types, value.typ)
	if carrier == value.typ {
		return value
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, carrier)
}

// publishCarrier gives a carrier value its quantity or named identity.
// Rules: rules/compiler/semantic_ir.md — § 20(3).
func (fb *functionBuilder) publishCarrier(value builtValue, target TypeID, loc Location) builtValue {
	if value.typ == target {
		return value
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, target)
}

// unitIdentitySource reports the quantity type of expr when it differs from the
// expected one only in how the unit is written or named: the same carrier,
// dimension, transform, scale, offset, origin and role, such as meter*meter for
// meter^2. Sema accepts it without a conversion plan because no value changes,
// so the value is published in the expected type.
// Rules: rules/types/units.md — §§ 8, 28; rules/compiler/semantic_ir.md — § 20(3)-(4).
func (fb *functionBuilder) unitIdentitySource(expr ast.Expression, expected TypeID) (TypeID, bool) {
	types := fb.owner.module.Types
	if quantityIdentity(types, expected) == "" {
		return 0, false
	}
	resolved, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !ok || !isQuantitySemaType(resolved) {
		return 0, false
	}
	source, err := fb.owner.internType(resolved)
	if err != nil || source == expected || integerCarrierOf(types, source) != integerCarrierOf(types, expected) {
		return 0, false
	}
	from, quantity := quantityOf(types, source)
	to, _ := quantityOf(types, expected)
	// A constrained target needs its contract check, not a renaming.
	if target, _ := types.Lookup(expected); !quantity || len(target.Contracts) != 0 || !sameQuantityCoordinates(from.Quantity, to.Quantity) {
		return 0, false
	}
	return source, true
}

// sameQuantityCoordinates reports that two units give one number the same
// meaning.
// Rules: rules/types/units.md — §§ 8, 22, 28; rules/compiler/semantic_ir.md — § 20(2).
func sameQuantityCoordinates(left, right *QuantityFacts) bool {
	normal := func(value, absent string) string {
		if value == "" {
			return absent
		}
		return value
	}
	linear := string(sema.LinearUnitTransform)
	return slices.Equal(left.Dimension, right.Dimension) &&
		normal(left.Transform, linear) == linear && normal(right.Transform, linear) == linear &&
		normal(left.Scale, "1") == normal(right.Scale, "1") && normal(left.Offset, "0") == normal(right.Offset, "0") &&
		left.Origin == right.Origin && left.Reference == right.Reference
}

// buildUnitConversion lowers the implicit fixed unit conversion Sema proved
// for expr: the source value is built in its own quantity type, read as its
// carrier, converted by unit.convert and published in the target quantity.
//
// Rules: rules/compiler/semantic_ir.md — § 20(5)-(6); rules/types/units.md — §§ 28-29.
func (fb *functionBuilder) buildUnitConversion(expr ast.Expression, plan sema.UnitConversionPlan) (builtValue, error) {
	token := expressionToken(expr)
	loc := location(token)
	sourceSema, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !ok {
		return builtValue{}, fb.unsupported("unit conversion of an unresolved operand", token)
	}
	sourceType, err := fb.owner.internType(sourceSema)
	if err != nil {
		return builtValue{}, err
	}
	targetSema := sourceSema
	targetSema.Unit, targetSema.UnitSemantics = plan.Target.Source, plan.Target
	targetType, err := fb.owner.internType(targetSema)
	if err != nil {
		return builtValue{}, err
	}
	types := fb.owner.module.Types
	carrier := integerCarrierOf(types, sourceType)
	if integerCarrierOf(types, targetType) != carrier {
		return builtValue{}, fb.unsupported("unit conversion between numeric carriers", token)
	}
	carrierType, _ := types.Lookup(carrier)
	proof, known := unitConversionProofs[carrierType.Kind]
	if !known || string(plan.Proof) != proof {
		return builtValue{}, fb.unsupported("unit conversion proof "+string(plan.Proof)+" for "+carrierType.Name, token)
	}
	facts := &UnitConversionFacts{
		Source: quantityIdentity(types, sourceType), Target: quantityIdentity(types, targetType),
		Factor: plan.Factor.RatString(), Offset: plan.Offset.RatString(), Proof: proof,
	}
	if plan.Minimum != nil && plan.Maximum != nil {
		facts.Minimum, facts.Maximum = plan.Minimum.String(), plan.Maximum.String()
	}
	if fb.unitConverting == nil {
		fb.unitConverting = map[ast.Expression]bool{}
	}
	fb.unitConverting[expr] = true
	value, err := fb.buildExpr(expr, sourceType)
	delete(fb.unitConverting, expr)
	if err != nil {
		return builtValue{}, err
	}
	operand := fb.readCarrier(value, loc)
	op := Operation{Kind: OpUnitConvert, Operands: []ValueID{operand.id}, UnitConversion: facts, Operator: "unit-conversion", Location: loc}
	if carrierType.Kind == TypeFloat && !binaryUnitTransform(plan.Factor, plan.Offset, carrierType.BitWidth) {
		// One binary operation would round the factor itself; the exact
		// rational transform of a result Sema proved exact has no failure.
		facts.Proof = ""
		op = Operation{Kind: OpUnitRound, Operands: op.Operands, RoundingMode: unitExactMode, UnitConversion: facts, Location: loc}
	}
	var converted builtValue
	if carrierType.Kind == TypeDecimal || carrierType.Kind == TypeDecimal128 {
		if converted, err = fb.emitCheckedOperator(op, carrier, nil, nil, nil); err != nil {
			return builtValue{}, err
		}
	} else {
		converted = fb.result(op, carrier)
	}
	return fb.publishCarrier(converted, targetType, loc), nil
}

// binaryUnitTransform admits a float transform whose evaluation is exact:
// the factor is a binary value of the format (one exact multiplication) or
// the reciprocal of one (one exact division), and the offset is a binary
// value; Sema proved value*factor and the final value exact.
// Rules: rules/types/units.md — § 29; rules/compiler/semantic_ir.md — § 20(6).
func binaryUnitTransform(factor, offset *big.Rat, bits uint16) bool {
	reciprocal := new(big.Rat)
	if factor.Sign() != 0 {
		reciprocal.Inv(factor)
	}
	return (binaryValue(factor, bits) || factor.Num().IsInt64() && factor.Num().Int64() == 1 && binaryValue(reciprocal, bits)) &&
		(offset == nil || binaryValue(offset, bits))
}

// binaryValue reports a finite rational exactly representable in the binary
// float of the given width.
// Rules: rules/types/units.md — § 29.
func binaryValue(r *big.Rat, bits uint16) bool {
	precision := uint(53)
	if bits == 32 {
		precision = 24
	}
	f := new(big.Float).SetPrec(precision).SetRat(r)
	if f.IsInf() {
		return false
	}
	back, _ := f.Rat(nil)
	if back == nil || back.Cmp(r) != 0 {
		return false
	}
	limit := 1024
	if bits == 32 {
		limit = 128
	}
	return f.MantExp(nil) <= limit
}

// buildUnitRoundedConversion lowers a rounded conversion of an integer or
// decimal source whose plan has a unit scale or offset, or whose source or
// target is a quantity: one unit.to-integer on the carriers. A checked plan
// routes ConversionError.OutOfRange to its try; a proven plan (Sema's
// integer interval fits the target) has no failure edge.
//
// Rules: rules/types/units.md — § 30(4)-(5); rules/compiler/semantic_ir.md — § 20(5)-(6).
func (fb *functionBuilder) buildUnitRoundedConversion(expr, argument ast.Expression, plan sema.RoundedConversionPlan, sourceType, targetType TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	token := expressionToken(expr)
	if plan.Logarithmic != nil {
		return builtValue{}, fb.unsupported("run-time logarithmic unit conversion with a rounding mode ("+string(plan.Logarithmic.Path)+")", token)
	}
	kind, known := floatRoundKindOf[plan.Mode]
	if !known {
		return builtValue{}, fb.unsupported("rounding mode "+plan.Mode, token)
	}
	types := fb.owner.module.Types
	targetCarrier := integerCarrierOf(types, targetType)
	facts := &UnitConversionFacts{Source: quantityIdentity(types, sourceType), Target: quantityIdentity(types, targetType)}
	conversion := unitToInteger{facts: facts, mode: kind, factor: plan.Factor, offset: plan.Offset, checked: plan.Checked, minimum: plan.Minimum, maximum: plan.Maximum}
	if plan.Checked {
		conversion.failures = fb.owner.analyzer.CheckedConversionFailuresOf(expr)
	}
	candidate, err := fb.buildUnitToInteger(expr, argument, plan.Source, plan.Target, sourceType, targetCarrier, conversion, point, protected)
	if err != nil {
		return builtValue{}, err
	}
	return fb.publishRounded(expr, candidate, targetType, point, protected)
}

// unitToInteger is one unit.to-integer plan: the exact transform, the
// rounding kind ("exact" when no rounding mode was given), whether it is a
// runtime-checked conversion with Sema's failures, and the proven interval
// of an unchecked one.
type unitToInteger struct {
	facts            *UnitConversionFacts
	mode             string
	factor, offset   *big.Rat
	checked          bool
	failures         []sema.ConversionFailureKind
	minimum, maximum *big.Int
}

// buildUnitToInteger emits one unit.to-integer from the carrier of argument
// to targetCarrier. A checked plan branches on the failure reasons to the
// conversion's try point; a proven plan has no failure edge.
//
// Rules: rules/types/units.md — § 30(4)-(5); rules/types/temporal.md — § 5.6-5.7; rules/compiler/semantic_ir.md — § 20(5)-(6).
func (fb *functionBuilder) buildUnitToInteger(expr, argument ast.Expression, source, target sema.Type, sourceType, targetCarrier TypeID, conversion unitToInteger, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	token := expressionToken(expr)
	loc := location(token)
	types := fb.owner.module.Types
	sourceCarrier := integerCarrierOf(types, sourceType)
	if !isBuiltinIntegerType(types, sourceCarrier) && !isPlainDecimalType(types, sourceCarrier) {
		return builtValue{}, fb.unsupported("rounded unit conversion from "+source.Name, token)
	}
	factor, offset := conversion.factor, conversion.offset
	if factor == nil {
		factor = big.NewRat(1, 1)
	}
	if offset == nil {
		offset = new(big.Rat)
	}
	facts := conversion.facts
	facts.Factor, facts.Offset = factor.RatString(), offset.RatString()
	template := Operation{Kind: OpUnitToInteger, RoundingMode: conversion.mode, UnitConversion: facts}
	operand := func() (builtValue, error) {
		value, err := fb.buildExpr(argument, sourceType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.readCarrier(value, loc), nil
	}
	if conversion.checked {
		if !protected {
			return builtValue{}, fb.unsupported("checked rounded conversion "+source.Name+" to "+target.Name+" (needs try)", token)
		}
		numeric := sema.ResolvedNumericConversionPlan{SourceType: source, TargetType: target, Failures: conversion.failures, RuntimeCheck: true}
		return fb.buildCheckedConversionWith(expr, numeric, point, targetCarrier, operand, template)
	}
	if protected {
		// Sema proved the converted interval inside the target: no failure edge.
		fb.failures.routed[expr] = true
	}
	if conversion.minimum != nil && conversion.maximum != nil {
		facts.Minimum, facts.Maximum = conversion.minimum.String(), conversion.maximum.String()
	}
	value, err := operand()
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	candidate := fb.newValue(targetCarrier, OwnershipImmediate, loc)
	template.Operands = []ValueID{value.id}
	template.Results = []Value{candidate, fb.newValue(boolType, OwnershipImmediate, loc), fb.newValue(boolType, OwnershipImmediate, loc)}
	template.ConversionFailures, template.Location = []string{string(sema.ConversionFailureOutOfRange)}, loc
	fb.emit(template)
	return builtValue{id: candidate.ID, typ: targetCarrier}, nil
}

// buildQuantityLiteral lowers a quantity literal such as 1.5<s> in its own
// resolved quantity type: the numeric literal shaped to that quantity's
// carrier and published under the quantity identity. A conversion to another
// unit is Sema's UnitConversionPlan on the literal, lowered before this.
// Rules: rules/compiler/semantic_ir.md — § 20(1)-(2); rules/types/units.md — § 16.
func (fb *functionBuilder) buildQuantityLiteral(literal *ast.QuantityLiteral, typeID TypeID) (builtValue, error) {
	resolved, ok := fb.owner.analyzer.ResolvedTypeOf(literal)
	if !ok {
		return builtValue{}, fb.unsupported("quantity literal without a resolved type", literal.Token)
	}
	own, err := fb.owner.internType(resolved)
	if err != nil {
		return builtValue{}, err
	}
	if own != typeID {
		return builtValue{}, fb.unsupported("quantity literal "+literal.String()+" in another quantity type without a conversion plan", literal.Token)
	}
	return fb.buildExpr(literal.Value, typeID)
}

// parseUnitRational parses an exact "p" or "p/q" plan fact.
// Rules: rules/compiler/semantic_ir.md — § 20(5).
func parseUnitRational(text string) (*big.Rat, bool) {
	if text == "" {
		return nil, false
	}
	return new(big.Rat).SetString(text)
}

// verifyUnitConversionFacts checks the shared plan facts: an exact nonzero
// factor, an exact offset, and quantity identities that name quantity types
// of the module and differ for unit.convert.
// Rules: rules/compiler/semantic_ir.md — § 20(5)-(6).
func verifyUnitConversionFacts(module *Module, op Operation) error {
	facts := op.UnitConversion
	if facts == nil {
		return fmt.Errorf("%s has no conversion plan", op.Kind)
	}
	factor, ok := parseUnitRational(facts.Factor)
	if !ok || factor.Sign() == 0 {
		return fmt.Errorf("%s has an invalid factor %q", op.Kind, facts.Factor)
	}
	if _, ok := parseUnitRational(facts.Offset); !ok {
		return fmt.Errorf("%s has an invalid offset %q", op.Kind, facts.Offset)
	}
	for _, identity := range []string{facts.Source, facts.Target} {
		if identity == "" {
			continue
		}
		found := false
		for _, t := range module.Types.types {
			found = found || t.Quantity != nil && t.Identity == identity
		}
		if !found {
			return fmt.Errorf("%s names unknown quantity %q", op.Kind, identity)
		}
	}
	return nil
}

// verifyUnitConvert checks unit.convert: one plain numeric carrier operand,
// the proof of that carrier kind, distinct source and target quantities, a
// proven interval for an integer carrier, and the result shape of the kind.
// Rules: rules/compiler/semantic_ir.md — § 20(5)-(6); rules/types/units.md — §§ 28-29.
func verifyUnitConvert(module *Module, op Operation, values map[ValueID]Value) error {
	if err := verifyUnitConversionFacts(module, op); err != nil {
		return err
	}
	if len(op.Operands) != 1 || len(op.Results) == 0 {
		return fmt.Errorf("unit.convert requires one operand")
	}
	operand := values[op.Operands[0]].Type
	carrier, ok := module.Types.Lookup(operand)
	if !ok || unitConversionProofs[carrier.Kind] == "" {
		return fmt.Errorf("unit.convert requires a plain numeric carrier operand")
	}
	facts := op.UnitConversion
	if facts.Proof != unitConversionProofs[carrier.Kind] {
		return fmt.Errorf("unit.convert proof %q does not match carrier %s", facts.Proof, carrier.Name)
	}
	if facts.Source == "" || facts.Target == "" || facts.Source == facts.Target {
		return fmt.Errorf("unit.convert requires distinct source and target quantities")
	}
	if op.Results[0].Type != operand {
		return fmt.Errorf("unit.convert keeps its numeric carrier")
	}
	switch carrier.Kind {
	case TypeInt, TypeUint:
		minimum, okMin := new(big.Int).SetString(facts.Minimum, 10)
		maximum, okMax := new(big.Int).SetString(facts.Maximum, 10)
		if !okMin || !okMax || minimum.Cmp(maximum) > 0 {
			return fmt.Errorf("unit.convert of an integer carrier requires its proven interval")
		}
		if len(op.Results) != 1 {
			return fmt.Errorf("unit.convert of an integer carrier cannot fail")
		}
	case TypeFloat:
		factor, _ := parseUnitRational(facts.Factor)
		offset, _ := parseUnitRational(facts.Offset)
		if len(op.Results) != 1 || !binaryUnitTransform(factor, offset, carrier.BitWidth) {
			return fmt.Errorf("unit.convert of a binary float requires a binary factor or reciprocal and offset and cannot fail")
		}
	default:
		if len(op.Results) != 3 || !typeHasKind(module.Types, op.Results[1].Type, TypeBool) || !isFailureReasonType(module.Types, op.Results[2].Type) {
			return fmt.Errorf("unit.convert of a decimal carrier yields value, failed and reason")
		}
	}
	return nil
}

// verifyUnitToInteger checks unit.to-integer: one plain integer or decimal
// operand, a known rounding kind or exact, a plain integer candidate, a bool
// failed flag and the OutOfRange reason flag, followed by PrecisionLoss only
// for an exact conversion.
// Rules: rules/types/units.md — § 30; rules/compiler/semantic_ir.md — § 20(5)-(6).
func verifyUnitToInteger(module *Module, op Operation, values map[ValueID]Value) error {
	if err := verifyUnitConversionFacts(module, op); err != nil {
		return err
	}
	if len(op.Operands) != 1 {
		return fmt.Errorf("unit.to-integer requires one operand")
	}
	operand := values[op.Operands[0]].Type
	if !isBuiltinIntegerType(module.Types, operand) && !isPlainDecimalType(module.Types, operand) {
		return fmt.Errorf("unit.to-integer requires a plain integer or decimal operand")
	}
	known := op.RoundingMode == unitExactMode
	for _, kind := range floatRoundKindOf {
		known = known || kind == op.RoundingMode
	}
	if !known {
		return fmt.Errorf("unit.to-integer has unknown rounding %q", op.RoundingMode)
	}
	failures := strings.Join(op.ConversionFailures, ",")
	outOfRange, inexact := string(sema.ConversionFailureOutOfRange), string(sema.ConversionFailurePrecisionLoss)
	if failures != outOfRange && (op.RoundingMode != unitExactMode || failures != outOfRange+","+inexact) {
		return fmt.Errorf("unit.to-integer reports OutOfRange, and PrecisionLoss only after it without a rounding mode, got %q", failures)
	}
	if len(op.Results) != 2+len(op.ConversionFailures) || !isBuiltinIntegerType(module.Types, op.Results[0].Type) {
		return fmt.Errorf("unit.to-integer yields a plain integer candidate, failed and one flag per reason")
	}
	for _, flag := range op.Results[1:] {
		if !typeHasKind(module.Types, flag.Type, TypeBool) {
			return fmt.Errorf("unit.to-integer requires bool failure flags")
		}
	}
	return nil
}

// formatUnitConversion prints the plan of a unit conversion operation.
// Rules: rules/compiler/semantic_ir.md — § 20(5).
func formatUnitConversion(op Operation) string {
	facts := op.UnitConversion
	if facts == nil {
		return ""
	}
	parts := []string{"factor=" + facts.Factor, "offset=" + facts.Offset}
	if facts.Proof != "" {
		parts = append(parts, "proof="+facts.Proof)
	}
	if facts.Minimum != "" {
		parts = append(parts, "range="+facts.Minimum+".."+facts.Maximum)
	}
	if facts.Source != "" {
		parts = append(parts, fmt.Sprintf("source=%q", facts.Source))
	}
	if facts.Target != "" {
		parts = append(parts, fmt.Sprintf("target=%q", facts.Target))
	}
	if facts.FixedScale != nil {
		parts = append(parts, fmt.Sprintf("fixed-scale=%d", *facts.FixedScale))
	}
	if op.RoundingMode != "" {
		parts = append(parts, "rounding="+op.RoundingMode, "failures="+strings.Join(op.ConversionFailures, ","))
	}
	return strings.Join(parts, " ")
}
