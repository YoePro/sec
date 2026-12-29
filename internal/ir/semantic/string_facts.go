package semantic

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// P23 string value facts (sec-mlir-dialect_package23.md §§ 8, 32, 36;
// sec_semantic_ir_string_package23.md §§ 2-5, 16-17). They are semantic
// facts, not a physical descriptor: origin, backing, encoding, known extent,
// lifetime and the unit tags of each string operation. Literal payloads are
// module-level plans. The facts are derived from the built operations once,
// after every function is complete, and the verifier checks them against the
// defining operations.

// StringBacking is the storage a string value reads (package23.md § 8).
type StringBacking string

const (
	StringBackingStaticLiteral         StringBacking = "static-literal"
	StringBackingImmutableMaterialized StringBacking = "immutable-materialized"
	StringBackingOtherResolved         StringBacking = "other-resolved"
)

// StringOrigin is the producer of a string value.
type StringOrigin string

const (
	StringOriginLiteral       StringOrigin = "literal"
	StringOriginNamedConvert  StringOrigin = "named-convert"
	StringOriginParameter     StringOrigin = "parameter"
	StringOriginBlockArgument StringOrigin = "block-argument"
	StringOriginCallResult    StringOrigin = "call-result"
	StringOriginStorageLoad   StringOrigin = "storage-load"
	StringOriginStaticLoad    StringOrigin = "static-load"
	StringOriginPlaceRead     StringOrigin = "place-read"
	StringOriginAggregate     StringOrigin = "aggregate-projection"
	StringOriginCopy          StringOrigin = "copy"
	StringOriginMaterialized  StringOrigin = "materialized"
	// StringOriginSubrange shares the backing of its Source value.
	StringOriginSubrange StringOrigin = "subrange"
	// StringOriginView shares the borrowed bytes of a StringView.
	StringOriginView StringOrigin = "view"
)

// StringLifetime is the lifetime dependency of the backing: static literal
// payload lives for the program; materialized backing follows its
// allocation context; any other value inherits its producer's backing.
type StringLifetime string

const (
	StringLifetimeStatic            StringLifetime = "static"
	StringLifetimeAllocationContext StringLifetime = "allocation-context"
	StringLifetimeInherited         StringLifetime = "inherited"
)

// StringEncodingKnownValid is the only encoding fact a string value has:
// every string is valid UTF-8 (types.md § 9.5; package23.md § 11).
const StringEncodingKnownValid = "known-valid"

// StringUnit tags an operand or result of a string operation, so a byte
// count, a rune count and a rune position are never substituted for each
// other even though all are uint (package23.md §§ 5, 8, 14).
type StringUnit string

const (
	StringUnitString       StringUnit = "string"
	StringUnitByteCount    StringUnit = "byte-count"
	StringUnitRuneCount    StringUnit = "rune-count"
	StringUnitRuneIndex    StringUnit = "rune-index"
	StringUnitOrdinalSign  StringUnit = "ordinal-sign"
	StringUnitPredicate    StringUnit = "predicate"
	StringUnitFoundFlag    StringUnit = "found"
	StringUnitByteOffset   StringUnit = "byte-offset"
	StringUnitCodeUnit     StringUnit = "code-unit"
	StringUnitScalar       StringUnit = "scalar"
	stringPlanNoAllocation            = "none"
	stringPlanNoFailure               = "none"
)

// StringLiteralPlan is one distinct static literal payload of the module:
// exact decoded UTF-8 bytes (NUL included), their byte and rune counts and
// the first source location (sec_semantic_ir_string_package23.md § 3).
type StringLiteralPlan struct {
	ID        uint32
	Payload   string
	ByteCount uint64
	RuneCount uint64
	Location  Location
}

// StringValueFacts are the facts of one string-typed value (a builtin string
// or a named string over it) of a function (package23.md § 8).
type StringValueFacts struct {
	Value    ValueID
	Origin   StringOrigin
	Backing  StringBacking
	Encoding string
	Lifetime StringLifetime
	// Literal is the StringLiteralPlan a static-literal backing reads, with
	// its known byte and rune counts; zero otherwise.
	Literal   uint32 `json:",omitempty"`
	ByteCount uint64 `json:",omitempty"`
	RuneCount uint64 `json:",omitempty"`
	// Source is the copied value of a named-convert or copy origin.
	Source   ValueID `json:",omitempty"`
	Location Location
}

