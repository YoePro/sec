package semantic

import (
	"fmt"
	"strings"
	"testing"
)

// TestArenaWrappedElements verifies both typed allocation operations at both
// target widths, independently of dialect destruction-plan metadata. Empty
// arrays contain no live Arena to destroy, while nominal and owning aggregate
// wrappers preserve the non-trivial destruction requirement.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§21–22,158;
// rules/memory/copy_move.md — §4.1.
func TestArenaWrappedElements(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		for _, kind := range []OpKind{OpArenaNew, OpArenaAlloc} {
			for _, shape := range []string{"arena", "named", "array", "empty", "struct", "result", "nested", "union", "union-field"} {
				t.Run(fmt.Sprintf("%d/%s/%s", width, kind, shape), func(t *testing.T) {
					module, op := arenaOperationFixture(kind, width)
					if err := Verify(module); err != nil {
						t.Fatalf("baseline: %v", err)
					}
					arena := module.Types.InternArena()
					element := arena
					switch shape {
					case "named":
						element = module.Types.Intern(Type{Kind: TypeNamed, Identity: "main::Pool", Base: arena})
					case "array", "empty":
						length := "1"
						if shape == "empty" {
							length = "0"
						}
						element = module.Types.Intern(Type{Kind: TypeArray, Element: arena, Length: length})
					case "struct", "nested":
						element = module.Types.Intern(Type{Kind: TypeStruct, Identity: "main::Holder", Name: "Holder", Module: "main"})
						module.Structs = append(module.Structs, StructDefinition{TypeID: element, SymbolID: "main::Holder", Name: "Holder", CopyClassification: "move-only", Fields: []StructFieldDefinition{{ID: 0, Name: "pool", Type: arena}}})
						if shape == "nested" {
							element = module.Types.Intern(Type{Kind: TypeArray, Element: element, Length: "2"})
						}
					case "union", "union-field":
						element = module.Types.Intern(Type{Kind: TypeUnion, Identity: "main::Choice", Name: "Choice", Module: "main"})
						variant := UnionVariantDefinition{Index: 0, Name: "Pool", Kind: UnionVariantSingle, Payload: arena}
						if shape == "union-field" {
							variant.Kind, variant.Payload = UnionVariantFields, 0
							variant.PayloadFields = []UnionPayloadField{{Name: "pool", Type: arena}}
						}
						module.Unions = append(module.Unions, UnionDefinition{TypeID: element, SymbolID: "main::Choice", Name: "Choice", CopyClassification: "trivial", TriviallyDestructible: true, Variants: []UnionVariantDefinition{variant}})
					case "result":
						element = module.Types.Intern(Type{Kind: TypeResult, Success: arena, Error: op.Results[2].Type})
					}
					// Deliberately forge aggregate metadata: intrinsic Arena
					// requirements must survive both a missing plan and flags
					// claiming the owner is trivial/copyable.
					for i := range module.Structs {
						module.Structs[i].CopyClassification = "trivial"
						module.Structs[i].TriviallyDestructible = true
					}
					// Safe allocation requires trivial destruction, not copying.
					// Even Arena[0] remains move-only as an array of Arena.
					if ownedCopyClass(module, element) != "move-only" {
						t.Fatal("Arena owner wrapper became implicitly copyable")
					}
					if kind == OpArenaNew {
						op.Results[0].Type = module.Types.Intern(Type{Kind: TypeReference, Element: element, Mutable: true})
					} else {
						op.Results[0].Type, _ = module.Types.InternSlice(element, true)
					}
					err := Verify(module)
					if shape == "empty" {
						if err != nil {
							t.Fatalf("empty element needs no destruction: %v", err)
						}
					} else if err == nil || !strings.Contains(err.Error(), "trivial") {
						t.Fatalf("owning Arena element accepted or wrong rejection: %v", err)
					}
				})
			}
		}
	}
}
