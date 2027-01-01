package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildIntegerConversion lowers an explicit built-in integer conversion that
// Sema proved exact to one numeric.convert-exact operation; the argument is
// built in its own source type, so no implicit shaping hides a narrowing.
// A conversion that can fail is the checked form under a failure-set try:
// numeric.convert-checked yields a candidate and a failed flag, the failure
// edge routes ConversionError.OutOfRange and only the success edge consumes
// the candidate (package20.md §§ 48–54, 71).
//
// Rules:
//   - rules/types/types.md — "Explicit conversions"
//   - rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 44, 60–63
func (fb *functionBuilder) buildIntegerConversion(call *ast.CallExpression, conversion sema.ResolvedIntegerConversion) (builtValue, error) {
	exact := conversion.Exact && conversion.Proof.Proven()
	point, protected := fb.failurePoint(call)
	if !exact && !protected {
		return builtValue{}, fb.unsupported("checked integer conversion "+conversion.SourceType.Name+" to "+conversion.TargetType.Name+" (needs try)", call.Token)
	}
	if exact && protected {
		// The relation can fail but this target's proof shows the value
		// fits: the point has no failure edge.
		fb.failures.routed[call] = true
	}
	if !exact {
		candidate, err := fb.buildCheckedIntegerConversion(call, conversion, point)
		if err != nil {
			return builtValue{}, err
		}
		return fb.namedConversionTarget(call, conversion, candidate)
	}
	sourceType, err := fb.owner.internType(conversion.SourceType)
	if err != nil {
		return builtValue{}, err
	}
	targetType, err := fb.owner.internType(conversion.TargetType)
	if err != nil {
		return builtValue{}, err
	}
	value, err := fb.integerConversionOperand(call, conversion, sourceType)
	if err != nil {
		return builtValue{}, err
	}
	if value.typ != targetType {
		value = fb.result(Operation{Kind: OpNumericConvertExact, Operands: []ValueID{value.id}, ConversionProof: conversionProofOf(conversion.Proof), Location: location(call.Token)}, targetType)
	}
	return fb.namedConversionTarget(call, conversion, value)
}

// integerConversionOperand evaluates the argument once in its own source
// type; a named source first gives up its nominal identity, so the numeric
// conversion sees only the carrier.
//
// Rules:
//   - rules/types/types.md — § 22.1 named types, § 25 "Explicit conversions"
//   - rules/compiler/semantic_ir.md — §§ 7(4), 59(2)–(3)
func (fb *functionBuilder) integerConversionOperand(call *ast.CallExpression, conversion sema.ResolvedIntegerConversion, carrier TypeID) (builtValue, error) {
	if conversion.NamedSource == nil {
		return fb.buildExpr(call.Arguments[0], carrier)
	}
	named, err := fb.owner.internType(*conversion.NamedSource)
	if err != nil {
		return builtValue{}, err
	}
	value, err := fb.buildExpr(call.Arguments[0], named)
	if err != nil || value.typ == carrier {
		return value, err
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(call.Token)}, carrier), nil
}

// namedConversionTarget gives the converted carrier the nominal identity of an
// unconstrained named target.
//
// Rules:
//   - rules/types/types.md — § 22.1 named types, § 25 "Explicit conversions"
//   - rules/compiler/semantic_ir.md — §§ 7(4), 59(2)–(3)
func (fb *functionBuilder) namedConversionTarget(call *ast.CallExpression, conversion sema.ResolvedIntegerConversion, value builtValue) (builtValue, error) {
	if conversion.NamedTarget == nil {
		return value, nil
	}
	named, err := fb.owner.internType(*conversion.NamedTarget)
	if err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(call.Token)}, named), nil
}

// buildNamedConversion lowers `Meters(1)` or `int(distance)`: the operand keeps
// its value and named.convert gives it the target's nominal identity. The
// carrier is unchanged, so no check exists (semantic_ir.md §§ 7(4), 59(2)–(3)).
func (fb *functionBuilder) buildNamedConversion(call *ast.CallExpression, conversion sema.ResolvedNamedConversion) (builtValue, error) {
	sourceType, err := fb.owner.internType(conversion.SourceType)
	if err != nil {
		return builtValue{}, err
	}
	targetType, err := fb.owner.internType(conversion.TargetType)
	if err != nil {
		return builtValue{}, err
	}
	value, err := fb.buildExpr(call.Arguments[0], sourceType)
	if err != nil {
		return builtValue{}, err
	}
	if value.typ == targetType {
		return value, nil
	}
	if conversion.TargetType.Kind == sema.FunctionType {
		return fb.nameCallable(value, targetType, call.Token)
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(call.Token)}, targetType), nil
}