// ResolvedStringOperationPlan is the resolved plan of one string value
// operation: its unit tags, no allocation and no failure (package23.md
// §§ 32-33; P23 phase A).
type ResolvedStringOperationPlan struct {
	Result       ValueID
	Kind         OpKind
	OperandUnits []StringUnit
	ResultUnits  []StringUnit
	Allocation   string
	Failure      string
}

// stringOperationUnits gives the unit tags of each string value operation.
var stringOperationUnits = map[OpKind]struct{ operands, results []StringUnit }{
	OpStringByteLength:        {[]StringUnit{StringUnitString}, []StringUnit{StringUnitByteCount}},
	OpStringRuneLength:        {[]StringUnit{StringUnitString}, []StringUnit{StringUnitRuneCount}},
	OpStringEquals:            {[]StringUnit{StringUnitString, StringUnitString}, []StringUnit{StringUnitPredicate}},
	OpStringCompare:           {[]StringUnit{StringUnitString, StringUnitString}, []StringUnit{StringUnitOrdinalSign}},
	OpStringStartsWith:        {[]StringUnit{StringUnitString, StringUnitString}, []StringUnit{StringUnitPredicate}},
	OpStringEndsWith:          {[]StringUnit{StringUnitString, StringUnitString}, []StringUnit{StringUnitPredicate}},
	OpStringContains:          {[]StringUnit{StringUnitString, StringUnitString}, []StringUnit{StringUnitPredicate}},
	OpStringIndexOf:           {[]StringUnit{StringUnitString, StringUnitString, StringUnitRuneIndex}, []StringUnit{StringUnitRuneIndex, StringUnitFoundFlag}},
	OpStringLastIndexOf:       {[]StringUnit{StringUnitString, StringUnitString}, []StringUnit{StringUnitRuneIndex, StringUnitFoundFlag}},
	OpStringByteAt:            {[]StringUnit{StringUnitString, StringUnitByteOffset}, []StringUnit{StringUnitFoundFlag, StringUnitCodeUnit, StringUnitByteOffset}},
	OpStringDecodeNext:        {[]StringUnit{StringUnitString, StringUnitByteOffset}, []StringUnit{StringUnitFoundFlag, StringUnitScalar, StringUnitByteOffset}},
	OpStringSubrangeUnchecked: {[]StringUnit{StringUnitString, StringUnitByteOffset, StringUnitByteOffset}, []StringUnit{StringUnitString}},
}

// stringProducerOrigins classifies the operations that may define a string
// value other than a literal, a named conversion or a copy.
var stringProducerOrigins = map[OpKind]StringOrigin{
	OpDirectCall:         StringOriginCallResult,
	OpForeignCall:        StringOriginCallResult,
	OpStorageLoad:        StringOriginStorageLoad,
	OpStaticLoad:         StringOriginStaticLoad,
	OpPlaceRead:          StringOriginPlaceRead,
	OpStructExtractField: StringOriginAggregate,
	OpStructSpreadFields: StringOriginAggregate,
	OpArrayExtract:       StringOriginAggregate,
	OpUnionUnwrapPayload: StringOriginAggregate,
	OpUnionUnwrapField:   StringOriginAggregate,
	OpResultUnwrapOk:     StringOriginAggregate,
	OpResultUnwrapErr:    StringOriginAggregate,
	// A closure environment holds the string like a field does.
	OpCallableCapture: StringOriginAggregate,
	// The declared string value inside a string-backed enum.
	OpEnumToString:            StringOriginAggregate,
	OpOwnCopy:                 StringOriginCopy,
	OpOwnMove:                 StringOriginCopy,
	OpOwnCopyFromPlace:        StringOriginPlaceRead,
	OpOwnMoveFromPlace:        StringOriginPlaceRead,
	OpDynamicArrayRemoveAt:    StringOriginPlaceRead,
	OpStringMaterialize:       StringOriginMaterialized,
	OpStringSubrangeUnchecked: StringOriginSubrange,
	OpStringViewText:          StringOriginView,
}

