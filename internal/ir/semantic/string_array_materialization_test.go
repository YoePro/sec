package semantic

import (
	"strings"
	"testing"
)

// core-library.md § 5.3, package23 §§ 5, 10-11, package18 §§ 33, 72-73:
// ToByteArray and ToCharArray read the receiver as one string value and
// append one element per encoded UTF-8 byte (string.byte-at), ToRuneArray of
// a temporary string decodes one rune per scalar (string.decode-next); each
// element grows a temporary owner through the P18 protocol, success moves it
// into Ok and a failed growth destroys the prefix before
// Err(CollectionError.AllocationFailed). No view, no panic path.
func TestStringArrayMaterializationSemanticIR(t *testing.T) {
	module, err := hostedModule(t, `module main

type Label string

fn Bytes() Result[uint, CollectionError] {
    let text := "héj"
    let bytes := try text.ToByteArray()
    return Ok(bytes.Len)
}

fn Chars(label: Label) Result[uint, CollectionError] {
    let chars := try label.ToCharArray()
    return Ok(chars.Len)
}

fn Make() string {
    return "a🌍"
}

fn Runes() Result[uint, CollectionError] {
    let runes := try Make().ToRuneArray()
    return Ok(runes.Len)
}

fn main() int {
    return 0
}
`, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, read, element, plan string
	}{
		{"Bytes", "string.byte-at", "ToByteArray.result", "destroy:array:dynamic::uint:byte"},
		{"Chars", "string.byte-at", "ToCharArray.result", "destroy:array:dynamic::"},
		{"Runes", "string.decode-next", "ToRuneArray.result", "destroy:array:dynamic::rune:rune"},
	} {
		fn := loopFunction(t, module, test.name)
		var out strings.Builder
		formatFunction(&out, fn)
		text := out.String()
		for _, want := range []string{
			test.element, "dynamic-array.empty", test.read, "dynamic-array.grow-backing", "transition=establish-domain",
			"dynamic-array.append-prepared", "edge=back]", "own.move-from-place", "result.ok",
			`plan="` + test.plan, "enum.constant case=#0",
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s: missing %q in:\n%s", test.name, want, text)
			}
		}
		if strings.Contains(text, "view-borrow") || strings.Contains(text, "fail.bounds") || strings.Contains(text, "panic") {
			t.Fatalf("%s: a value read needs no view and has no panic path:\n%s", test.name, text)
		}
		if test.name == "Chars" && !strings.Contains(text, "named.convert") {
			t.Fatalf("Chars: a named string receiver must be read as its string carrier:\n%s", text)
		}
	}
	if _, err := hostedModule(t, "module main\n\nfn Bytes() Result[uint, CollectionError] {\n    let text := \"a\"\n    let bytes := try text.ToByteArray()\n    return Ok(bytes.Len)\n}\n\nfn main() int {\n    return 0\n}\n", 17); err == nil {
		t.Fatal("package 17 accepted a dynamic-array materialization")
	}
}

// The verifier rejects a payload read whose operands, results or element
// type differ from its kind, and a plan whose unit tags were changed.
func TestStringArrayMaterializationVerifierRejectsTampering(t *testing.T) {
	source := "module main\n\nfn Bytes() Result[uint, CollectionError] {\n    let text := \"a\"\n    let bytes := try text.ToByteArray()\n    return Ok(bytes.Len)\n}\n\nfn main() int {\n    return 0\n}\n"
	for _, test := range []struct {
		name, want string
		mutate     func(*Module, *Operation)
	}{
		{"operands", "requires a string value and a uint byte offset", func(_ *Module, op *Operation) { op.Operands = op.Operands[:1] }},
		{"offset", "requires a string value and a uint byte offset", func(_ *Module, op *Operation) { op.Operands[1] = op.Operands[0] }},
		{"results", "requires has, element and next results", func(_ *Module, op *Operation) { op.Results = op.Results[:2] }},
		{"rune element", "must yield a rune element", func(_ *Module, op *Operation) { op.Kind = OpStringDecodeNext }},
		{"unit tags", "unit tags differ", func(m *Module, op *Operation) {
			for _, fn := range m.Functions {
				for index := range fn.StringOperations {
					if fn.StringOperations[index].Kind == OpStringByteAt {
						fn.StringOperations[index].ResultUnits = []StringUnit{StringUnitFoundFlag, StringUnitScalar, StringUnitByteOffset}
					}
				}
			}
		}},
	} {
		module, err := hostedModule(t, source, 18)
		if err != nil {
			t.Fatal(err)
		}
		var target *Operation
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if block.Operations[index].Kind == OpStringByteAt {
						target = &block.Operations[index]
					}
				}
			}
		}
		if target == nil {
			t.Fatal("no string.byte-at")
		}
		test.mutate(module, target)
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: want %q, got %v", test.name, test.want, err)
		}
	}
}
