package sema

import (
	"math/big"
	"strconv"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// enumIsOpen reports an enum that may hold values without a name: a bit[N]
// hardware enum over its whole width, and an extern "C" enum over every value
// its C representation holds.
//
// Rules:
//   - rules/declarations/enums.md — §§ 2, 10, 19
//   - rules/platform/ffi.md — § 19
func enumIsOpen(typ Type) bool {
	return enumIsOpenBitDomain(typ) || typ.Kind == EnumType && typ.ForeignABI != ""
}

// foreignEnumCarrier selects the integer an extern "C" enum is represented by:
// the one the C ABI of the target gives an enum with these values.
//
// Rules:
//   - rules/platform/ffi.md — §§ 19, 49
//   - rules/platform/abi.md — § 20
func (a *Analyzer) foreignEnumCarrier(enum *ast.EnumDeclaration) (Type, bool) {
	name := enum.Name.Value
	if !a.cABIModel.Defined() {
		a.addErrorAtTokenWithMetadata(enum.Name.Token, diagnostics.ForeignCABIModelUnavailable,
			"Select a target whose CompilationPlan defines a C ABI model.",
			"extern \"C\" enum %s requires the active target's C ABI model, but the current target defines none", name)
		return Type{}, false
	}
	minimum, maximum := new(big.Int), new(big.Int)
	index := 0
	var repeated ast.Expression = &ast.Identifier{Token: enum.Name.Token, Value: "iota"}
	for _, value := range enum.Values {
		if value == nil || value.Invalid || value.Name == nil {
			continue
		}
		if value.Initializer != nil {
			repeated = value.Initializer
		}
		number, known := a.enumInitializerIntegerValue(repeated, index)
		index++
		if !known {
			continue
		}
		if number.Cmp(minimum) < 0 {
			minimum = number
		}
		if number.Cmp(maximum) > 0 {
			maximum = number
		}
	}
	signed, bits, ok := a.cABIModel.EnumCarrier(minimum, maximum)
	switch {
	case ok:
	case !a.cABIModel.EnumRule.Known():
		a.addErrorAtTokenWithMetadata(enum.Name.Token, diagnostics.IllegalForeignType,
			"Declare the parameter or field as the c:: integer type the library was built with.",
			"extern \"C\" enum %s has no fixed size on this target: C compilers for %s disagree about it", name, a.cABIModel.Name)
		return Type{}, false
	default:
		a.addErrorAtTokenWithMetadata(enum.Name.Token, diagnostics.IllegalForeignType,
			"Use values the C compiler of the target can represent.",
			"no C enum of the selected target holds every value of %s, from %s to %s", name, minimum.String(), maximum.String())
		return Type{}, false
	}
	carrier := "uint"
	if signed {
		carrier = "int"
	}
	resolved, known := a.types[carrier+strconv.Itoa(int(bits))]
	return resolved, known
}

// checkForeignEnumOmission rejects an omitted value where C and Sec read it
// differently: C continues from the value before, Sec repeats its expression.
// It returns the value C gives the member.
// Rules: rules/platform/ffi.md — § 19; rules/declarations/enums.md — § 6.2.
func (a *Analyzer) checkForeignEnumOmission(token lexer.Token, enum, member string, value, previous *big.Int) *big.Int {
	expected := new(big.Int)
	if previous != nil {
		expected.Add(previous, big.NewInt(1))
	}
	if value.Cmp(expected) == 0 {
		return expected
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.IllegalForeignType,
		"Write the value, for example "+member+" = "+expected.String()+".",
		"%s.%s needs its value written out: C gives it %s, but an omitted value in Sec repeats the expression before it, which is %s", enum, member, expected.String(), value.String())
	return expected
}