// isStringValueTypeID reports builtin string or a named chain over it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32.
func isStringValueTypeID(types *TypeTable, id TypeID) bool {
	typ, ok := types.Lookup(integerCarrierOf(types, id))
	return ok && typ.Kind == TypeString && typ.Name == "string"
}

// isStringValueOperation reports the string value operations that carry a
// ResolvedStringOperationPlan; rune-len over a StringView Place does not.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32.
func isStringValueOperation(types *TypeTable, op Operation, values map[ValueID]Value) bool {
	if _, ok := stringOperationUnits[op.Kind]; !ok || len(op.Results) == 0 {
		return false
	}
	return op.Kind != OpStringRuneLength || stringValueOperand(types, op, values)
}

// DeriveStringFacts records the literal plans of the module and the value
// facts and operation plans of every function body. Build calls it once
// after every function is complete; a module constructed another way calls
// it before Verify.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32;
// rules/mlir/semantic-ir/sec_semantic_ir_string_package23.md — §§ 2-5.
func DeriveStringFacts(module *Module) {
	module.StringLiterals = nil
	literals := map[string]uint32{}
	for _, fn := range module.Functions {
		fn.StringValues, fn.StringOperations = nil, nil
		values := stringFunctionValues(fn)
		facts := map[ValueID]StringValueFacts{}
		inherited := func(value Value, origin StringOrigin) StringValueFacts {
			return StringValueFacts{Value: value.ID, Origin: origin, Backing: StringBackingOtherResolved, Encoding: StringEncodingKnownValid, Lifetime: StringLifetimeInherited, Location: value.Location}
		}
		record := func(fact StringValueFacts) {
			facts[fact.Value] = fact
			fn.StringValues = append(fn.StringValues, fact)
		}
		for _, parameter := range fn.Parameters {
			if isStringValueTypeID(module.Types, parameter.Value.Type) {
				record(inherited(parameter.Value, StringOriginParameter))
			}
		}
		for _, block := range fn.Blocks {
			for _, parameter := range block.Parameters {
				if isStringValueTypeID(module.Types, parameter.Type) {
					if _, done := facts[parameter.ID]; !done {
						record(inherited(parameter, StringOriginBlockArgument))
					}
				}
			}
			for _, op := range block.Operations {
				if isStringValueOperation(module.Types, op, values) {
					units := stringOperationUnits[op.Kind]
					fn.StringOperations = append(fn.StringOperations, ResolvedStringOperationPlan{
						Result: op.Results[0].ID, Kind: op.Kind, OperandUnits: units.operands, ResultUnits: units.results,
						Allocation: stringPlanNoAllocation, Failure: stringPlanNoFailure,
					})
				}
				for _, result := range op.Results {
					if !isStringValueTypeID(module.Types, result.Type) {
						continue
					}
					switch {
					case op.Kind == OpConstString:
						id, known := literals[op.String]
						if !known {
							id = uint32(len(module.StringLiterals) + 1)
							literals[op.String] = id
							module.StringLiterals = append(module.StringLiterals, StringLiteralPlan{
								ID: id, Payload: op.String, ByteCount: uint64(len(op.String)),
								RuneCount: uint64(utf8.RuneCountInString(op.String)), Location: op.Location,
							})
						}
						plan := module.StringLiterals[id-1]
						record(StringValueFacts{Value: result.ID, Origin: StringOriginLiteral, Backing: StringBackingStaticLiteral, Encoding: StringEncodingKnownValid,
							Lifetime: StringLifetimeStatic, Literal: id, ByteCount: plan.ByteCount, RuneCount: plan.RuneCount, Location: result.Location})
					case (op.Kind == OpNamedConvert || op.Kind == OpNamedConstructValidated) && len(op.Operands) == 1:
						fact := inherited(result, StringOriginNamedConvert)
						if source, ok := facts[op.Operands[0]]; ok {
							fact.Backing, fact.Lifetime, fact.Literal = source.Backing, source.Lifetime, source.Literal
							fact.ByteCount, fact.RuneCount = source.ByteCount, source.RuneCount
						}
						fact.Source = op.Operands[0]
						record(fact)
					case stringProducerOrigins[op.Kind] == StringOriginMaterialized:
						fact := inherited(result, StringOriginMaterialized)
						fact.Backing, fact.Lifetime = StringBackingImmutableMaterialized, StringLifetimeAllocationContext
						record(fact)
					case stringProducerOrigins[op.Kind] != "":
						fact := inherited(result, stringProducerOrigins[op.Kind])
						if fact.Origin == StringOriginSubrange || (fact.Origin == StringOriginCopy && len(op.Operands) == 1) {
							fact.Source = op.Operands[0]
						}
						record(fact)
					default:
						// An unclassified producer gets no facts; the verifier
						// names it.
					}
				}
			}
		}
	}
}