// conversionProofOf carries Sema's proof into Semantic IR unchanged.
func conversionProofOf(proof sema.IntegerConversionProof) *ConversionProof {
	return &ConversionProof{Basis: string(proof.Basis), PlanPointerWidthBits: proof.PlanPointerWidthBits}
}

// compilerWideningProof is the proof of the builder's own lossless widening
// into a type wider than every source domain on every plan (for-loop range
// distances into int128/int256).
var compilerWideningProof = ConversionProof{Basis: "compiler-widening"}

// validConversionProof checks a proof's basis and plan compatibility.
func validConversionProof(module *Module, proof *ConversionProof) error {
	if proof == nil {
		return fmt.Errorf("missing exactness proof")
	}
	switch proof.Basis {
	case string(sema.IntegerConversionConstant), string(sema.IntegerConversionSourceDomain),
		string(sema.IntegerConversionClosedEnumDomain), string(sema.IntegerConversionOpenEnumDomain), compilerWideningProof.Basis,
		registerFieldIntervalProof.Basis, numericIdentityProof, numericValueIntervalProof:
	default:
		return fmt.Errorf("unknown exactness proof basis %q", proof.Basis)
	}
	if proof.PlanPointerWidthBits != 0 && proof.PlanPointerWidthBits != module.PointerWidthBits {
		return fmt.Errorf("exactness proof made for a %d-bit plan, module plan is %d-bit", proof.PlanPointerWidthBits, module.PointerWidthBits)
	}
	return nil
}

// OpNumericConvertChecked is P20's NumericConvertCheckedOp for built-in
// integer targets: one operand, a target-typed candidate and a bool failed
// flag; ConversionFailure is the static reason the failure edge maps to
// ConversionError (package20.md §§ 71–72).
const OpNumericConvertChecked OpKind = "numeric.convert-checked"

// buildCheckedIntegerConversion emits the checked conversion, branches on
// its failed flag and routes the ConversionError.OutOfRange variant to the active
// failure-set try; the success edge continues with the candidate.
func (fb *functionBuilder) buildCheckedIntegerConversion(call *ast.CallExpression, conversion sema.ResolvedIntegerConversion, point sema.TryFailurePoint) (builtValue, error) {
	return fb.buildCheckedIntegerConversionOperand(call, conversion, point, func(source TypeID) (builtValue, error) {
		return fb.integerConversionOperand(call, conversion, source)
	})
}

// buildCheckedIntegerConversionOperand shares the checked candidate and failure
// routing with enum conversions, whose operand first exposes its exact carrier.
// The operand is evaluated once, after validating the failure representation.
// Rules: rules/types/types.md — Explicit conversions; rules/declarations/enums.md §12.1;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§48–54,71.
func (fb *functionBuilder) buildCheckedIntegerConversionOperand(call *ast.CallExpression, conversion sema.ResolvedIntegerConversion, point sema.TryFailurePoint, operand func(TypeID) (builtValue, error)) (builtValue, error) {
	failure, checked := fb.owner.analyzer.CheckedConversionOf(call)
	if !checked {
		failure = sema.ConversionFailureOutOfRange
	}
	// A rune target fails with InvalidScalar (outside the Unicode scalar
	// values or a surrogate); every other integer-family target with
	// OutOfRange (types.md § 9.4(8); package20.md § 56).
	if failure != sema.ConversionFailureOutOfRange && !(failure == sema.ConversionFailureInvalidScalar && conversion.TargetType.Kind == sema.RuneType) {
		return builtValue{}, fb.unsupported("checked conversion with "+string(failure)+" failure", call.Token)
	}
	sourceType, err := fb.owner.internType(conversion.SourceType)
	if err != nil {
		return builtValue{}, err
	}
	targetType, err := fb.owner.internType(conversion.TargetType)
	if err != nil {
		return builtValue{}, err
	}
	if !checkedConversionInteger(fb.owner.module, sourceType) || !checkedConversionInteger(fb.owner.module, targetType) {
		return builtValue{}, fb.unsupported("checked conversion between "+conversion.SourceType.Name+" and "+conversion.TargetType.Name, call.Token)
	}
	errorType, variant, err := fb.conversionErrorVariant(call, point, failure)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	value, err := operand(sourceType)
	if err != nil {
		return builtValue{}, err
	}
	loc := location(call.Token)
	candidate := fb.newValue(targetType, OwnershipImmediate, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpNumericConvertChecked, Operands: []ValueID{value.id}, Results: []Value{candidate, failed}, ConversionFailure: string(failure), Location: loc})
	errorBlock, successBlock := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: errorBlock.ID}, {Block: successBlock.ID}}, Location: loc})
	fb.current = errorBlock
	errorValue := fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: variant, Location: loc}, errorType)
	fb.routeFailure(call, errorValue, loc)
	fb.current = successBlock
	return builtValue{id: candidate.ID, typ: targetType}, nil
}

