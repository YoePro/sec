package semantic

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"sec/internal/sema"
	"sec/internal/sema/constant"
)

// ContractFact is one effective contract of a constrained named type,
// carried on the nominal Semantic IR type so the verifier can prove every
// constant of that type valid without Sema (contracts.md § 12(1): a
// constrained value is either a compile-time proven constant or the result
// of a checked operation). Numeric bounds, members and divisors are exact
// rationals in big.Rat spelling; a float type shapes them into its carrier
// format like a literal of that type. Text members are the escape-decoded
// strings; Length is a rune or byte count by Kind.
//
// Rules:
//   - rules/types/contracts.md — §§ 6–10, 12(1), 13.1
//   - rules/types/default_values.md — "Named types", "Floating and decimal ranges"
//   - rules/compiler/semantic_ir.md — § 7(4)
type ContractFact struct {
	Kind             string
	DeclarationIndex int             // Effective ordinal retained for legacy fact consumers.
	Origin           *ContractOrigin `json:",omitempty"`
	Min              string          `json:",omitempty"`
	Max              string          `json:",omitempty"`
	Exclusive        bool            `json:",omitempty"`
	Values           []string        `json:",omitempty"`
	Texts            []string        `json:",omitempty"`
	Divisor          string          `json:",omitempty"`
	Length           string          `json:",omitempty"`
}

// namedContractFacts converts the effective contracts of a named type into
// Semantic IR facts. A contract family without a verifiable fact is a named
// boundary instead of a silently trusted constant.
// Rules: rules/types/contracts.md — §§ 6–10, 12(1).
func namedContractFacts(t sema.Type) ([]ContractFact, error) {
	var facts []ContractFact
	for _, contract := range t.Contracts {
		// The effective index is the fact's own position: a decimal Scale
		// clause has no fact (it travels as FixedScale).
		fact := ContractFact{DeclarationIndex: len(facts)}
		switch c := contract.(type) {
		case sema.RangeContract:
			fact.Kind, fact.Exclusive = "Range", c.Exclusive
			low, high := c.ExactMin, c.ExactMax
			if low == nil && c.Min != nil {
				low = new(big.Rat).SetInt(c.Min)
			}
			if high == nil && c.Max != nil {
				high = new(big.Rat).SetInt(c.Max)
			}
			if low == nil && c.MinLexeme != "" || high == nil && c.MaxLexeme != "" {
				return nil, fmt.Errorf("range bound of %s without an exact value", t.Name)
			}
			if low != nil {
				fact.Min = low.RatString()
			}
			if high != nil {
				fact.Max = high.RatString()
			}
		case sema.MembershipContract:
			fact.Kind = "In"
			for _, member := range c.Values {
				switch {
				case member.Aggregate != nil:
					fact.Values = append(fact.Values, aggregateMemberText(member))
				case member.Kind == sema.StringType || member.NominalText:
					fact.Texts = append(fact.Texts, member.String)
				case member.Kind == sema.EnumType:
					value, ok := sema.EnumMemberInteger(t, member)
					if !ok {
						return nil, fmt.Errorf("membership value %s of %s without an integer value", member.Lexeme, t.Name)
					}
					fact.Values = append(fact.Values, value.String())
				case member.Kind == sema.BoolType:
					fact.Values = append(fact.Values, fmt.Sprint(member.Bool))
				case member.Kind == sema.FloatType && member.Exact == nil:
					spelling, ok := nonFiniteMember(member.Lexeme)
					if !ok {
						return nil, fmt.Errorf("membership value %s of %s without an exact value", member.Lexeme, t.Name)
					}
					fact.Values = append(fact.Values, spelling)
				case member.Exact != nil:
					fact.Values = append(fact.Values, member.Exact.RatString())
				case member.Integer != nil:
					fact.Values = append(fact.Values, member.Integer.String())
				default:
					return nil, fmt.Errorf("membership value %s of %s without an exact value", member.Lexeme, t.Name)
				}
			}
		case sema.MultipleOfContract:
			if c.Value == nil || c.Value.Sign() == 0 {
				return nil, fmt.Errorf("multipleOf of %s without a resolved divisor", t.Name)
			}
			fact.Kind, fact.Divisor = "MultipleOf", c.Value.String()
		case sema.LengthContract:
			if c.Value == nil {
				return nil, fmt.Errorf("%s of %s without a resolved length", c.Name, t.Name)
			}
			fact.Kind, fact.Length = c.Name, c.Value.String()
		case sema.MarkerContract:
			fact.Kind = c.Name
		case sema.ScaleContract:
			// The frozen scale travels as FixedScale on the type (MD-049).
			continue
		default:
			return nil, fmt.Errorf("contract %T of %s has no Semantic IR fact", contract, t.Name)
		}
		facts = append(facts, fact)
	}
	return facts, nil
}

