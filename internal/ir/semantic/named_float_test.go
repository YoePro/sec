package semantic

import "testing"

// MD-150: a named (possibly chained) binary float keeps its named type through
// operators and literals. Operators lower to the carrier's float operations
// with the named type on operands and result, and a literal takes the
// carrier's canonical bits. A unit-bearing or constrained float stays outside
// this plan.
// Rules: rules/library/core-library.md — § 9.4(1)-(2);
// rules/foundations/operators.md — "Named types";
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13-18, 64-69.
func TestNamedFloatOperatorsAndLiterals(t *testing.T) {
	head := "module main\n\ntype Measurement float64\ntype Reading Measurement\ntype Narrow float32\n\n"
	for name, tc := range map[string]struct {
		body string
		want OpKind
	}{
		"add":         {"fn F(a: Measurement, b: Measurement) Measurement { return a + b }\n", OpFloatBinary},
		"remainder":   {"fn F(a: Measurement, b: Measurement) Measurement { return a % b }\n", OpFloatBinary},
		"compare":     {"fn F(a: Measurement, b: Measurement) bool { return a < b }\n", OpFloatCompare},
		"equal":       {"fn F(a: Measurement, b: Measurement) bool { return a == b }\n", OpFloatCompare},
		"negate":      {"fn F(a: Measurement) Measurement { return -a }\n", OpFloatNeg},
		"chained":     {"fn F(a: Reading, b: Reading) bool { return a >= b }\n", OpFloatCompare},
		"literal":     {"fn F() Measurement { return 2.5 }\n", OpConstFloat},
		"narrow":      {"fn F() Narrow { return 0.1 }\n", OpConstFloat},
		"literal mix": {"fn F(a: Measurement) Measurement { return a * 2.5 }\n", OpFloatBinary},
	} {
		t.Run(name, func(t *testing.T) {
			module, err := analyzedModule(t, head+tc.body, 26)
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, function := range module.Functions {
				if function.Name != "F" {
					continue
				}
				for _, block := range function.Blocks {
					for _, op := range block.Operations {
						if op.Kind != tc.want {
							continue
						}
						found = true
						if op.Kind == OpConstFloat {
							typ, _ := module.Types.Lookup(op.Results[0].Type)
							if typ.Kind != TypeNamed || op.Float == nil || !op.Float.Canonical {
								t.Fatalf("named float literal lost its type or canonical bits: %+v %+v", typ, op.Float)
							}
							if name == "narrow" && (op.Float.Format != 32 || op.Float.Bits != 0x3dcccccd) {
								t.Fatalf("float32 carrier bits: %+v", op.Float)
							}
						}
						if op.Kind != OpConstFloat {
							values := functionValues(function)
							for _, parameter := range function.Parameters {
								values[parameter.Value.ID] = parameter.Value
							}
							operand, _ := module.Types.Lookup(values[op.Operands[0]].Type)
							if operand.Kind != TypeNamed {
								t.Fatalf("operator operand lost the named type: %+v", operand)
							}
						}
					}
				}
			}
			if !found {
				t.Fatalf("no %s in F:\n%s", tc.want, Format(module))
			}
		})
	}
}
