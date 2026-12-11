package semantic

import (
	"math"
	"math/big"
	"strings"
	"testing"
)

const namedContractFactsSource = `module main

type Level int range 1..10 odd
type Step int multipleOf 5
type Pick int in [2, 4, 8]
type Ratio float64 range -1..<1
type Sure float64 finite
type Choice float64 in [0.5, 1.5]
type Price decimal range 0.00..100.00
type Port int range 1..65535 default 8080

fn main() int {
    let level: Level := 3
    let step: Step := 15
    let pick: Pick := 4
    let ratio: Ratio := -0.5
    let sure: Sure := 2.5
    let choice: Choice := 1.5
    let price: Price := 12.50
    let mut defaultLevel: Level
    let mut defaultRatio: Ratio
    let mut defaultPort: Port
    discard level
    discard step
    discard pick
    discard ratio
    discard sure
    discard choice
    discard price
    discard defaultLevel
    discard defaultRatio
    discard defaultPort
    return 0
}
`

// contracts.md § 12(1): constants of a constrained named type, explicit or
// synthesized defaults, are compile-time proven values; Semantic IR carries
// the type's effective contracts and its verifier proves every such
// constant against them, rejecting a violating one.
// Rules: rules/types/contracts.md — §§ 6–10, 12(1); rules/types/default_values.md — "Named types".
func TestNamedConstantsAreVerifiedAgainstContracts(t *testing.T) {
	module, err := analyzedModule(t, namedContractFactsSource, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{
		`named "main::Level" base !1 contracts=[#0 Range 1..10; #1 odd]`,
		`contracts=[#0 MultipleOf 5]`,
		`contracts=[#0 In [2, 4, 8]]`,
		`contracts=[#0 Range -1..<1]`,
		`contracts=[#0 finite]`,
		`contracts=[#0 In [1/2, 3/2]]`,
		`contracts=[#0 Range 0..100]`,
		`contracts=[#0 Range 1..65535]`,
		`const.int 8080`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	data, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Deserialize(data); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	violations := map[string]func(*Operation, Type) bool{
		"Range":      func(op *Operation, typ Type) bool { return setInt(op, typ, "main::Level", 11) },
		"odd":        func(op *Operation, typ Type) bool { return setInt(op, typ, "main::Level", 4) },
		"MultipleOf": func(op *Operation, typ Type) bool { return setInt(op, typ, "main::Step", 12) },
		"In":         func(op *Operation, typ Type) bool { return setInt(op, typ, "main::Pick", 3) },
		"float Range": func(op *Operation, typ Type) bool {
			return setFloat(op, typ, "main::Ratio", 1.0)
		},
		"finite": func(op *Operation, typ Type) bool { return setFloat(op, typ, "main::Sure", math.Inf(1)) },
		"float In": func(op *Operation, typ Type) bool {
			return setFloat(op, typ, "main::Choice", 1.0)
		},
		"decimal Range": func(op *Operation, typ Type) bool {
			if op.Kind != OpConstDecimal || typ.Identity != "main::Price" {
				return false
			}
			op.Decimal.Coefficient = big.NewInt(-1)
			return true
		},
		"explicit default": func(op *Operation, typ Type) bool { return setInt(op, typ, "main::Port", 0) },
	}
	for name, mutate := range violations {
		t.Run(name, func(t *testing.T) {
			module, err := analyzedModule(t, namedContractFactsSource, 21)
			if err != nil {
				t.Fatal(err)
			}
			changed := false
			for _, fn := range module.Functions {
				for _, block := range fn.Blocks {
					for index := range block.Operations {
						op := &block.Operations[index]
						if len(op.Results) != 1 || changed {
							continue
						}
						typ, _ := module.Types.Lookup(op.Results[0].Type)
						changed = mutate(op, typ)
					}
				}
			}
			if !changed {
				t.Fatal("no constant of the contracted type")
			}
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), "violates contract") {
				t.Fatalf("Verify = %v", err)
			}
		})
	}
}

func setInt(op *Operation, typ Type, identity string, value int64) bool {
	if op.Kind != OpConstInt || typ.Identity != identity {
		return false
	}
	op.Integer = big.NewInt(value)
	return true
}

func setFloat(op *Operation, typ Type, identity string, value float64) bool {
	if op.Kind != OpConstFloat || typ.Identity != identity || op.Float == nil {
		return false
	}
	op.Float.Bits = math.Float64bits(value)
	return true
}

// Text contracts count Unicode scalars for Len and UTF-8 bytes for ByteLen
// (contracts.md § 9(4)–(6)); named string types reach Semantic IR with P23,
// so the facts are checked on a hand-built type here.
// Rules: rules/types/contracts.md — § 9(4)–(6).
func TestNamedTextConstantFacts(t *testing.T) {
	module := &Module{Types: NewTypeTable()}
	base := module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	code := module.Types.Intern(Type{Kind: TypeNamed, Name: "Code", Identity: "main::Code", Base: base, Contracts: []ContractFact{
		{Kind: "minLen", Length: "2"}, {Kind: "maxByteLen", DeclarationIndex: 1, Length: "4"}, {Kind: "notEmpty", DeclarationIndex: 2},
		{Kind: "In", DeclarationIndex: 3, Texts: []string{"ab", "éé", "a", "ééé"}},
	}})
	check := func(text string) error {
		return verifyNamedConstantContracts(module, Operation{Kind: OpConstString, String: text, Results: []Value{{Type: code}}})
	}
	if err := check("ab"); err != nil {
		t.Fatal(err)
	}
	if err := check("éé"); err != nil {
		t.Fatal(err)
	}
	for text, kind := range map[string]string{"a": "minLen", "ééé": "maxByteLen", "cd": "In"} {
		if err := check(text); err == nil || !strings.Contains(err.Error(), kind) {
			t.Fatalf("%q: %v", text, err)
		}
	}
}