// stringFunctionValues indexes every value a function defines.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32.
func stringFunctionValues(fn *Function) map[ValueID]Value {
	values := map[ValueID]Value{}
	for _, parameter := range fn.Parameters {
		values[parameter.Value.ID] = parameter.Value
	}
	for _, block := range fn.Blocks {
		for _, parameter := range block.Parameters {
			values[parameter.ID] = parameter
		}
		for _, op := range block.Operations {
			for _, result := range op.Results {
				values[result.ID] = result
			}
		}
	}
	return values
}

// verifyStringFacts checks the literal plans and, per function, that every
// string value has exactly one fact consistent with its defining operation
// (origin, backing, lifetime, known extent, literal payload) and every string
// value operation exactly one plan with its kind's unit tags and no
// allocation or failure.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32, 36;
// rules/mlir/semantic-ir/sec_semantic_ir_string_package23.md — §§ 3, 5, 16.
func verifyStringFacts(module *Module) error {
	payloads := map[string]bool{}
	for index, plan := range module.StringLiterals {
		if plan.ID != uint32(index+1) || payloads[plan.Payload] {
			return fmt.Errorf("string literal plan %d is not the next distinct payload", plan.ID)
		}
		payloads[plan.Payload] = true
		if !utf8.ValidString(plan.Payload) {
			return fmt.Errorf("string literal plan %d payload is not valid UTF-8", plan.ID)
		}
		if plan.ByteCount != uint64(len(plan.Payload)) || plan.RuneCount != uint64(utf8.RuneCountInString(plan.Payload)) {
			return fmt.Errorf("string literal plan %d byte or rune count does not match its payload", plan.ID)
		}
	}
	used := map[uint32]bool{}
	for _, fn := range module.Functions {
		if err := verifyFunctionStringFacts(module, fn, used); err != nil {
			return fmt.Errorf("function %s: %w", fn.ID, err)
		}
	}
	for _, plan := range module.StringLiterals {
		if !used[plan.ID] {
			return fmt.Errorf("string literal plan %d is not read by any literal", plan.ID)
		}
	}
	return nil
}