// conversionErrorVariant finds the payload-less ConversionError variant of an
// intrinsic failure: the type is a closed union error (sec/core/error.sec).
// Rules: rules/types/types.md — § 25(11).
func (fb *functionBuilder) conversionErrorVariant(call *ast.CallExpression, point sema.TryFailurePoint, failure sema.ConversionFailureKind) (TypeID, UnionVariantIndex, error) {
	errorType, err := fb.owner.internType(point.ErrorType)
	if err != nil {
		return 0, 0, err
	}
	definition, ok := fb.owner.unionDefinition(errorType)
	if !ok {
		return 0, 0, fb.unsupported("ConversionError union definition", call.Token)
	}
	for index, variant := range definition.Variants {
		if variant.Name == string(failure) && variant.Kind == UnionVariantEmpty {
			return errorType, UnionVariantIndex(index), nil
		}
	}
	return 0, 0, fb.unsupported("ConversionError."+string(failure), call.Token)
}

// checkedConversionInteger reports whether id is an integer-family type a
// checked conversion supports: a built-in signed or unsigned integer, byte,
// char or rune.
func checkedConversionInteger(module *Module, id TypeID) bool {
	typ, ok := module.Types.Lookup(id)
	return ok && (typ.Kind == TypeInt || typ.Kind == TypeUint || typ.Kind == TypeByte || typ.Kind == TypeChar || typ.Kind == TypeRune)
}

func verifyCheckedConversionOperation(module *Module, op Operation, values map[ValueID]Value) error {
	if len(op.ConversionFailures) != 0 {
		return verifyCheckedNumericConversionOperation(module, op, values)
	}
	invalidScalar := op.ConversionFailure == string(sema.ConversionFailureInvalidScalar) && len(op.Results) == 2 && typeHasKind(module.Types, op.Results[0].Type, TypeRune)
	if len(op.Operands) != 1 || len(op.Results) != 2 || op.ConversionFailure != string(sema.ConversionFailureOutOfRange) && !invalidScalar ||
		!checkedConversionInteger(module, values[op.Operands[0]].Type) || !checkedConversionInteger(module, op.Results[0].Type) ||
		!typeHasKind(module.Types, op.Results[1].Type, TypeBool) {
		return fmt.Errorf("invalid numeric.convert-checked")
	}
	return nil
}