// aggregateMemberText writes an array member of a membership list for the text
// and JSON forms; the checks compare the resolved value itself.
// Rules: rules/types/contracts.md — § 5(3); rules/compiler/semantic_ir.md — § 7(4).
func aggregateMemberText(member sema.DefaultConstant) string {
	aggregate := member.Aggregate
	if aggregate == nil {
		switch {
		case member.Kind == sema.StringType:
			return strconv.Quote(member.String)
		case member.Exact != nil:
			return member.Exact.RatString()
		case member.Integer != nil:
			return member.Integer.String()
		case member.Kind == sema.BoolType:
			return fmt.Sprint(member.Bool)
		}
		return member.Lexeme
	}
	var parts []string
	for _, element := range aggregate.Elements {
		parts = append(parts, aggregateMemberText(element))
	}
	if len(aggregate.Elements) != 0 {
		return "[" + strings.Join(parts, ", ") + "]"
	}
	for _, name := range aggregate.Names {
		parts = append(parts, name+": "+aggregateMemberText(aggregate.Fields[name]))
	}
	if aggregate.Payload != nil {
		parts = append(parts, aggregateMemberText(*aggregate.Payload))
	}
	return aggregate.Variant + "{" + strings.Join(parts, ", ") + "}"
}

// nonFiniteMember canonicalizes a float membership spelling of NaN or an
// infinity.
// Rules: rules/types/contracts.md — § 7; rules/library/core-library.md — § 9.4(6).
func nonFiniteMember(lexeme string) (string, bool) {
	text := lexeme
	if dot := strings.LastIndexByte(text, '.'); dot >= 0 {
		text = text[dot+1:]
	}
	negative := strings.HasPrefix(lexeme, "-")
	switch text {
	case "NaN":
		return "NaN", true
	case "Infinity":
		if negative {
			return "-Inf", true
		}
		return "+Inf", true
	case "NegativeInfinity":
		return "-Inf", true
	}
	return "", false
}

// formatContractFacts prints the facts of a named type for the text form.
// Rules: rules/compiler/semantic_ir.md — § 7(4).
func formatContractFacts(facts []ContractFact) string {
	parts := make([]string, 0, len(facts))
	for _, fact := range facts {
		text := fmt.Sprintf("#%d %s", fact.DeclarationIndex, fact.Kind)
		switch {
		case fact.Kind == "Range":
			operator := ".."
			if fact.Exclusive {
				operator = "..<"
			}
			text += " " + fact.Min + operator + fact.Max
		case fact.Kind == "In":
			members := append([]string{}, fact.Values...)
			for _, value := range fact.Texts {
				members = append(members, fmt.Sprintf("%q", value))
			}
			text += " [" + strings.Join(members, ", ") + "]"
		case fact.Divisor != "":
			text += " " + fact.Divisor
		case fact.Length != "":
			text += " " + fact.Length
		}
		parts = append(parts, text)
	}
	return "contracts=[" + strings.Join(parts, "; ") + "]"
}

// isNamedArrayDefault reports the nominal wrapper of a resolved array default.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21.
func isNamedArrayDefault(op Operation) bool {
	return op.Kind == OpNamedConvert && op.DefaultOrigin != nil && op.DefaultOrigin.Kind == sema.ArrayDefault
}

