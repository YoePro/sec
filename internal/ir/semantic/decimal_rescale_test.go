package semantic

import (
	"strings"
	"testing"
)

// core-library.md § 10.1 (MD-066 § 2(4)): `try value.Scale = s` lowers to
// decimal.rescale; the success edge stores the rescaled value back through
// the receiver's place (a local or a struct field) and the failure edge
// materializes PrecisionError.PrecisionExhausted or PrecisionLoss.
func TestDecimalScaleSetterLowersToRescale(t *testing.T) {
	source := `module main

type Price struct {
    amount: decimal,
}

fn Local(value: decimal) Result[decimal, PrecisionError] {
    let mut result := value
    try result.Scale = 2
    return Ok(result)
}

fn Field(price: Price) Result[Price, PrecisionError] {
    let mut p := price
    try p.amount.Scale = 1
    return Ok(p)
}

fn Handled(value: decimal128) decimal128 {
    let mut result := value
    try result.Scale = 3 {
        Err(error) => {
            discard error
        }
    }
    return result
}
`
	module, err := analyzedModule(t, source, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	if got := strings.Count(text, "decimal.rescale"); got != 3 {
		t.Fatalf("decimal.rescale count = %d, want 3:\n%s", got, text)
	}
	for _, want := range []string{"PrecisionExhausted", "PrecisionLoss"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s case in\n%s", want, text)
		}
	}
}

// A named decimal without contracts has its base's carrier; its Scale
// setter lowers like the primitive one.
func TestDecimalScaleSetterOnUnconstrainedNamedDecimal(t *testing.T) {
	source := `module main

type Amount decimal

fn F(value: Amount) Result[Amount, PrecisionError] {
    let mut result := value
    try result.Scale = 2
    return Ok(result)
}
`
	module, err := analyzedModule(t, source, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(Format(module), "decimal.rescale") {
		t.Fatalf("missing decimal.rescale:\n%s", Format(module))
	}
}

// properties.md § 7 with core-library.md § 10.1: `try value.Scale op= n`
// reads the scale once with decimal.scale, applies the ordinary int32
// operator and requests the result through the same decimal.rescale; a
// unit-bearing decimal keeps its carrier and lowers the same way.
func TestDecimalScaleCompoundAndUnitSetters(t *testing.T) {
	source := `module main

unit Meter physical
impl <Meter> {
    Dimension: [length^1]
    Kind: length
    Scale: 1
}

fn Bump(value: decimal, by: int32) Result[decimal, PrecisionError] {
    let mut result := value
    try result.Scale += by
    return Ok(result)
}

fn Length(value: decimal<Meter>) Result[decimal<Meter>, PrecisionError] {
    let mut result := value
    try result.Scale = 2
    return Ok(result)
}
`
	module, err := analyzedModule(t, source, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	if got := strings.Count(text, "decimal.rescale"); got != 2 {
		t.Fatalf("decimal.rescale count = %d, want 2:\n%s", got, text)
	}
	if !strings.Contains(text, "decimal.scale") || !strings.Contains(text, "int.binary-checked add") {
		t.Fatalf("compound update must read the scale and add with the checked int32 operator:\n%s", text)
	}
}
