package semantic

import (
	"os"
	"strings"
	"testing"
)

// P14 §§ 25–27, P17 § 65, default_values.md §§ 29, 37, 49: a fixed-array
// default whose element is non-trivial and whose element default is not
// implied by its representation (a struct with an owning array and a range
// field, an owning dynamic array) builds the element default once as an
// array-element default and array.default consumes it as the template every
// element is constructed from; the result is owned. A trivial element keeps
// array.fill and a representation default keeps the operand-free form.
func TestNontrivialFixedArrayDefaults(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/nontrivial_fixed_array_defaults.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := hostedModule(t, string(data), 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Bags", "Owners"} {
		fn := loopFunction(t, module, name)
		var out strings.Builder
		formatFunction(&out, fn)
		text := out.String()
		for _, want := range []string{"dynamic-array.empty", "array.default template=%", `default-origin=declaration/array : `, "[owned]"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s: missing %q in:\n%s", name, want, text)
			}
		}
		if strings.Contains(text, "array.fill") {
			t.Fatalf("%s: a non-trivial element must not be filled by copy:\n%s", name, text)
		}
	}
	bags := loopFunction(t, module, "Bags")
	var out strings.Builder
	formatFunction(&out, bags)
	if !strings.Contains(out.String(), "const.int 3") || !strings.Contains(out.String(), "default-origin=array-element/") {
		t.Fatalf("Bags: the template must carry the range default 3 as an array-element default:\n%s", out.String())
	}
}

// The verifier rejects a template whose type differs from the element, a
// template for a trivial or representation-implied element, and a template
// form whose result is not owned.
func TestNontrivialFixedArrayDefaultsVerifierRejectsTampering(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/nontrivial_fixed_array_defaults.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, want string
		mutate     func(*Module, *Operation)
	}{
		{"template type", "template type does not match", func(m *Module, op *Operation) {
			for _, block := range loopFunction(t, m, "Bags").Blocks {
				for _, other := range block.Operations {
					if other.Kind == OpConstInt && len(other.Results) == 1 {
						op.Operands[0] = other.Results[0].ID
					}
				}
			}
		}},
		{"not owned", "must produce an owned array", func(_ *Module, op *Operation) { op.Results[0].Ownership = OwnershipImmediate }},
		{"two operands", "invalid array.default", func(_ *Module, op *Operation) { op.Operands = append(op.Operands, op.Operands[0]) }},
	} {
		module, err := hostedModule(t, string(data), 18)
		if err != nil {
			t.Fatal(err)
		}
		var target *Operation
		for _, block := range loopFunction(t, module, "Bags").Blocks {
			for index := range block.Operations {
				if block.Operations[index].Kind == OpArrayDefault {
					target = &block.Operations[index]
				}
			}
		}
		if target == nil {
			t.Fatal("no array.default in Bags")
		}
		test.mutate(module, target)
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: want %q, got %v", test.name, test.want, err)
		}
	}
}

// default_values.md § 65B(3): every Arena default constructs its own domain,
// so a fixed array whose element default contains an Arena never uses the
// template form: each element is constructed with its own arena.create-default.
func TestFixedArrayDefaultWithArenaElementConstructsEachDomain(t *testing.T) {
	source := "module main\n\ntype Pool struct { arena: Arena, n: int }\n\nfn Take(-> pools: Pool[2]) uint {\n    discard pools\n    return 0\n}\n\nfn F() uint {\n    let mut pools: Pool[2]\n    return Take(<-pools)\n}\n\nfn main() int {\n    return 0\n}\n"
	module, err := hostedModule(t, source, 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	formatFunction(&out, loopFunction(t, module, "F"))
	text := out.String()
	if strings.Count(text, "arena.create-default") != 2 || !strings.Contains(text, "domain=#1") || !strings.Contains(text, "domain=#2") || strings.Contains(text, "template=") {
		t.Fatalf("each Arena element needs its own domain and no template:\n%s", text)
	}
}