// verifyNamedConstantContracts proves a constant of a constrained named type
// against every contract fact of that type: a constant is the compile-time
// proven form of a constrained value, so a violating one is invalid IR.
// Rules: rules/types/contracts.md — §§ 6–10, 12(1); rules/compiler/semantic_ir.md — § 7(4).
func verifyNamedConstantContracts(module *Module, op Operation) error {
	if len(op.Results) != 1 {
		return nil
	}
	typ, ok := module.Types.Lookup(op.Results[0].Type)
	if !ok || typ.Kind != TypeNamed || len(typ.Contracts) == 0 {
		return nil
	}
	if isNamedArrayDefault(op) {
		// Proved with the constants it is built from (verifyNominalConstruction).
		return nil
	}
	var value constantValue
	switch op.Kind {
	case OpConstInt:
		if op.Integer == nil {
			return nil
		}
		value = constantValue{exact: new(big.Rat).SetInt(op.Integer)}
	case OpConstDecimal:
		if op.Decimal == nil || op.Decimal.Coefficient == nil {
			return nil
		}
		value = decimalContractValue(*op.Decimal)
	case OpConstFloat:
		if op.Float == nil {
			return fmt.Errorf("const.float of constrained %s without canonical bits", typ.Identity)
		}
		number := math.Float64frombits(op.Float.Bits)
		if op.Float.Format == 32 {
			number = float64(math.Float32frombits(uint32(op.Float.Bits)))
		}
		value = constantValue{float: true, format: op.Float.Format, number: number}
	case OpConstString:
		value = constantValue{text: true, str: op.String}
	case OpConstBool:
		if op.Bool == nil {
			return nil
		}
		value = constantValue{boolean: true, flag: *op.Bool}
	default:
		return nil
	}
	for _, fact := range typ.Contracts {
		if !value.satisfies(fact) {
			return fmt.Errorf("%s of %s violates contract #%d %s", op.Kind, typ.Identity, fact.DeclarationIndex, fact.Kind)
		}
	}
	return nil
}

// constantValue is the comparable form of one constant operation.
// Rules: rules/types/contracts.md — §§ 6–10, 12(1).
type constantValue struct {
	exact   *big.Rat
	scale   int64 // exact counts units of 10^-scale (compact decimals only)
	float   bool
	format  uint16
	number  float64
	text    bool
	str     string
	boolean bool
	flag    bool
}

// compactDecimalScale bounds the scales whose power of ten is materialized to
// check a constant; beyond it the bounds are moved onto the coefficient grid.
const compactDecimalScale = 1000

// decimalContractValue is the comparable form of a decimal constant. At an
// extreme scale it keeps the coefficient and the scale apart, so verifying
// (-1, -2147483648) needs no huge power.
// Rules: rules/types/default_values.md — § 65A(2); rules/types/contracts.md — § 16(4).
func decimalContractValue(decimal DecimalConstant) constantValue {
	if scale := int64(decimal.Scale); absInt64(scale) > compactDecimalScale {
		return constantValue{exact: new(big.Rat).SetInt(decimal.Coefficient), scale: scale}
	}
	return constantValue{exact: decimalConstantRat(decimal)}
}

// bound parses an exact contract operand in the unit of v.exact.
// Rules: rules/types/contracts.md — §§ 6, 7, 16(4).
func (v constantValue) bound(text string) (*big.Rat, bool) {
	bound, ok := new(big.Rat).SetString(text)
	if !ok || v.scale == 0 {
		return bound, ok
	}
	// 39 digits hold every decimal128 coefficient.
	return constant.ScaleClamped(bound, v.scale, 39), true
}

// decimalConstantRat is the exact value coefficient × 10^-scale.
// Rules: rules/foundations/operators.md — "Decimal arithmetic".
func decimalConstantRat(decimal DecimalConstant) *big.Rat {
	value := new(big.Rat).SetInt(decimal.Coefficient)
	scale := int64(decimal.Scale)
	power := new(big.Int).Exp(big.NewInt(10), big.NewInt(absInt64(scale)), nil)
	if scale >= 0 {
		return value.Quo(value, new(big.Rat).SetInt(power))
	}
	return value.Mul(value, new(big.Rat).SetInt(power))
}

// absInt64 is the magnitude of a decimal scale.
// Rules: rules/foundations/operators.md — "Decimal arithmetic".
func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// shaped rounds an exact bound into the float format like a literal of the
// type (nearest, ties to even).
// Rules: rules/types/contracts.md — § 6(2); rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13–17.
func (v constantValue) shaped(text string) (float64, bool) {
	bound, ok := new(big.Rat).SetString(text)
	if !ok {
		return 0, false
	}
	if v.format == 32 {
		rounded, _ := bound.Float32()
		return float64(rounded), true
	}
	rounded, _ := bound.Float64()
	return rounded, true
}

