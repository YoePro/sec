package semantic

import (
	"os"
	"strings"
	"testing"
)

// rawReferenceModule builds the AsRef fixture.
// Rules: rules/memory/raw_pointers.md §18A.
func rawReferenceModule(t *testing.T) *Module {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/semantic_ir/raw_pointer_reference_property.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(data), 27)
	if err != nil {
		t.Fatal(err)
	}
	return module
}

// AsRef is a distinct unsafe operation with ordinary reference facts, never a
// property load; its validity is the caller's assertion.
// Rules: rules/memory/raw_pointers.md §§18A,32(7);
// rules/corrections/applied/md070-as-property-naming-correction-20261106.md §3.
func TestRawPointerReferencePropertyLowers(t *testing.T) {
	text := Format(rawReferenceModule(t))
	for _, want := range []string{"ref.from-raw", "proof=unsafe-caller-contract", "provenance=raw-pointer", "stability=Stable"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
}

// The verifier refuses a conversion that lost its authorization, claims a
// compiler proof, or changes the pointee.
// Rules: rules/memory/raw_pointers.md §§18(4-5),18A,32(7).
func TestRawPointerReferenceVerifier(t *testing.T) {
	for name, damage := range map[string]func(*Module, *Operation){
		"unsafe authorization": func(_ *Module, op *Operation) { op.UnsafeAuthorization = nil },
		"unsafe caller's contract": func(_ *Module, op *Operation) {
			copied := *op.Reference
			copied.ProofProvenance = "lexical-borrow"
			op.Reference = &copied
		},
		"no source borrow": func(_ *Module, op *Operation) {
			copied := *op.Reference
			copied.SourceBorrow = 7
			op.Reference = &copied
		},
		"pointee type": func(m *Module, op *Operation) {
			other := m.Types.Intern(Type{Kind: TypeBool, Name: "bool"})
			op.Results[0].Type = m.Types.Intern(Type{Kind: TypeReference, Element: other})
		},
	} {
		module := rawReferenceModule(t)
		found := false
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if op := &block.Operations[index]; op.Kind == OpReferenceFromRaw {
						damage(module, op)
						found = true
					}
				}
			}
		}
		if err := Verify(module); !found || err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: found=%v err=%v", name, found, err)
		}
	}
}
