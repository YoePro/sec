#ifndef SEC_DIALECT_SEC_OPS_TD
#define SEC_DIALECT_SEC_OPS_TD

include "mlir/IR/OpBase.td"
include "mlir/IR/SymbolInterfaces.td"
include "mlir/Interfaces/SideEffectInterfaces.td"
include "sec/Dialect/Sec/SecDialect.td"
include "sec/Dialect/Sec/SecAttributes.td"

class Sec_Op<string mnemonic, list<Trait> traits = []>
    : Op<Sec_Dialect, mnemonic, traits>;

def Sec_ConstIntOp : Sec_Op<"const.int", [Pure]> {
  let summary = "Exact Sec integer constant";
  let arguments = (ins StrAttr:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ConstBoolOp : Sec_Op<"const.bool", [Pure]> {
  let summary = "Sec boolean constant";
  let arguments = (ins BoolAttr:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// P20 §§ 18, 74: the frontend's canonical binary payload, rounded once from
// the exact source value, travels as `bits`; lowering never reparses the
// lexeme (P20 § 76). An f80 or f128 constant has `wide_bits` instead, its
// pattern in hexadecimal (sec_mlir_dialect_v25.md § 17).
def Sec_ConstFloatOp : Sec_Op<"const.float", [Pure]> {
  let summary = "Exact source spelling of a Sec floating constant";
  let arguments = (ins StrAttr:$lexeme, OptionalAttr<I64Attr>:$bits,
                       OptionalAttr<StrAttr>:$wide_bits);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
  let extraClassDeclaration = [{
    /// The constant's canonical bits in its resolved format, if it has any.
    std::optional<::llvm::APInt> canonicalBits(::mlir::FloatType format);
  }];
}

def Sec_ConstDecimalOp : Sec_Op<"const.decimal", [Pure]> {
  let summary = "Exact Sec decimal constant";
  let arguments = (ins StrAttr:$coefficient, I32Attr:$scale,
                       StrAttr:$lexeme);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ConstStringOp : Sec_Op<"const.string", [Pure]> {
  let summary = "Decoded Sec string constant";
  let arguments = (ins StrAttr:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_StorageDeclareOp : Sec_Op<"storage.declare"> {
  let summary = "Declare one semantic storage identity";
  let results = (outs AnyType:$storage);
  let hasVerifier = 1;
}

def Sec_StorageInitOp : Sec_Op<"storage.init"> {
  let summary = "Initialize semantic storage";
  let arguments = (ins AnyType:$storage, AnyType:$value);
  let hasVerifier = 1;
}

def Sec_StorageLoadOp : Sec_Op<"storage.load", [Pure]> {
  let summary = "Load from semantic storage";
  let arguments = (ins AnyType:$storage);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_StorageStoreOp : Sec_Op<"storage.store"> {
  let summary = "Replace a trivial semantic storage value";
  let arguments = (ins AnyType:$storage, AnyType:$value);
  let hasVerifier = 1;
}

def Sec_CallDirectOp : Sec_Op<"call.direct"> {
  let summary = "Resolved direct Sec call";
  let arguments = (ins FlatSymbolRefAttr:$callee,
                       Variadic<AnyType>:$arguments);
  let results = (outs Variadic<AnyType>:$results);
  let hasVerifier = 1;
}

def Sec_CallForeignOp : Sec_Op<"call.foreign"> {
  let summary = "Resolved foreign Sec call";
  let arguments = (ins FlatSymbolRefAttr:$callee,
                       Variadic<AnyType>:$arguments);
  let results = (outs Variadic<AnyType>:$results);
  let hasVerifier = 1;
}

def Sec_IntUnaryPlusOp : Sec_Op<"int.unary_plus", [Pure]> {
  let summary = "Resolved Sec integer unary plus";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_IntNegCheckedOp : Sec_Op<"int.neg_checked", [Pure]> {
  let summary = "Total checked Sec signed integer negation";
  let arguments = (ins AnyType:$value);
  let results = (outs Variadic<AnyType>:$results);
  let hasVerifier = 1;
}

def Sec_IntBinaryCheckedOp : Sec_Op<"int.binary_checked", [Pure]> {
  let summary = "Total checked Sec integer binary arithmetic";
  let arguments = (ins StrAttr:$kind, AnyType:$left, AnyType:$right);
  let results = (outs Variadic<AnyType>:$results);
  let hasVerifier = 1;
}

def Sec_IntBitNotOp : Sec_Op<"int.bit_not", [Pure]> {
  let summary = "Resolved Sec integer bitwise complement";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_IntBitwiseOp : Sec_Op<"int.bitwise", [Pure]> {
  let summary = "Resolved Sec integer bitwise binary operation";
  let arguments = (ins StrAttr:$kind, AnyType:$left, AnyType:$right);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_IntShiftCheckedOp : Sec_Op<"int.shift_checked", [Pure]> {
  let summary = "Total checked Sec integer shift";
  let arguments = (ins StrAttr:$kind, AnyType:$value, AnyType:$count);
  let results = (outs Variadic<AnyType>:$results);
  let hasVerifier = 1;
}

def Sec_IntCmpOp : Sec_Op<"int.cmp", [Pure]> {
  let summary = "Resolved Sec integer comparison";
  let arguments = (ins StrAttr:$predicate, AnyType:$left, AnyType:$right);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// P20 floating operations (sec-mlir-dialect_package20.md §§ 20–26, 63–65,
// 73, 75, 77), admitted early in schema 11 for float, float32 and float64:
// nearest-even rounding, no fast-math, no failure edge; `rem` is the
// truncation remainder.
def Sec_FloatNegOp : Sec_Op<"float.neg", [Pure]> {
  let summary = "Sec floating negation (toggles the sign, NaN stays NaN)";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_FloatBinaryOp : Sec_Op<"float.binary", [Pure]> {
  let summary = "Sec floating arithmetic: add, sub, mul, div or rem";
  let arguments = (ins StrAttr:$kind, AnyType:$left, AnyType:$right);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_FloatCmpOp : Sec_Op<"float.cmp", [Pure]> {
  let summary = "Sec floating comparison (ordered except ne, NaN-aware)";
  let arguments = (ins StrAttr:$predicate, AnyType:$left, AnyType:$right);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// P21 decimal operators (sec_mlir_dialect_v17.md §§ 3, 6-7; MD-066/MD-067).
// The checked forms yield (candidate, i1 failed, !sec.arithmetic_failure_reason)
// and carry Sema's immutable plan; a rounded quotient is a success.
def Sec_DecimalBinaryCheckedOp : Sec_Op<"decimal.binary_checked", [Pure]> {
  let summary = "Checked exact Sec decimal binary arithmetic";
  let arguments = (ins StrAttr:$kind, I32Attr:$coefficient_bits,
                       StrArrayAttr:$failures, StrAttr:$preferred_scale,
                       StrAttr:$scale_policy, OptionalAttr<StrAttr>:$quotient,
                       OptionalAttr<StrAttr>:$remainder,
                       OptionalAttr<I32Attr>:$fixed_scale,
                       OptionalAttr<I32Attr>:$integer_operand,
                       AnyType:$left, AnyType:$right);
  let results = (outs Variadic<AnyType>:$results);
  let hasVerifier = 1;
}

def Sec_DecimalUnaryOp : Sec_Op<"decimal.unary", [Pure]> {
  let summary = "Checked exact Sec decimal negation";
  let arguments = (ins StrAttr:$kind, I32Attr:$coefficient_bits,
                       StrArrayAttr:$failures, StrAttr:$preferred_scale,
                       StrAttr:$scale_policy,
                       OptionalAttr<I32Attr>:$fixed_scale, AnyType:$value);
  let results = (outs Variadic<AnyType>:$results);
  let hasVerifier = 1;
}

// operators.md section 17(7): the exact widening of a decimal to decimal128
// for a mixed-width operator; the coefficient sign-extends, the scale stays.
def Sec_DecimalWidenOp : Sec_Op<"decimal.widen", [Pure]> {
  let summary = "Exact widening of a Sec decimal to decimal128";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// package21 sections 30-31 (lowering v17 sections 3, 9): the exact
// {coefficient, scale} pair of a decimal, before any physical layout. Only
// --sec-lower-decimal-core creates them, and --sec-lower-decimals
// materializes them as the {iN, i32} carrier. The decimal type, including a
// named or distinct identity, stays on the value.
def Sec_DecimalPartsOp : Sec_Op<"decimal.parts", [Pure]> {
  let summary = "Exact coefficient and scale of a Sec decimal value";
  let arguments = (ins AnyType:$value);
  let results = (outs AnySignlessInteger:$coefficient, I32:$scale);
  let hasVerifier = 1;
}
def Sec_DecimalFromPartsOp : Sec_Op<"decimal.from_parts", [Pure]> {
  let summary = "Sec decimal value of an exact coefficient and scale";
  let arguments = (ins AnySignlessInteger:$coefficient, I32:$scale);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// core-library.md sections 10.1 and 10.4: the signed int32 representation
// scale of a decimal or decimal128 value.
def Sec_DecimalScaleOp : Sec_Op<"decimal.scale", [Pure]> {
  let summary = "Representation scale of a Sec decimal value";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// core-library.md section 10.1 (MD-066 section 2(4)): the exact rescale of
// `try value.Scale = s`. Results: the rescaled value, whether the rescale
// failed, and whether that failure is PrecisionExhausted (otherwise
// PrecisionLoss). It never rounds.
def Sec_DecimalRescaleOp : Sec_Op<"decimal.rescale", [Pure]> {
  let summary = "Exact rescale of a Sec decimal value";
  let arguments = (ins AnyType:$value, AnyType:$scale);
  let results = (outs AnyType:$result, I1:$failed, I1:$exhausted);
  let hasVerifier = 1;
}

// core-library.md §§ 10.2, 10.5: decimal core members of a plain decimal.
// round_to rounds once to an exact requested scale (failed is
// PrecisionExhausted), integral rounds once to a mathematical integer at the
// nearest exact scale to 0, normalize removes exact trailing zeros, and abs
// keeps the scale and fails (OverflowError.Overflow) only for the minimum
// coefficient.
def Sec_DecimalAbsOp : Sec_Op<"decimal.abs", [Pure]> {
  let summary = "Absolute value of a Sec decimal at its own scale";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result, I1:$failed);
  let hasVerifier = 1;
}
def Sec_DecimalRoundToOp : Sec_Op<"decimal.round_to", [Pure]> {
  let summary = "Round a Sec decimal once to an exact requested scale";
  let arguments = (ins StrAttr:$mode, AnyType:$value, AnyType:$scale);
  let results = (outs AnyType:$result, I1:$failed);
  let hasVerifier = 1;
}
def Sec_DecimalIntegralOp : Sec_Op<"decimal.integral", [Pure]> {
  let summary = "Round a Sec decimal once to a mathematical integer";
  let arguments = (ins StrAttr:$mode, AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
def Sec_DecimalNormalizeOp : Sec_Op<"decimal.normalize", [Pure]> {
  let summary = "Remove exact trailing coefficient zeros of a Sec decimal";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
// units.md § 30 (MD-047): T(value, RoundingMode.M) from a decimal or
// decimal128 value rounds exactly once to an integral value by `mode`
// (nearest-even, nearest-away, truncate, away-from-zero, ceiling, floor) and
// converts it to the integer candidate. Results: the candidate, whether the
// conversion failed and the OutOfRange reason (the only failure; a decimal is
// finite and the rounding loses nothing further).
// types.md § 25, package21 § 23: exact explicit conversion of an integer to
// a decimal or decimal128, or between decimal and decimal128. The result is
// the exact value at the nearest exact scale to the source scale (0 for an
// integer). With failures = ["PrecisionLoss"] the flags are (failed,
// PrecisionLoss) and a value whose minimal coefficient does not fit fails;
// with no failures the conversion is proven exact and has no flags. A
// binary-float source converts its exact binary rational: failures are
// ["NonFinite", "PrecisionLoss"] with the flags (failed, NonFinite,
// PrecisionLoss).
def Sec_DecimalConvertOp : Sec_Op<"decimal.convert", [Pure]> {
  let summary = "Exact explicit conversion into a Sec decimal";
  let arguments = (ins StrArrayAttr:$failures, AnyType:$value);
  let results = (outs AnyType:$result, Variadic<I1>:$flags);
  let hasVerifier = 1;
}
// core-library.md section 10.6(2), types.md section 25: a decimal rounded
// once from its exact rational to a binary float. The rounding uses the
// float's precision and subnormals. A rounded value beyond the finite range
// is OutOfRange, never infinity.
//   - failures = ["OutOfRange", "PrecisionLoss"] with nearest-even is the
//     exact float(d).
//   - ["OutOfRange"] is ToFloat*([mode]).
//   - [] is a proven exact conversion without flags.
// The flags are the failed flag and one reason flag per failure.
def Sec_DecimalToFloatOp : Sec_Op<"decimal.to_float", [Pure]> {
  let summary = "Round a Sec decimal once to a binary float";
  let arguments = (ins StrAttr:$mode, StrArrayAttr:$failures, AnyType:$value);
  let results = (outs AnyType:$candidate, Variadic<I1>:$flags);
  let hasVerifier = 1;
}
def Sec_DecimalToIntegerOp : Sec_Op<"decimal.to_integer", [Pure]> {
  let summary = "Round a Sec decimal once and convert it to an integer";
  let arguments = (ins StrAttr:$mode, StrArrayAttr:$failures, AnyType:$value);
  let results = (outs AnyType:$candidate, I1:$failed, Variadic<I1>:$reasons);
  let hasVerifier = 1;
}

// semantic_ir.md § 20(5)-(6), units.md §§ 28-30: explicit unit conversion
// plans on numeric carriers. factor and offset are exact rationals "p" or
// "p/q" of target = source*factor + offset; source and target name the
// quantity types. unit.convert is an implicit conversion Sema proved exact
// (decimal: as value * factor + offset with the decimal operator rules,
// yielding failed and reason); unit.to_integer rounds the exact value once by
// mode and range-checks it against the integer candidate.
def Sec_UnitConvertOp : Sec_Op<"unit.convert", [Pure]> {
  let summary = "Exact implicit unit conversion of a numeric carrier";
  let arguments = (ins StrAttr:$factor, StrAttr:$offset, StrAttr:$proof,
                       OptionalAttr<StrAttr>:$source, OptionalAttr<StrAttr>:$target,
                       AnyType:$value);
  let results = (outs AnyType:$result, Variadic<AnyType>:$status);
  let hasVerifier = 1;
}

def Sec_UnitToIntegerOp : Sec_Op<"unit.to_integer", [Pure]> {
  let summary = "Round an exact unit transform once and convert it to an integer";
  let arguments = (ins StrAttr:$factor, StrAttr:$offset, StrAttr:$mode,
                       StrArrayAttr:$failures, OptionalAttr<StrAttr>:$source,
                       OptionalAttr<StrAttr>:$target, AnyType:$value);
  let results = (outs AnyType:$candidate, I1:$failed, Variadic<I1>:$reasons);
  let hasVerifier = 1;
}

// units.md §§ 22.5, 30: the exact value * factor + offset of a numeric
// carrier, rounded at most once into a decimal or binary-float candidate, or
// from a binary float into an integer one. `mode` is a rounding kind, or
// "exact": then an unrepresentable result is PrecisionLoss. The failures are
// NonFinite (a float source, unless the candidate is a float), OutOfRange
// (not for an exact decimal candidate) and PrecisionLoss (exact only), in
// that order, each with its flag after `failed`. A conversion proven to
// succeed has neither failures nor flags. A decimal candidate keeps an exact
// value at the nearest exact scale to the source scale, and otherwise takes
// the finest scale of operators.md § 27.2(2)-(3).
def Sec_UnitRoundOp : Sec_Op<"unit.round", [Pure]> {
  let summary = "Exact unit transform rounded once into another numeric carrier";
  // fixed_scale: the grid of a fixed-scale decimal candidate (contracts.md
  // section 16); without it the finest scale that holds the value is taken.
  let arguments = (ins StrAttr:$factor, StrAttr:$offset, StrAttr:$mode,
                       OptionalAttr<I32Attr>:$fixed_scale,
                       StrArrayAttr:$failures, OptionalAttr<StrAttr>:$source,
                       OptionalAttr<StrAttr>:$target, AnyType:$value);
  let results = (outs AnyType:$candidate, Variadic<I1>:$flags);
  let hasVerifier = 1;
}

def Sec_DecimalCmpOp : Sec_Op<"decimal.cmp", [Pure]> {
  let summary = "Exact Sec decimal comparison of mathematical values";
  // operators.md section 17(9a): integer_operand names a typed builtin
  // integer operand (0 left, 1 right) compared by its exact value.
  let arguments = (ins StrAttr:$predicate, OptionalAttr<I32Attr>:$integer_operand,
                       AnyType:$left, AnyType:$right);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// P20 core floating operations (sec-mlir-dialect_package20.md §§ 28–36,
// 66–68, 73): total and allocation-free. minimum/maximum propagate NaN.
def Sec_FloatAbsOp : Sec_Op<"float.abs", [Pure]> {
  let summary = "Sec floating magnitude (clears the sign, NaN stays NaN)";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// P20 FloatToBoolOp (sec-mlir-dialect_package20.md §§ 55, 63, 73): the
// explicit, infallible numeric-to-bool conversion; only ±0 is false, so NaN
// and infinities are true.
def Sec_FloatToBoolOp : Sec_Op<"float.to_bool", [Pure]> {
  let summary = "Sec float-to-bool conversion (value != +0.0, unordered)";
  let arguments = (ins AnyType:$value);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_FloatMinimumOp : Sec_Op<"float.minimum", [Pure]> {
  let summary = "Sec NaN-propagating minimum (Min(-0, +0) is -0)";
  let arguments = (ins AnyType:$left, AnyType:$right);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_FloatMaximumOp : Sec_Op<"float.maximum", [Pure]> {
  let summary = "Sec NaN-propagating maximum (Max(-0, +0) is +0)";
  let arguments = (ins AnyType:$left, AnyType:$right);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_FloatClassifyOp : Sec_Op<"float.classify", [Pure]> {
  let summary = "Sec floating classification: finite, infinite, nan, normal or subnormal";
  let arguments = (ins StrAttr:$kind, AnyType:$value);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_FloatRoundOp : Sec_Op<"float.round", [Pure]> {
  let summary = "Sec integral rounding: floor, ceiling, truncate, nearest-even, nearest-away or away-from-zero";
  let arguments = (ins StrAttr:$kind, AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// FloatClampCheckedOp (§§ 31, 69): the clamped value and a failed flag for
// invalid bounds; failure always maps to RangeError.InvalidRange and the
// value is consumed only on success.
def Sec_FloatClampCheckedOp : Sec_Op<"float.clamp_checked", [Pure]> {
  let summary = "Sec checked floating Clamp with a failed flag for invalid bounds";
  let arguments = (ins AnyType:$value, AnyType:$minimum, AnyType:$maximum);
  let results = (outs AnyType:$result, I1:$failed);
  let hasVerifier = 1;
}

def Sec_FloatPropertyOp : Sec_Op<"float.property", [Pure]> {
  let summary = "Sec floating associated property: min, max, epsilon, infinity, negative-infinity or nan";
  let arguments = (ins StrAttr:$kind);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// P20 NumericConvertExactOp (sec-mlir-dialect_package20.md §§ 44, 63, 73),
// admitted early in schema 11 for built-in integer conversions the frontend
// proved exact; P20 extends it to the float family (MD-104).
def Sec_NumericConvertExactOp : Sec_Op<"numeric.convert_exact", [Pure]> {
  let summary = "Exact, infallible numeric conversion proven before lowering";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// Explicit conversion that changes only nominal identity between a named
// integer and its carrier or another named type over the same carrier
// (dialect v11.41.7; semantic_ir.md sections 7(4), 59(2)).
def Sec_NamedConvertOp : Sec_Op<"named.convert", [Pure]> {
  let summary = "Change the nominal identity of an integer value without changing it";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// P22 schema 18 (dialect v18 §§ 3-4, package22 § 24): ContractCheckOp marks
// the accepted flag of one resolved effective contract of a constrained
// named type. Its predicate is already expanded with ordinary operations
// into `accepted`; the operation fixes the contract identity: target type,
// ContractKind case name, declaring type, public declaration index and the
// effective ordinal that indexes the module's sec.named_contracts entry
// (the immutable predicate plan). The MLIR location is the source location.
// Deliberately not Pure: a check is never folded, merged or dropped before
// --sec-lower-named-contract-predicates.
def Sec_ContractCheckOp : Sec_Op<"contract.check"> {
  let summary = "Accepted flag of one resolved named-type contract predicate";
  let arguments = (ins AnyType:$value, I1:$accepted,
                       TypeAttr:$contract_target, StrAttr:$contract_kind,
                       StrAttr:$contract_origin_type,
                       I64Attr:$contract_declaration_index,
                       I64Attr:$contract_predicate_plan_id,
                       StrAttr:$contract_proof);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// ConstructNamedValidatedOp: nominal construction of a constrained named
// type from its carrier on the edge where every effective contract
// succeeded. contract_sequence lists every effective contract in order as
// {index, kind, proof}; each "runtime-check" entry consumes the next
// `checks` operand, the result of its sec.contract.check.
def Sec_ContractValidatedNamedOp : Sec_Op<"contract.validated_named", [Pure]> {
  let summary = "Nominal construction dominated by every contract check of its type";
  let arguments = (ins AnyType:$value, Variadic<I1>:$checks,
                       ArrayAttr:$contract_sequence);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// P20 NumericConvertCheckedOp (sec-mlir-dialect_package20.md §§ 48–54, 71–72),
// admitted early for built-in integer targets: a target-typed candidate and a
// failed flag; the candidate is consumed only on the success edge and the
// static failure names the ConversionError variant of the failure edge.
//
// The P20 binary-float form names its possible failures, in priority order
// (NonFinite, OutOfRange, PrecisionLoss), in `failures` and adds one mutually
// exclusive reason flag per failure: failed holds exactly when one reason
// does (§§ 41, 56). This is the representation until schema 16 installs the
// dedicated reason type (P20-20).
def Sec_NumericConvertCheckedOp : Sec_Op<"numeric.convert_checked", [Pure]> {
  let summary = "Checked numeric conversion with a candidate, a failed flag and reason flags";
  let arguments = (ins OptionalAttr<StrAttr>:$failure,
                       OptionalAttr<StrArrayAttr>:$failures, AnyType:$value);
  let results = (outs AnyType:$candidate, I1:$failed, Variadic<I1>:$reasons);
  let hasVerifier = 1;
}

def Sec_FailArithmeticOp : Sec_Op<"fail.arithmetic", [Terminator]> {
  let summary = "Deterministic non-returning Sec arithmetic failure";
  let arguments = (ins Variadic<AnyType>:$reasons,
                       OptionalAttr<StrAttr>:$category);
  let hasVerifier = 1;
}

def Sec_UnreachableOp : Sec_Op<"unreachable", [Terminator]> {
  let summary = "Compiler-proven unreachable Sec control-flow path";
  let arguments = (ins StrAttr:$reason);
  let hasVerifier = 1;
}

def Sec_ArithmeticFailureReasonConstantOp
    : Sec_Op<"arithmetic_failure_reason.constant", [Pure]> {
  let summary = "Constant typed arithmetic failure reason";
  let arguments = (ins StrAttr:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ArithmeticErrorFromReasonOp
    : Sec_Op<"arithmetic_error.from_reason", [Pure]> {
  let summary = "Map a non-none reason to core ArithmeticError";
  let arguments = (ins AnyType:$reason);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ResultOkOp : Sec_Op<"result.ok", [Pure]> {
  let summary = "Construct semantic Result success";
  let arguments = (ins Variadic<AnyType>:$payload);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ResultErrOp : Sec_Op<"result.err", [Pure]> {
  let summary = "Construct semantic Result error";
  let arguments = (ins Variadic<AnyType>:$payload);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ResultIsErrOp : Sec_Op<"result.is_err", [Pure]> {
  let summary = "Test whether a semantic Result contains Err";
  let arguments = (ins AnyType:$value);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_ResultUnwrapOkOp : Sec_Op<"result.unwrap_ok", [Pure]> {
  let summary = "Project a Result success on its proven Ok path";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ResultUnwrapErrOp : Sec_Op<"result.unwrap_err", [Pure]> {
  let summary = "Project a Result error on its proven Err path";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_CoreErrorIsVariantOp : Sec_Op<"core_error.is_variant", [Pure]> {
  let summary = "Test a compiler-known core error variant";
  let arguments = (ins StrAttr:$variant, AnyType:$value);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// temporal.md § 3, compiler_known_members.md § 17: one read of the target's
// UTC wall clock for the core-only _now value: the days since 1970-01-01 and
// the nanoseconds since that UTC midnight, in 0 ..< 86400000000000. The read
// and write effects keep every evaluation: it is never folded, removed or
// merged with another read.
def Sec_ClockReadUTCOp : Sec_Op<"clock.read_utc", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Read the target's UTC wall clock once";
  let arguments = (ins);
  let results = (outs AnyType:$epoch_days, AnyType:$nanoseconds);
  let hasVerifier = 1;
}

// MD-062 §§ 7(2), 7(12), 12(8): UnitDimension values that escape
// compile-time evaluation. A constant is the canonical sorted axis mapping;
// comparison is exact structural equality of two mappings, never a hash or a
// pointer identity, and needs no allocation or registry.
def Sec_UnitDimensionConstantOp : Sec_Op<"unit_dimension.constant", [Pure]> {
  let summary = "Canonical normalized unit dimension constant";
  let arguments = (ins ArrayAttr:$axes);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_UnitDimensionCompareOp : Sec_Op<"unit_dimension.compare", [Pure]> {
  let summary = "Exact normalized-dimension equality or inequality";
  let arguments = (ins AnyType:$left, AnyType:$right, StrAttr:$predicate);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_UnitDimensionAxisCountOp : Sec_Op<"unit_dimension.axis_count", [Pure]> {
  let summary = "Number of non-zero axes of a unit dimension";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_UnitDimensionIsDimensionlessOp : Sec_Op<"unit_dimension.is_dimensionless", [Pure]> {
  let summary = "Whether a unit dimension has no axes";
  let arguments = (ins AnyType:$value);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_EnumConstantOp : Sec_Op<"enum.constant", [Pure]> {
  let summary = "Construct one declared Sec enum case";
  let arguments = (ins I32Attr:$caseOrdinal);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_EnumFromIntegerOp : Sec_Op<"enum.from_integer", [Pure]> {
  let summary = "Explicit validated integer-to-enum conversion";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// Whether an integer of the closed enum's carrier is one of its declared
// values (enums.md section 12.3); the true edge admits enum.from_integer.
def Sec_EnumIsDeclaredOp : Sec_Op<"enum.is_declared", [Pure]> {
  let summary = "Test an integer against the declared values of a closed enum";
  let arguments = (ins TypeAttr:$enum_type, AnyType:$value);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_EnumToIntegerOp : Sec_Op<"enum.to_integer", [Pure]> {
  let summary = "Explicit validated enum-to-integer conversion";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// A string-backed enum and its declared string value (enums.md sections
// 12.5-12.6, 19). from_string takes a declared constant, a string on the true
// edge of its enum.is_declared test, or a string the frontend proved to hold
// one of the declared values listed in proven.
def Sec_EnumFromStringOp : Sec_Op<"enum.from_string", [Pure]> {
  let summary = "Admit a declared string value as its enum";
  let arguments = (ins AnyType:$value, OptionalAttr<StrArrayAttr>:$proven);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_EnumToStringOp : Sec_Op<"enum.to_string", [Pure]> {
  let summary = "The declared string value of a string-backed enum";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_EnumCmpOp : Sec_Op<"enum.cmp", [Pure]> {
  let summary = "Same-enum value equality comparison";
  let arguments = (ins StrAttr:$predicate, AnyType:$left, AnyType:$right);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_UnionConstructOp : Sec_Op<"union.construct", [Pure]> {
  let summary = "Construct a high-level union semantic value";
  let arguments = (ins I32Attr:$variant,
                       ArrayAttr:$payloadActions,
                       ArrayAttr:$fieldNames,
                       Variadic<AnyType>:$payloads);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_UnionIsVariantOp : Sec_Op<"union.is_variant", [Pure]> {
  let summary = "Test the active semantic union variant";
  let arguments = (ins I32Attr:$variant, AnyType:$value);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_UnionUnwrapPayloadOp : Sec_Op<"union.unwrap_payload", [Pure]> {
  let summary = "Project a single payload on its proven variant path";
  let arguments = (ins I32Attr:$variant, StrAttr:$payloadAction,
                       AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_UnionUnwrapFieldOp : Sec_Op<"union.unwrap_field", [Pure]> {
  let summary = "Project a named payload field on its proven variant path";
  let arguments = (ins I32Attr:$variant, StrAttr:$field,
                       StrAttr:$payloadAction, AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_StructConstructOp : Sec_Op<"struct.construct", [Pure]> {
  let summary = "Construct a fully initialized high-level Sec struct value";
  let arguments = (ins ArrayAttr:$field_origins, ArrayAttr:$field_actions,
                       Variadic<AnyType>:$fields);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// A C union (dialect v25 § 11): the value holds `member` at byte 0 and zero in
// every byte the member does not cover.
def Sec_ForeignUnionConstructOp : Sec_Op<"foreign_union.construct", [Pure]> {
  let summary = "Construct a C union value from one of its members";
  let arguments = (ins I32Attr:$field, AnyType:$member);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_StructSpreadFieldsOp : Sec_Op<"struct.spread_fields", [Pure]> {
  let summary = "Project every stored field from one evaluated struct source";
  let arguments = (ins ArrayAttr:$actions, AnyType:$source);
  let results = (outs Variadic<AnyType>:$fields);
  let hasVerifier = 1;
}

def Sec_StructExtractOp : Sec_Op<"struct.extract", [Pure]> {
  let summary = "Project one resolved stored field from a Sec struct";
  let arguments = (ins I32Attr:$field, StrAttr:$action, AnyType:$source);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_StructReplaceFieldOp : Sec_Op<"struct.replace_field", [Pure]> {
  let summary = "Functionally replace one resolved field in a trivial Sec struct";
  let arguments = (ins I32Attr:$field, AnyType:$source, AnyType:$replacement);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ArrayConstructOp : Sec_Op<"array.construct", [Pure]> {
  let summary = "Construct a fixed Sec array from compact ordered segments";
  let arguments = (ins ArrayAttr:$segment_kinds,
                       ArrayAttr:$segment_lengths,
                       ArrayAttr:$segment_actions,
                       Variadic<AnyType>:$segments);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// Without an operand every element's default follows from its representation.
// The template form consumes the one built default of a non-trivial element
// whose default is not representation-implied (a range, membership, explicit
// or enum default, or an empty owning array inside); every element is
// constructed from it in increasing index order. Defaults neither allocate
// nor acquire resources (default_values.md §§ 37, 49); an element containing
// an Arena has no template form (§ 65B(3)).
def Sec_ArrayDefaultOp : Sec_Op<"array.default", [Pure]> {
  let summary = "Construct the canonical semantic default of a fixed Sec array";
  let arguments = (ins Optional<AnyType>:$element_default);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// Contextual fill(value): every element is a trivial copy of the operand.
def Sec_ArrayFillOp : Sec_Op<"array.fill", [Pure]> {
  let summary = "Construct a fixed Sec array by copying one value into every element";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ArrayLenOp : Sec_Op<"array.len", [Pure]> {
  let summary = "Return the exact compile-time length of a fixed Sec array";
  let arguments = (ins AnyType:$array);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ArrayIndexInBoundsOp : Sec_Op<"array.index_in_bounds", [Pure]> {
  let summary = "Test a resolved integer index against fixed Sec array bounds";
  let arguments = (ins BoolAttr:$index_signed, AnyType:$array,
                       AnyType:$index);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_ArrayExtractOp : Sec_Op<"array.extract", [Pure]> {
  let summary = "Copy one proven or guarded trivial fixed-array element";
  let arguments = (ins StrAttr:$bounds_kind, StrAttr:$bounds_proof,
                       StrAttr:$action, AnyType:$array, AnyType:$index);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_ArrayReplaceOp : Sec_Op<"array.replace", [Pure]> {
  let summary = "Functionally replace one proven or guarded fixed-array element";
  let arguments = (ins StrAttr:$bounds_kind, StrAttr:$bounds_proof,
                       AnyType:$array, AnyType:$index, AnyType:$new_value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// Canonical panic.bounds; schema 12 adds slice-index/slice-range provenance.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v12.md section 23.
def Sec_FailBoundsOp : Sec_Op<"fail.bounds", [Terminator]> {
  let summary = "Deterministic non-returning Sec array or slice bounds failure";
  let hasVerifier = 1;
}

// ---------------------------------------------------------------------------
// Schema 11 (SEC-MLIR-P15): compiler-internal Places and direct safe
// references. Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v11.md
// sections 6-29; rules/mlir/packages/sec-mlir-dialect_package15.md
// sections 63-82. Address stability replaces the withdrawn relocation class
// (package15.md section 28 revised 2026-10-03, storage.md section 14).
// Guard dominance, borrow semantics and escapes are checked by the
// --sec-verify-places, --sec-verify-reference-guards and
// --sec-verify-borrow-semantics passes.

defvar Sec_PlaceRootMetadata = (ins I32Attr:$place_root_id,
                                    I32Attr:$storage_identity,
                                    StrAttr:$address_space);

defvar Sec_ReferenceMetadata = (ins I32Attr:$borrow_id,
                                    I32Attr:$lifetime_id,
                                    StrAttr:$validity_policy,
                                    OptionalAttr<StrAttr>:$validity_proof,
                                    OptionalAttr<I32Attr>:$invalidation_domain,
                                    OptionalAttr<I32Attr>:$epoch_dependency,
                                    StrAttr:$address_stability,
                                    StrAttr:$provenance,
                                    OptionalAttr<I32Attr>:$source_borrow);

def Sec_PlaceValueOp : Sec_Op<"place.value", [Pure]> {
  let summary = "Read-only Place root over an immutable SSA value";
  let arguments = !con(Sec_PlaceRootMetadata, (ins AnyType:$value));
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

def Sec_PlaceStorageOp : Sec_Op<"place.storage", [Pure]> {
  let summary = "Place root over address-taken semantic storage";
  let arguments = !con(Sec_PlaceRootMetadata, (ins AnyType:$storage));
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

// Place root over an existing address-taken static (MD-116; dialect
// v11.41.3). It names the sec.static.global by symbol and creates no storage.
def Sec_PlaceStaticOp : Sec_Op<"place.static", [Pure]> {
  let summary = "Place root over address-taken static storage";
  let arguments = !con(Sec_PlaceRootMetadata, (ins FlatSymbolRefAttr:$global));
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

def Sec_PlaceFieldOp : Sec_Op<"place.field", [Pure]> {
  let summary = "Project a stored struct field Place";
  let arguments = (ins I32Attr:$field, AnyType:$base);
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

def Sec_PlaceArrayIndexInBoundsOp : Sec_Op<"place.array_index_in_bounds", [Pure]> {
  let summary = "Test an index against the bounds of a fixed-array Place";
  let arguments = (ins BoolAttr:$index_signed, AnyType:$base, AnyType:$index);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_PlaceArrayElementOp : Sec_Op<"place.array_element", [Pure]> {
  let summary = "Project a proven or guarded fixed-array element Place";
  let arguments = (ins StrAttr:$bounds_kind, StrAttr:$bounds_proof,
                       AnyType:$base, AnyType:$index);
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

def Sec_PlaceUnionPayloadOp : Sec_Op<"place.union_payload", [Pure]> {
  let summary = "Project the payload Place of the active union or Result variant";
  let arguments = (ins I32Attr:$variant, AnyType:$base);
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

def Sec_PlaceDerefOp : Sec_Op<"place.deref", [Pure]> {
  let summary = "Place denoted by a direct safe reference";
  let arguments = (ins AnyType:$reference);
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

def Sec_PlaceReadOp : Sec_Op<"place.read"> {
  let summary = "Copy-trivial read of the value at a Place";
  let arguments = (ins StrAttr:$action, AnyType:$place);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_PlaceWriteOp : Sec_Op<"place.write"> {
  let summary = "Trivial replacement of the value at a read/write Place";
  let arguments = (ins AnyType:$place, AnyType:$value);
  let hasVerifier = 1;
}

def Sec_RefBorrowSharedOp : Sec_Op<"ref.borrow_shared"> {
  let summary = "Borrow a shared direct reference to a Place";
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$place));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

def Sec_RefBorrowMutOp : Sec_Op<"ref.borrow_mut"> {
  let summary = "Borrow an exclusive mutable direct reference to a read/write Place";
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$place));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

def Sec_RefCopySharedOp : Sec_Op<"ref.copy_shared"> {
  let summary = "Copy a shared direct reference value";
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$source));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

def Sec_RefMoveOp : Sec_Op<"ref.move"> {
  let summary = "Move a mutable direct reference value";
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$source));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

def Sec_RefReborrowSharedOp : Sec_Op<"ref.reborrow_shared"> {
  let summary = "Derive a shared reborrow from a reference or a dereferenced sub-Place";
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$source));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

def Sec_RefReborrowMutOp : Sec_Op<"ref.reborrow_mut"> {
  let summary = "Derive a mutable reborrow from mutable authority";
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$source));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

// RawPtr.AsRef and RawPtr.AsRefMut: the only raw-to-safe conversion. The
// validity proof names the unsafe caller's contract; no check is emitted.
// Rules: rules/memory/raw_pointers.md sections 18, 18A.
def Sec_RefFromRawOp : Sec_Op<"ref.from_raw"> {
  let summary = "Form a direct reference from a raw pointer under the unsafe caller's contract";
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$pointer));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

// Schema 12 reuses the direct-reference predicate for shared/mutable slices.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v12.md section 21.
def Sec_RefIsValidOp : Sec_Op<"ref.is_valid"> {
  let summary = "Total abstract runtime-validity predicate of a dynamic-epoch reference";
  let arguments = (ins AnyType:$reference);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

def Sec_RefCompareOp : Sec_Op<"ref.compare", [Pure]> {
  let summary = "Semantic equality of live storage identity and referenced location";
  let arguments = (ins StrAttr:$predicate, AnyType:$lhs, AnyType:$rhs);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// Schema 12 reuses the borrow-end marker for shared/mutable slice holders.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v12.md section 22.
def Sec_RefEndBorrowOp : Sec_Op<"ref.end_borrow"> {
  let summary = "Compile-time semantic end of a borrow";
  let arguments = (ins I32Attr:$borrow_id, I32Attr:$lifetime_id,
                       AnyType:$reference);
  let hasVerifier = 1;
}

// Static-duration storage (semantic_ir.md § 28; static.md): one module-level
// location with an exact compile-time initial value ("true"/"false" for bool,
// an integer string or typed initializer tree otherwise), read and written by
// symbol. Decimal scalar recipes keep the exact pair (sec_mlir_dialect.md §44(3))
// and lower in sec-lower-decimals; other scalar globals use sec-lower-static-storage.
def Sec_StaticGlobalOp : Sec_Op<"static.global", [Symbol]> {
  let summary = "Module-level Sec static storage location";
  let arguments = (ins SymbolNameAttr:$sym_name, TypeAttr:$type,
                       StrAttr:$initial, BoolAttr:$is_mutable);
  let hasVerifier = 1;
}

def Sec_StaticLoadOp : Sec_Op<"static.load"> {
  let summary = "Read a Sec static storage location";
  let arguments = (ins FlatSymbolRefAttr:$global);
  let results = (outs AnyType:$result);
}

def Sec_StaticStoreOp : Sec_Op<"static.store"> {
  let summary = "Write a mutable Sec static storage location";
  let arguments = (ins FlatSymbolRefAttr:$global, AnyType:$value);
}

// Explicit panic, failed assertion or reached checked unreachable: a
// deterministic non-returning failure carrying the registered panic reason
// and the source's static message (semantic_ir.md §§ 55–57). Lowered like the
// other failures to the minimal panic endpoint (MD-101).
def Sec_FailPanicOp : Sec_Op<"fail.panic", [Terminator]> {
  let summary = "Deterministic non-returning explicit Sec panic";
  let arguments = (ins StrAttr:$reason, OptionalAttr<StrAttr>:$message);
  let hasVerifier = 1;
}

// testing.md §§ 33.2, 35.4, 36: one logical event of the enclosing test
// entry, identified by its compact AssertionId; an unexpected-error event
// carries the propagated error value. Never derived from symbol names.
def Sec_TestEventOp : Sec_Op<"test.event"> {
  let summary = "Logical test event of the current test invocation";
  let description = [{
    `assertion` is the compact AssertionId of an assertion, log or
    unexpected-error event. For `subtest-started` and `subtest-finished` it is
    the subtest's compact site id within its test; `subtest-finished` carries
    the child's 8-bit outcome (testing.md §§ 22, 36). An `expect-failed` or
    `require-failed` event of an equality expectation may carry the expected
    and actual values, two scalars or strings of one type (testing.md
    §§ 18.6, 19). The runtime message of an assertion event, or the runtime
    name of a started subtest, is one trailing string (§§ 12-18, 22.3). An
    `unexpected-error` event carries the error identity (an integer value or
    a union error's variant index), optionally followed by that variant's
    scalar payload (testing.md § 10.3).
  }];
  let arguments = (ins StrAttr:$kind, I32Attr:$assertion, Variadic<AnyType>:$value);
  let hasVerifier = 1;
}

def Sec_FailReferenceGenerationOp : Sec_Op<"fail.reference_generation", [Terminator]> {
  let summary = "Deterministic invalid-reference-generation failure";
  let arguments = (ins StrAttr:$reason);
  let hasVerifier = 1;
}

include "sec/Dialect/Sec/SecSliceOps.td"
include "sec/Dialect/Sec/SecOwnershipOps.td"
include "sec/Dialect/Sec/SecDynamicArrayOps.td"
include "sec/Dialect/Sec/SecArenaOps.td"
include "sec/Dialect/Sec/SecLayoutOps.td"
include "sec/Dialect/Sec/SecCallABIOps.td"
include "sec/Dialect/Sec/SecRawPointerOps.td"
include "sec/Dialect/Sec/SecAtomicOps.td"
include "sec/Dialect/Sec/SecInterfaceOps.td"
include "sec/Dialect/Sec/SecCallableOps.td"

// MD-114 §6: pure detached values; no hardware or physical representation.
def Sec_RegisterExtractOp : Sec_Op<"register.extract", [Pure]> {
  let arguments = (ins AnyType:$source);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
def Sec_RegisterUpdateOp : Sec_Op<"register.update", [Pure]> {
  let arguments = (ins AnyType:$source, AnyType:$replacement);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// MD-110 exact detached conversions share MD-114's canonical table.
def Sec_RegisterFromBitsOp : Sec_Op<"register.from_bits", [Pure]> {
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
def Sec_RegisterToBitsOp : Sec_Op<"register.to_bits", [Pure]> {
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
// MD-110 bit-pattern fit predicate; register_type names the destination
// (v11.41.2 amendment, 2026-10-30).
def Sec_RegisterFitsBitsOp : Sec_Op<"register.fits_bits", [Pure]> {
  let arguments = (ins TypeAttr:$register_type, AnyType:$value);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}
// MLIR form of Semantic IR int.bit-extract: x mod 2^width as the smallest
// standard unsigned integer (v11.41.2 amendment, 2026-10-30).
def Sec_IntBitExtractOp : Sec_Op<"int.bit_extract", [Pure]> {
  let arguments = (ins I32Attr:$width, AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
// MD-077 § 19(5): one module-level register.hw.bind root (semantic_ir.md
// § 21(11)). It associates a hardware-instance authority with its resolved
// MD-111 endpoint, resource and region and records the endpoint's domain
// extent and transfer widths; it reads, writes and initializes nothing.
// Address, size and alignment are exact decimal domain values (a domain may
// exceed 64 bits). Admitted from schema 11 (dialect v11.41.5, 2026-10-31).
def Sec_HwBindingOp : Sec_Op<"hw.binding", [Symbol]> {
  let summary = "Sec hardware register binding root";
  let arguments = (ins SymbolNameAttr:$sym_name, I32Attr:$hardware_binding_id,
                       TypeAttr:$instance_type, BoolAttr:$is_mutable,
                       BoolAttr:$alias, StrAttr:$endpoint_id,
                       StrAttr:$hardware_resource_id, StrAttr:$region_id,
                       StrAttr:$endpoint_kind, StrAttr:$domain,
                       StrAttr:$address, StrAttr:$size, StrAttr:$alignment,
                       I64ArrayAttr:$read_widths, I64ArrayAttr:$write_widths);
  let hasVerifier = 1;
}
#endif // SEC_DIALECT_SEC_OPS_TD