// satisfies dispatches one contract fact by the constant family.
// Rules: rules/types/contracts.md — §§ 6–10, 12(1).
func (v constantValue) satisfies(fact ContractFact) bool {
	switch {
	case v.text:
		return v.textSatisfies(fact)
	case v.boolean:
		if fact.Kind != "In" {
			return false
		}
		for _, member := range fact.Values {
			if member == fmt.Sprint(v.flag) {
				return true
			}
		}
		return false
	case v.float:
		return v.floatSatisfies(fact)
	}
	return v.exactSatisfies(fact)
}

// exactSatisfies checks an integer or decimal constant exactly.
// Rules: rules/types/contracts.md — §§ 6–10, 12(1).
func (v constantValue) exactSatisfies(fact ContractFact) bool {
	switch fact.Kind {
	case "Range":
		if fact.Min != "" {
			low, ok := v.bound(fact.Min)
			if !ok || v.exact.Cmp(low) < 0 {
				return false
			}
		}
		if fact.Max != "" {
			high, ok := v.bound(fact.Max)
			if !ok || v.exact.Cmp(high) > 0 || fact.Exclusive && v.exact.Cmp(high) == 0 {
				return false
			}
		}
		return true
	case "In":
		for _, member := range fact.Values {
			if candidate, ok := v.bound(member); ok && candidate.Cmp(v.exact) == 0 {
				return true
			}
		}
		return false
	case "MultipleOf":
		divisor, ok := new(big.Rat).SetString(fact.Divisor)
		if !ok || v.scale != 0 || divisor.Sign() == 0 {
			return false
		}
		quotient := new(big.Rat).Quo(v.exact, divisor)
		return quotient.IsInt()
	case "odd", "even":
		if v.scale != 0 || !v.exact.IsInt() {
			return false
		}
		odd := new(big.Int).Abs(v.exact.Num()).Bit(0) == 1
		return odd == (fact.Kind == "odd")
	case "finite":
		return true
	}
	return false
}

// floatSatisfies checks a float constant with ordered comparisons, so NaN
// fails every range, and classifies NaN and infinities for membership.
// Rules: rules/types/contracts.md — §§ 6, 7, 10; rules/library/core-library.md — § 9.4.
func (v constantValue) floatSatisfies(fact ContractFact) bool {
	switch fact.Kind {
	case "Range":
		if math.IsNaN(v.number) {
			return false
		}
		if fact.Min != "" {
			low, ok := v.shaped(fact.Min)
			if !ok || !(v.number >= low) {
				return false
			}
		}
		if fact.Max != "" {
			high, ok := v.shaped(fact.Max)
			if !ok || !(v.number <= high) || fact.Exclusive && !(v.number < high) {
				return false
			}
		}
		return true
	case "finite":
		return !math.IsNaN(v.number) && !math.IsInf(v.number, 0)
	case "In":
		for _, member := range fact.Values {
			switch member {
			case "NaN":
				if math.IsNaN(v.number) {
					return true
				}
			case "+Inf":
				if math.IsInf(v.number, 1) {
					return true
				}
			case "-Inf":
				if math.IsInf(v.number, -1) {
					return true
				}
			default:
				if candidate, ok := v.shaped(member); ok && candidate == v.number {
					return true
				}
			}
		}
		return false
	}
	return false
}

// textSatisfies checks Len in Unicode scalars and ByteLen in UTF-8 bytes.
// Rules: rules/types/contracts.md — § 9(4)–(6).
func (v constantValue) textSatisfies(fact ContractFact) bool {
	length := func() (int64, bool) {
		count, ok := new(big.Int).SetString(fact.Length, 10)
		if !ok || !count.IsInt64() {
			return 0, false
		}
		return count.Int64(), true
	}
	runes, bytes := int64(utf8.RuneCountInString(v.str)), int64(len(v.str))
	switch fact.Kind {
	case "In":
		for _, member := range fact.Texts {
			if member == v.str {
				return true
			}
		}
		return false
	case "notEmpty":
		return runes > 0
	case "minLen", "maxLen", "exactLen", "minByteLen", "maxByteLen", "exactByteLen":
		limit, ok := length()
		if !ok {
			return false
		}
		count := runes
		if strings.HasSuffix(fact.Kind, "ByteLen") {
			count = bytes
		}
		switch {
		case strings.HasPrefix(fact.Kind, "min"):
			return count >= limit
		case strings.HasPrefix(fact.Kind, "max"):
			return count <= limit
		default:
			return count == limit
		}
	}
	return false
}
