package semantic

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/sema"
)

// interpolationModule builds and verifies the interpolation fixture.
func interpolationModule(t *testing.T) *Module {
	t.Helper()
	source, err := os.ReadFile("../../../testdata/semantic_ir/md039/interpolation.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(source), 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("%v\n%s", err, Format(module))
	}
	return module
}

// Runtime interpolation is one string.materialize with the try failure mode:
// direct text holes are ordinary segments, nested plans fuse into the outer
// one, and compiler-known ToString holes carry the formatted value with the
// Sema-selected formatter identity instead of an intermediate string.
// Rules: rules/foundations/operators.md — §§ 29.4, 29.6(1), (6);
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21.
func TestRuntimeInterpolationMaterializes(t *testing.T) {
	module := interpolationModule(t)
	want := map[string][]sema.StringConcatSegmentKind{
		"Text":      {"constant-string", "string", "constant-string", "char", "rune"},
		"Formatted": {"constant-string", "builtin-formatted", "constant-string", "builtin-formatted", "constant-string", "builtin-formatted", "constant-string", "builtin-formatted", "constant-string", "builtin-formatted"},
		"Mixed":     {"constant-string", "string", "constant-string", "builtin-formatted", "constant-string", "string"},
		"Recover":   {"constant-string", "builtin-formatted"},
		"Appended":  {"string", "constant-string", "builtin-formatted"},
	}
	for _, fn := range module.Functions {
		expected, tracked := want[fn.Name]
		if !tracked {
			continue
		}
		count := 0
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind != OpStringMaterialize {
					continue
				}
				count++
				fact := op.StringMaterialization
				if !reflect.DeepEqual(fact.Segments, expected) {
					t.Fatalf("%s segments %v, want %v", fn.Name, fact.Segments, expected)
				}
				if fact.Failure != sema.StringMaterializationTry || fact.PanicReasonID != 0 {
					t.Fatalf("%s interpolation lost its mandatory try: %+v", fn.Name, fact)
				}
				for index, kind := range fact.Segments {
					formatted := kind == sema.StringConcatBuiltinFormatted
					if formatted != (fact.Formatters != nil && strings.HasPrefix(fact.Formatters[index], "CKM-")) {
						t.Fatalf("%s segment %d formatter %v", fn.Name, index, fact.Formatters)
					}
				}
			}
		}
		if count != 1 {
			t.Fatalf("%s has %d materializations, want one", fn.Name, count)
		}
		delete(want, fn.Name)
	}
	if len(want) != 0 {
		t.Fatalf("missing functions %v", want)
	}
	if text := Format(module); !strings.Contains(text, "formatters=[") {
		t.Fatalf("printer lost the formatters:\n%s", text)
	}
}

// The verifier ties a formatter to exactly the builtin-formatted segments and
// a formatted operand to a scalar carrier.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 21, 36.
func TestRuntimeInterpolationVerifierRejectsTampering(t *testing.T) {
	module := interpolationModule(t)
	var target *Operation
	for _, fn := range module.Functions {
		if fn.Name != "Recover" {
			continue
		}
		for b := range fn.Blocks {
			for o := range fn.Blocks[b].Operations {
				if fn.Blocks[b].Operations[o].Kind == OpStringMaterialize {
					target = &fn.Blocks[b].Operations[o]
				}
			}
		}
	}
	if target == nil {
		t.Fatal("no materialization in Recover")
	}
	fact := target.StringMaterialization
	mutate := func(name string, change func(), restore func()) {
		change()
		if Verify(module) == nil {
			t.Fatalf("%s accepted", name)
		}
		restore()
		if err := Verify(module); err != nil {
			t.Fatalf("%s restore: %v", name, err)
		}
	}
	formatters := append([]string(nil), fact.Formatters...)
	mutate("missing formatter", func() { fact.Formatters[1] = "" }, func() { fact.Formatters[1] = formatters[1] })
	mutate("formatter on constant", func() { fact.Formatters[0] = "CKM-X" }, func() { fact.Formatters[0] = "" })
	mutate("short formatters", func() { fact.Formatters = fact.Formatters[:1] }, func() { fact.Formatters = formatters })
	mutate("formatted constant", func() { fact.Segments[0] = sema.StringConcatBuiltinFormatted }, func() { fact.Segments[0] = sema.StringConcatConstantString })
	operand := target.Operands[2]
	mutate("formatted string-free operand", func() { target.Operands[2] = target.Operands[0] }, func() { target.Operands[2] = operand })
}