// verifyFunctionStringFacts checks one function's value facts and plans.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32, 36.
func verifyFunctionStringFacts(module *Module, fn *Function, used map[uint32]bool) error {
	if err := verifyStringViewTextUses(fn); err != nil {
		return err
	}
	values := stringFunctionValues(fn)
	facts := map[ValueID]StringValueFacts{}
	for _, fact := range fn.StringValues {
		value, ok := values[fact.Value]
		if !ok || !isStringValueTypeID(module.Types, value.Type) {
			return fmt.Errorf("string facts for %%%d, which is not a string value", fact.Value)
		}
		if _, duplicate := facts[fact.Value]; duplicate {
			return fmt.Errorf("duplicate string facts for %%%d", fact.Value)
		}
		if fact.Encoding != StringEncodingKnownValid {
			return fmt.Errorf("string %%%d has no known-valid UTF-8 fact", fact.Value)
		}
		if (fact.Backing == StringBackingStaticLiteral) != (fact.Lifetime == StringLifetimeStatic) ||
			(fact.Backing == StringBackingImmutableMaterialized) != (fact.Lifetime == StringLifetimeAllocationContext) {
			return fmt.Errorf("string %%%d lifetime %s does not follow its %s backing", fact.Value, fact.Lifetime, fact.Backing)
		}
		if (fact.Literal != 0) != (fact.Backing == StringBackingStaticLiteral) {
			return fmt.Errorf("string %%%d literal plan does not match its %s backing", fact.Value, fact.Backing)
		}
		if fact.Literal != 0 {
			if int(fact.Literal) > len(module.StringLiterals) {
				return fmt.Errorf("string %%%d reads unknown literal plan %d", fact.Value, fact.Literal)
			}
			plan := module.StringLiterals[fact.Literal-1]
			if fact.ByteCount != plan.ByteCount || fact.RuneCount != plan.RuneCount {
				return fmt.Errorf("string %%%d known extent differs from literal plan %d", fact.Value, fact.Literal)
			}
		} else if fact.ByteCount != 0 || fact.RuneCount != 0 {
			return fmt.Errorf("string %%%d claims a known extent without a literal backing", fact.Value)
		}
		facts[fact.Value] = fact
	}
	expectOrigin := func(value Value, origin StringOrigin) (StringValueFacts, error) {
		fact, ok := facts[value.ID]
		if !ok {
			return fact, fmt.Errorf("string value %%%d has no string facts", value.ID)
		}
		if fact.Origin != origin {
			return fact, fmt.Errorf("string %%%d origin %s, want %s", value.ID, fact.Origin, origin)
		}
		return fact, nil
	}
	for _, parameter := range fn.Parameters {
		if isStringValueTypeID(module.Types, parameter.Value.Type) {
			if fact, err := expectOrigin(parameter.Value, StringOriginParameter); err != nil {
				return err
			} else if fact.Backing != StringBackingOtherResolved {
				return fmt.Errorf("string parameter %%%d claims a %s backing", fact.Value, fact.Backing)
			}
		}
	}
	plans := map[ValueID]ResolvedStringOperationPlan{}
	for _, plan := range fn.StringOperations {
		if _, duplicate := plans[plan.Result]; duplicate {
			return fmt.Errorf("duplicate string operation plan for %%%d", plan.Result)
		}
		plans[plan.Result] = plan
	}
	planned := 0
	for _, block := range fn.Blocks {
		for _, parameter := range block.Parameters {
			if isStringValueTypeID(module.Types, parameter.Type) {
				if _, ok := facts[parameter.ID]; !ok {
					return fmt.Errorf("string block argument %%%d has no string facts", parameter.ID)
				}
			}
		}
		for _, op := range block.Operations {
			if isStringValueOperation(module.Types, op, values) {
				planned++
				if err := verifyStringOperationPlan(op, plans[op.Results[0].ID]); err != nil {
					return err
				}
			}
			for _, result := range op.Results {
				if !isStringValueTypeID(module.Types, result.Type) {
					continue
				}
				switch {
				case op.Kind == OpConstString:
					fact, err := expectOrigin(result, StringOriginLiteral)
					if err != nil {
						return err
					}
					if fact.Literal == 0 || module.StringLiterals[fact.Literal-1].Payload != op.String {
						return fmt.Errorf("string literal %%%d does not read its own payload plan", result.ID)
					}
					used[fact.Literal] = true
				case op.Kind == OpNamedConvert || op.Kind == OpNamedConstructValidated:
					fact, err := expectOrigin(result, StringOriginNamedConvert)
					if err != nil {
						return err
					}
					source, ok := facts[op.Operands[0]]
					if fact.Source != op.Operands[0] || !ok || source.Backing != fact.Backing || source.Lifetime != fact.Lifetime ||
						source.Literal != fact.Literal || source.ByteCount != fact.ByteCount || source.RuneCount != fact.RuneCount {
						return fmt.Errorf("named string %%%d must keep the backing, lifetime and extent of %%%d", result.ID, op.Operands[0])
					}
				default:
					origin, known := stringProducerOrigins[op.Kind]
					if !known {
						return fmt.Errorf("string value %%%d has an unclassified producer %s", result.ID, op.Kind)
					}
					fact, err := expectOrigin(result, origin)
					if err != nil {
						return err
					}
					want := StringBackingOtherResolved
					if origin == StringOriginMaterialized {
						want = StringBackingImmutableMaterialized
					}
					if origin == StringOriginSubrange && fact.Source != op.Operands[0] {
						return fmt.Errorf("string subrange %%%d must name the backing source %%%d", result.ID, op.Operands[0])
					}
					if fact.Backing != want {
						return fmt.Errorf("string %%%d from %s claims a %s backing", result.ID, op.Kind, fact.Backing)
					}
				}
			}
		}
	}
	if planned != len(plans) {
		return fmt.Errorf("string operation plans do not match the string operations")
	}
	return nil
}

