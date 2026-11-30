package semantic

import (
	"os"
	"testing"
)

// Numeric unit identities are static string/Option constants, independent of
// numeric value representation, allocation and a unit's display Symbol.
// Rules: rules/library/core-library.md — §9.4(7); MD-150 §8(2–6).
func TestNumericUnitPropertySemanticIR(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/sema/numeric_unit/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(source), 26)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{
		"WeightIdentity": "g", "ChainedIdentity": "g", "RateIdentity": "g/s", "CounterIdentity": "g", "GenericIdentity": "g",
		"PlainIdentity": "", "IntegerIdentity": "", "DecimalIdentity": "",
	}
	for _, function := range module.Functions {
		text, wanted := expected[function.Name]
		if !wanted {
			continue
		}
		stringsFound, optionsFound := 0, 0
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				switch op.Kind {
				case OpConstString:
					stringsFound++
					if op.String != text || text == "" {
						t.Fatalf("%s: string %q, want %q", function.Name, op.String, text)
					}
				case OpUnionConstruct:
					optionsFound++
					_, err := module.Types.Get(op.Results[0].Type)
					if err != nil {
						t.Fatal("missing Option type")
					}
					if text == "" && len(op.Operands) != 0 || text != "" && len(op.Operands) != 1 {
						t.Fatal("incorrect payload shape", function.Name, op)
					}
				case OpReturn:
				default:
					t.Fatalf("%s: unexpected runtime operation %s", function.Name, op.Kind)
				}
			}
		}
		if optionsFound != 1 || text != "" && stringsFound != 1 || text == "" && stringsFound != 0 {
			t.Fatal(function.Name, stringsFound, optionsFound)
		}
		delete(expected, function.Name)
	}
	if len(expected) != 0 {
		t.Fatal("missing functions", expected)
	}
}
