package semantic

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// Canonical CTE facts, nominal owners and local ordinals survive the real
// source builder and strict JSON round trip without renumbering inherited checks.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9–14,28.
func TestNamedContractOriginTransport(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/sema/named_contract_origins.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(source), 22)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Deserialize(encoded)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Serialize(restored)
	if err != nil || !bytes.Equal(encoded, again) {
		t.Fatalf("unstable roundtrip: %v", err)
	}
	ids := map[string]TypeID{}
	for i, typ := range restored.Types.types {
		if typ.Kind == TypeNamed {
			ids[typ.Name] = TypeID(i + 1)
		}
	}
	for name, owners := range map[string][]string{
		"Alias": {"Base", "Base", "Child", "Child"}, "Other": {"Base", "Base", "Child", "Child"},
		"ChildFloat": {"BaseFloat", "BaseFloat", "ChildFloat"}, "ChildArray": {"BaseArray", "BaseArray", "ChildArray"},
	} {
		typ, ok := restored.Types.Lookup(ids[name])
		if !ok || len(typ.Contracts) != len(owners) {
			t.Fatalf("missing %s", name)
		}
		local := 0
		previous := ""
		for i, owner := range owners {
			if owner != previous {
				local = 0
			}
			previous = owner
			origin := typ.Contracts[i].Origin
			if origin == nil || origin.Type != ids[owner] || origin.DeclarationIndex != local || origin.Source.Line == 0 || typ.Contracts[i].DeclarationIndex != i {
				t.Fatalf("%s #%d: %+v", name, i, typ.Contracts[i])
			}
			local++
		}
	}
	constantNominal := false
	constantValue := false
	runtimeNominals := map[TypeID]bool{}
	for _, fn := range restored.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if len(op.Results) != 1 {
					continue
				}
				if fn.Name == "Constant" {
					if len(fn.Blocks) != 1 {
						t.Fatal("proven constant retained runtime checks")
					}
					if op.Kind == OpConstInt {
						constantValue = op.Integer.String() == "3"
					}
					if op.Kind == OpNamedConstructValidated && op.Results[0].Type == ids["Alias"] {
						constantNominal = true
					}
				}
				if op.Kind == OpNamedConstructValidated {
					runtimeNominals[op.Results[0].Type] = true
				}
			}
		}
	}
	if !constantNominal || !constantValue || !runtimeNominals[ids["Alias"]] || !runtimeNominals[ids["Other"]] {
		t.Fatalf("constant/runtime construction lost distinct nominal result identity: constant=%v runtime=%v ids=%v\n%s", constantNominal, runtimeNominals, ids, Format(restored))
	}
	if ids["Alias"] == ids["Other"] {
		t.Fatal("collapsed nominal identities")
	}
	typ, _ := restored.Types.Lookup(ids["Alias"])
	if typ.Contracts[0].Min != "1" || typ.Contracts[0].Max != "10" || typ.Contracts[1].Divisor != "1" || typ.Contracts[3].Min != "3" || typ.Contracts[3].Max != "7" {
		t.Fatalf("lost exact CTE facts: %+v", typ.Contracts)
	}
	if !strings.Contains(Format(restored), "contract-origins=[") {
		t.Fatal("missing provenance diagnostics")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Type)
	}{
		{"wrong owner", func(t *Type) { t.Contracts[2].Origin.Type = ids["Other"] }},
		{"global ordinal", func(t *Type) { t.Contracts[2].Origin.DeclarationIndex = 2 }},
		{"missing leaf", func(t *Type) { t.Contracts[2].Origin = nil }},
		{"changed inherited", func(t *Type) { t.Contracts[0].Min = "2" }},
		{"negative source", func(t *Type) { t.Contracts[2].Origin.Source.Line = -1 }},
		{"truncated inherited", func(t *Type) { t.Contracts = t.Contracts[:1] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clone, err := Deserialize(encoded)
			if err != nil {
				t.Fatal(err)
			}
			target := "Child"
			if tc.name == "truncated inherited" {
				target = "Alias"
			}
			tc.mutate(&clone.Types.types[ids[target]-1])
			if err := Verify(clone); err == nil || !strings.Contains(err.Error(), "contract") {
				t.Fatalf("accepted invalid origins: %v", err)
			}
			if _, err := Serialize(clone); err == nil {
				t.Fatal("serialized invalid origins")
			}
		})
	}
	// Absence is explicitly the legacy optional-metadata shape, not an upgrade.
	for i := range restored.Types.types {
		for j := range restored.Types.types[i].Contracts {
			restored.Types.types[i].Contracts[j].Origin = nil
		}
	}
	legacy, err := Serialize(restored)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(legacy, []byte(`"Origin"`)) {
		t.Fatal("optional origin emitted")
	}
	if _, err := Deserialize(legacy); err != nil {
		t.Fatal(err)
	}
}
