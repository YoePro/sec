package semantic

import (
	"encoding/json"
	"strings"
	"testing"
)

// The explicit boundary rejects unresolved ownership and type facts even when
// the source builder initially produced a valid concrete generic module.
// Rules: rules/compiler/monomorphization.md — §§13.3,13.6; rules/compiler/generics_lowering.md — §4.
func TestGenericClosureModuleBoundary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Module)
	}{
		{"struct copy", func(m *Module) { m.Structs[0].CopyClassification = "conditional" }},
		{"union copy", func(m *Module) { m.Unions[0].CopyClassification = "conditional" }},
		{"field", func(m *Module) { m.Structs[0].Fields[0].Type = 99999 }},
		{"payload", func(m *Module) { m.Unions[0].Variants[0].Payload = 99999 }},
		{"signature", func(m *Module) { m.Functions[0].ReturnType = 99999 }},
		{"parameter", func(m *Module) { m.Functions[0].Parameters[0].Value.Type = 99999 }},
		{"specialization", func(m *Module) {
			m.Functions[0].Specialization = &SpecializationFacts{Template: "Pending", Arguments: []SpecializationArgument{{Name: "T", Type: 99999}}}
		}},
		{"runtime value", func(m *Module) { m.Functions[0].Blocks[0].Operations[0].Results[0].Type = 99999 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program, a := sliceBoundaryInput(t, "semantic_ir/generic_storage_closure.sec")
			m, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 17})
			if err != nil {
				t.Fatal(err)
			}
			if err := VerifyGenericClosure(m); err != nil {
				t.Fatal(err)
			}
			tc.mutate(m)
			if err := VerifyGenericClosure(m); err == nil {
				t.Fatal("unresolved generic fact passed explicit closure")
			}
			if err := Verify(m); err == nil {
				t.Fatal("unresolved generic fact passed module verification")
			}
			if wire, err := Serialize(m); err == nil || wire != nil {
				t.Fatal("unresolved generic fact published", err)
			}
		})
	}
	if err := VerifyGenericClosure(nil); err == nil {
		t.Fatal("nil module accepted")
	}
}

// Conditional classification may describe a retained template, but not the
// concrete executable aggregate sent to lowering, irrespective of its name.
// Rules: rules/compiler/monomorphization.md — §§13.3,13.5–13.6.
func TestGenericClosureRejectsConditionalExecutableOwnership(t *testing.T) {
	program, a := sliceBoundaryInput(t, "semantic_ir/generic_storage_closure.sec")
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 17})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(wire, &envelope); err != nil {
		t.Fatal(err)
	}
	structures := envelope["module"].(map[string]any)["Structs"].([]any)
	structures[0].(map[string]any)["CopyClassification"] = "conditional"
	corrupt, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if restored, err := Deserialize(corrupt); err == nil || restored != nil {
		t.Fatal("unresolved ownership imported", err)
	}
	module.Structs[0].CopyClassification = "conditional"
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "unresolved copy classification") {
		t.Fatalf("unresolved copy responsibility accepted: %v", err)
	}
}