// materializationsOf returns the string.materialize facts per function and
// the operations of each function, from a verified fixture build.
func materializationsOf(t *testing.T, fixture string) (*Module, map[string][]Operation) {
	t.Helper()
	source, err := os.ReadFile("../../../testdata/semantic_ir/md039/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(source), 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("%v\n%s", err, Format(module))
	}
	found := map[string][]Operation{}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpStringMaterialize {
					found[fn.Name] = append(found[fn.Name], op)
				}
			}
		}
	}
	return module, found
}

// A user ToString hole calls the Sema-selected method once with the hole as
// its shared receiver (a borrowed parameter, field or local, or a borrowed
// temporary), routes the Result through the interpolation's try like a
// fallible-text operand and contributes its success string as one
// materialized-string segment.
// Rules: rules/foundations/operators.md — §§ 29.4(2), 29.6(6);
// rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 47-48, 59.
func TestRuntimeInterpolationUserToString(t *testing.T) {
	module, found := materializationsOf(t, "interpolation_user_tostring.sec")
	want := map[string][]sema.StringConcatSegmentKind{
		"UserFormatted":      {"constant-string", "materialized-string"},
		"FieldFormatted":     {"constant-string", "materialized-string"},
		"TemporaryFormatted": {"constant-string", "materialized-string"},
		"LocalFormatted":     {"constant-string", "materialized-string", "constant-string", "builtin-formatted", "constant-string"},
	}
	for name, segments := range want {
		ops := found[name]
		if len(ops) != 1 || !reflect.DeepEqual(ops[0].StringMaterialization.Segments, segments) {
			t.Fatalf("%s materializations %+v, want segments %v", name, ops, segments)
		}
	}
	for _, fn := range module.Functions {
		if _, tracked := want[fn.Name]; !tracked {
			continue
		}
		calls := 0
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpDirectCall && strings.Contains(string(op.Callee), "ToString") {
					calls++
					if len(op.ArgumentActions) == 0 || op.ArgumentActions[0] != ArgumentSharedReference {
						t.Fatalf("%s ToString lost its shared receiver: %+v", fn.Name, op)
					}
				}
			}
		}
		if calls != 1 {
			t.Fatalf("%s calls ToString %d times, want once", fn.Name, calls)
		}
	}
}

// Char and rune sequences are builtin-formatted segments with their sequence
// formatter; list, map and set holes have no Semantic IR value yet.
// Rules: rules/compiler/compiler_known_members.md — § 8(4);
// rules/foundations/operators.md — § 29.4(3).
func TestRuntimeInterpolationSequences(t *testing.T) {
	_, found := materializationsOf(t, "interpolation_sequences.sec")
	for name, formatter := range map[string]string{"Chars": "CKM-TOSTRING-CHAR-SEQUENCE", "Runes": "CKM-TOSTRING-RUNE-SEQUENCE"} {
		ops := found[name]
		if len(ops) != 1 || ops[0].StringMaterialization.Segments[1] != sema.StringConcatBuiltinFormatted || ops[0].StringMaterialization.Formatters[1] != formatter {
			t.Fatalf("%s lost its sequence formatter: %+v", name, ops)
		}
	}
	source := "module main\n\nfn Values(values: list[int]) Result[string, StringError] {\n    return Ok(try $\"v={values}\")\n}\n"
	module, err := analyzedModule(t, source, 19)
	if module != nil || err == nil || !strings.Contains(err.Error(), "type list") {
		t.Fatalf("a list hole must stop at the collection representation boundary: %v", err)
	}
}