// verifyCheckedConversionCandidates requires every use of a checked
// conversion candidate (and of a float.clamp-checked value) to sit where the conversion is known to have
// succeeded: in a block entered only by the false edge of a conditional
// branch on its own failed flag, or dominated by such a block
// (package20.md § 71: the candidate is consumed only on success). Checked
// decimal conversions and decimal.rescale follow the same rule, and their
// reason flags may only be read where the conversion failed
// (package21.md §§ 28, 39).
func verifyCheckedConversionCandidates(fn *Function, dom map[BlockID]map[BlockID]bool) error {
	candidates := map[ValueID]ValueID{}
	kinds := map[ValueID]OpKind{}
	reasons := map[ValueID]ValueID{}
	predecessors := map[BlockID]int{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			// The float form adds reason flags after the failed flag.
			if (op.Kind == OpNumericConvertChecked && len(op.Results) >= 2) || (op.Kind == OpFloatClampChecked && len(op.Results) == 2) ||
				checkedDecimalConversion(op) || op.Kind == OpDecimalRescale && len(op.Results) == 3 {
				candidates[op.Results[0].ID] = op.Results[1].ID
				kinds[op.Results[0].ID] = op.Kind
			}
			if checkedDecimalConversion(op) || op.Kind == OpDecimalRescale && len(op.Results) == 3 {
				for _, reason := range op.Results[2:] {
					reasons[reason.ID] = op.Results[1].ID
					kinds[reason.ID] = op.Kind
				}
			}
			for _, successor := range op.Successors {
				predecessors[successor.Block]++
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	// A branch that forwards a whole (candidate, failed, reason...) tuple to
	// a join block (one tuple per conversion mode) carries the obligation to
	// the join's parameters; the forwarding itself is not a use.
	blocksByID := map[BlockID]*Block{}
	for _, block := range fn.Blocks {
		blocksByID[block.ID] = block
	}
	forwarded := map[ValueID]bool{}
	for pass, changed := 0, true; changed && pass < 4; pass++ {
		changed = false
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind != OpBranch {
					continue
				}
				for _, successor := range op.Successors {
					target := blocksByID[successor.Block]
					if target == nil || len(target.Parameters) != len(successor.Arguments) {
						continue
					}
					position := map[ValueID]int{}
					for index, argument := range successor.Arguments {
						position[argument] = index
					}
					for index, argument := range successor.Arguments {
						parameter := target.Parameters[index].ID
						if failed, ok := candidates[argument]; ok {
							if at, found := position[failed]; found {
								if _, known := candidates[parameter]; !known {
									candidates[parameter], kinds[parameter], changed = target.Parameters[at].ID, kinds[argument], true
								}
								forwarded[argument] = true
							}
						}
						if failed, ok := reasons[argument]; ok {
							if at, found := position[failed]; found {
								if _, known := reasons[parameter]; !known {
									reasons[parameter], kinds[parameter], changed = target.Parameters[at].ID, kinds[argument], true
								}
								forwarded[argument] = true
							}
						}
					}
				}
			}
		}
	}
	successEntries := map[ValueID][]BlockID{}
	failureEntries := map[ValueID][]BlockID{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpCondBranch && len(op.Operands) == 1 && len(op.Successors) == 2 && predecessors[op.Successors[1].Block] == 1 {
				successEntries[op.Operands[0]] = append(successEntries[op.Operands[0]], op.Successors[1].Block)
			}
			if op.Kind == OpCondBranch && len(op.Operands) == 1 && len(op.Successors) == 2 && predecessors[op.Successors[0].Block] == 1 {
				failureEntries[op.Operands[0]] = append(failureEntries[op.Operands[0]], op.Successors[0].Block)
			}
		}
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, operand := range operationOperands(op) {
				if op.Kind == OpBranch && forwarded[operand] {
					continue
				}
				if failed, reason := reasons[operand]; reason {
					onFailure := false
					for _, entry := range failureEntries[failed] {
						if entry == block.ID || dom[block.ID][entry] {
							onFailure = true
						}
					}
					if !onFailure {
						return fmt.Errorf("%s failure reason %%%d read where the conversion did not fail", kinds[operand], operand)
					}
					continue
				}
				failed, candidate := candidates[operand]
				if !candidate {
					continue
				}
				guarded := false
				for _, entry := range successEntries[failed] {
					if entry == block.ID || dom[block.ID][entry] {
						guarded = true
					}
				}
				if !guarded {
					kind := kinds[operand]
					if kind == OpFloatClampChecked {
						kind = OpNumericConvertChecked
					}
					return fmt.Errorf("%s candidate %%%d used where the conversion may have failed", kind, operand)
				}
			}
		}
	}
	return nil
}

// checkedDecimalConversion reports a decimal conversion with failure flags:
// (candidate, failed, reason...).
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 28, 39.
func checkedDecimalConversion(op Operation) bool {
	return (op.Kind == OpDecimalConvert || op.Kind == OpDecimalToInteger || op.Kind == OpDecimalToFloat || op.Kind == OpUnitRound) && len(op.Results) >= 3
}
