package semantic

import (
	"os"
	"strings"
	"testing"
)

const explicitUnitFixture = "../../../testdata/build/native/explicit_unit_conversion.sec"

// explicitUnitSource gives the fixture the core declarations it uses, since
// this builder runs without the core module.
// Rules: rules/library/core-library.md — § 10.3.
func explicitUnitSource(source []byte) string {
	return strings.Replace(string(source), "module main\n", roundedConversionPrelude, 1)
}

// TestExplicitUnitConversionsInSemanticIR checks the operation and the exact
// constants of each path.
//
// Rules: rules/compiler/semantic_ir.md — § 20(3)-(6); rules/types/units.md — §§ 22.4, 28(5), 41.
func TestExplicitUnitConversionsInSemanticIR(t *testing.T) {
	source, err := os.ReadFile(explicitUnitFixture)
	if err != nil {
		t.Fatal(err)
	}
	module, err := buildPackage15Source(t, explicitUnitSource(source), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"Level":            {"unit.convert", "factor=1 offset=-30 proof=exact-decimal"},
		"WholeLevel":       {"unit.to-integer", "factor=1 offset=-30", "rounding=exact failures=OutOfRange,PrecisionLoss", "union.construct"},
		"Nibbles":          {"factor=1/4 offset=0 proof=exact-decimal"},
		"Kilowatts":        {"factor=1/1000 offset=0", "rounding=exact"},
		"DecimalKilowatts": {"factor=1/1000 offset=0", "rounding=exact"},
		"Watts":            {"factor=1000 offset=0", "range="},
		"Kelvin":           {"decimal.convert", "factor=1 offset=5463/20 proof=exact-decimal"},
		"Narrow":           {"unit.to-integer", "factor=1 offset=0"},
	} {
		var out strings.Builder
		formatFunction(&out, loopFunction(t, module, name))
		text := out.String()
		for _, part := range want {
			if !strings.Contains(text, part) {
				t.Errorf("%s misses %q:\n%s", name, part, text)
			}
		}
	}
}

// TestLogarithmicQuantityFactsAreVerified rejects a level that lost its exact
// parameters or Reference.
//
// Rules: rules/types/units.md — §§ 22.1(1), 22.4(1)-(2), 40(4).
func TestLogarithmicQuantityFactsAreVerified(t *testing.T) {
	source, err := os.ReadFile(explicitUnitFixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, unit, want string
		mutate           func(*QuantityFacts)
	}{
		{"base", "dBmw", "has base", func(q *QuantityFacts) { q.LogBase = "1" }},
		{"factor", "dBmw", "factor", func(q *QuantityFacts) { q.LogFactor = "0" }},
		{"lost reference", "dBmw", "canonical value", func(q *QuantityFacts) { q.ReferenceCanonical = "" }},
		{"negative reference", "dBmw", "canonical value", func(q *QuantityFacts) { q.ReferenceCanonical = "-1" }},
		{"fabricated reference", "bitratio", "canonical value", func(q *QuantityFacts) { q.ReferenceCanonical = "1" }},
		{"linear reference", "watt", "only a logarithmic quantity", func(q *QuantityFacts) { q.ReferenceCanonical = "1" }},
	} {
		module, err := buildPackage15Source(t, explicitUnitSource(source), "")
		if err != nil {
			t.Fatal(err)
		}
		for index := range module.Types.types {
			if quantity := module.Types.types[index].Quantity; quantity != nil && quantity.Named == test.unit {
				test.mutate(quantity)
				break
			}
		}
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", test.name, err)
		}
	}
}

// TestRuntimeLogarithmsStayNamedBoundaries: no approximate operation replaces
// an exact log or exp.
//
// Rules: rules/types/units.md — §§ 22.4(2)-(3), 22.5(2).
func TestRuntimeLogarithmsStayNamedBoundaries(t *testing.T) {
	source, err := os.ReadFile(explicitUnitFixture)
	if err != nil {
		t.Fatal(err)
	}
	units := string(source)[:strings.Index(string(source), "fn Level(")]
	for _, body := range []string{
		"fn F(v: decimal<watt>) Result[decimal<dBmw>, ConversionError] {\n    return Ok(try decimal<dBmw>(v))\n}\n",
		"fn F(v: decimal<watt>) Result[int32<dBmw>, ConversionError] {\n    return Ok(try int32<dBmw>(v, RoundingMode.Ceil))\n}\n",
	} {
		_, err := buildPackage15Source(t, explicitUnitSource([]byte(units+body)), "")
		if err == nil || !strings.Contains(err.Error(), "logarithmic unit conversion") {
			t.Errorf("want the named boundary, got %v", err)
		}
	}
}