// verifyStringOperationPlan checks one operation's plan against its kind.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32, 36.
func verifyStringOperationPlan(op Operation, plan ResolvedStringOperationPlan) error {
	units := stringOperationUnits[op.Kind]
	if plan.Kind != op.Kind || plan.Result != op.Results[0].ID {
		return fmt.Errorf("%s %%%d has no matching string operation plan", op.Kind, op.Results[0].ID)
	}
	if !sameStringUnits(plan.OperandUnits, units.operands) || !sameStringUnits(plan.ResultUnits, units.results) ||
		len(plan.OperandUnits) != len(op.Operands) || len(plan.ResultUnits) != len(op.Results) {
		return fmt.Errorf("%s %%%d unit tags differ from its kind", op.Kind, op.Results[0].ID)
	}
	if plan.Allocation != stringPlanNoAllocation || plan.Failure != stringPlanNoFailure {
		return fmt.Errorf("%s %%%d must neither allocate nor fail", op.Kind, op.Results[0].ID)
	}
	return nil
}

// sameStringUnits compares two unit-tag lists element by element.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32, 36.
func sameStringUnits(left, right []StringUnit) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// formatStringLiterals prints the literal plans in identity order with the
// exact payload quoted, never a physical pointer.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_string_package23.md — § 17.
func formatStringLiterals(out *strings.Builder, plans []StringLiteralPlan) {
	if len(plans) == 0 {
		return
	}
	out.WriteString("\n  string-literals {\n")
	for _, plan := range plans {
		fmt.Fprintf(out, "    #%d %q bytes=%d runes=%d\n", plan.ID, plan.Payload, plan.ByteCount, plan.RuneCount)
	}
	out.WriteString("  }\n")
}

// formatStringFacts prints a function's string value facts and operation
// plans in derivation order.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_string_package23.md — § 17.
func formatStringFacts(out *strings.Builder, fn *Function) {
	if len(fn.StringValues) == 0 && len(fn.StringOperations) == 0 {
		return
	}
	out.WriteString("    string-facts {\n")
	for _, fact := range fn.StringValues {
		fmt.Fprintf(out, "      %%%d origin=%s backing=%s lifetime=%s encoding=%s", fact.Value, fact.Origin, fact.Backing, fact.Lifetime, fact.Encoding)
		if fact.Literal != 0 {
			fmt.Fprintf(out, " literal=#%d bytes=%d runes=%d", fact.Literal, fact.ByteCount, fact.RuneCount)
		}
		if fact.Origin == StringOriginNamedConvert || fact.Origin == StringOriginCopy || fact.Origin == StringOriginSubrange {
			fmt.Fprintf(out, " source=%%%d", fact.Source)
		}
		out.WriteByte('\n')
	}
	for _, plan := range fn.StringOperations {
		effect := "read-only"
		if plan.Allocation != stringPlanNoAllocation || plan.Failure != stringPlanNoFailure {
			effect = "allocation:" + plan.Allocation + ",failure:" + plan.Failure
		}
		fmt.Fprintf(out, "      plan %%%d %s operands=(%s) results=(%s) effect=%s\n", plan.Result, plan.Kind,
			joinStringUnits(plan.OperandUnits), joinStringUnits(plan.ResultUnits), effect)
	}
	out.WriteString("    }\n")
}

// joinStringUnits prints unit tags as a comma-separated list.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_string_package23.md — § 17.
func joinStringUnits(units []StringUnit) string {
	parts := make([]string, len(units))
	for index, unit := range units {
		parts[index] = string(unit)
	}
	return strings.Join(parts, ", ")
}
