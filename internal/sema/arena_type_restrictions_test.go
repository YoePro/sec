package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// P19 § 150 with § 83 (the sized/unsized/default/destruction rows are
// TestArenaTypedAllocationRequirementsUseDistinctDiagnostics): wide active
// integers and decimal128 are accepted with a resolved layout on linux/amd64;
// a checked count * size beyond the target's maximum object size, or a
// payload larger than the known FromBuffer backing, can never succeed and is
// a compile-time error; fitting and zero-element allocations stay valid.
func TestArenaTypeRestrictionMatrix(t *testing.T) {
	definition, ok := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	if !ok {
		t.Fatal("no linux/amd64 target")
	}
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyze := func(body string) (*Analyzer, []string) {
		source := "module main\n\nfn F() Result[int64, AllocationError] {\n    let mut buffer: byte[16]\n    let mut arena := Arena.FromBuffer(ref mut buffer[..])\n" + body + "    return Ok(0)\n}\n\nfn main() int {\n    return 0\n}\n"
		p := parser.New(lexer.NewWithFile(source, "restrictions.sec"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzerWithScalarPlan(plan)
		var messages []string
		for _, err := range a.Analyze(program) {
			messages = append(messages, err.Error())
		}
		return a, messages
	}
	for name, test := range map[string]struct {
		body, want  string
		size, align int64
	}{
		"int128 accepted":     {"    let a := try arena.New[int128]()\n    discard a\n", "", 16, 16},
		"uint256 accepted":    {"    let a := try arena.Alloc[uint256](0)\n    discard a\n", "", 32, 0},
		"decimal128 accepted": {"    let a := try arena.Alloc[decimal128](0)\n    discard a\n", "", 32, 16},
		"fitting allocation":  {"    let a := try arena.Alloc[int64](2)\n    discard a\n", "", 8, 8},
		"count * size overflow": {"    let a := try arena.Alloc[int64](9223372036854775807)\n",
			"can never succeed: 9223372036854775807 elements of int64 need 73786976294838206456 bytes, more than the target's maximum object size", 0, 0},
		"payload beyond buffer": {"    let a := try arena.Alloc[int64](4)\n", "can never succeed: 32 bytes of int64 exceed the 16-byte buffer", 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			a, errs := analyze(test.body)
			if test.want != "" {
				if len(errs) != 1 || !strings.Contains(errs[0], test.want) {
					t.Fatalf("errors %v, want one containing %q", errs, test.want)
				}
				return
			}
			if len(errs) != 0 {
				t.Fatal(errs)
			}
			for _, plan := range a.arenaOperationPlans {
				if plan.Operation != ArenaOperationNew && plan.Operation != ArenaOperationAlloc {
					continue
				}
				if plan.ElementLayout == nil || plan.ElementLayout.SizeBytes.Int64() != test.size || test.align != 0 && plan.ElementLayout.AlignBytes.Int64() != test.align {
					t.Fatalf("layout %+v, want size %d align %d", plan.ElementLayout, test.size, test.align)
				}
			}
		})
	}
}

// TestImpossibleArenaResultHandling checks that direct Result handling can
// test exhaustion, while try diagnoses and retains its resolved Result plan.
// Rules: rules/memory/arena.md §89; rules/mlir/packages/sec-mlir-dialect_package19.md §83.
func TestImpossibleArenaResultHandling(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/arena_impossible_result.sec")
	if err != nil {
		t.Fatal(err)
	}
	prefix, _, _ := strings.Cut(string(source), "    let allocation")
	propagating := strings.Replace(prefix, "fn main() int", "fn Main() Result[int, AllocationError]", 1)
	entry := "}\nfn main() int { return 0 }\n"
	for _, arch := range []string{"armv7", "amd64"} {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, test := range []struct {
			name, replacement string
			impossible        bool
		}{
			{"result", string(source), false},
			{"bodyless", propagating + "    let value := try arena.Alloc[int64](4u)\n    discard value\n    return Ok(0)\n" + entry, true},
			{"typed new", propagating + "    let value := try arena.New[int256]()\n    discard value\n    return Ok(0)\n" + entry, true},
			{"protected receiver", propagating + "    let size := try arena.Alloc[int64](4u).Len\n    discard size\n    return Ok(0)\n" + entry, true},
			{"local handler", prefix +
				"    let value := try arena.Alloc[int64](4u) { Err(_) => { return 1 } }\n    discard value\n    return 0\n}\n", true},
		} {
			for _, policy := range []layout.BoundedMemoryPolicy{layout.BoundedMemoryPermissive, layout.BoundedMemoryStrict} {
				t.Run(arch+"/"+test.name+"/"+string(policy), func(t *testing.T) {
					parsed := parser.New(lexer.NewWithFile(test.replacement, "arena_impossible_result.sec")).Parse()
					if parsed.HasErrors {
						t.Fatal(parsed.Diagnostics)
					}
					plan.BoundedMemory = layout.BoundedMemoryFacts{Policy: policy, Provenance: "variant.test.allocation"}
					a := NewAnalyzerWithScalarPlan(plan)
					errors := a.Analyze(parsed.Program)
					seen := map[string]bool{}
					for _, e := range errors {
						switch e.ID {
						case diagnostics.ArenaAllocationSuccessImpossible:
							if e.ProofState != diagnostics.ProofInvalid || !strings.Contains(e.Help, arch) || !strings.Contains(e.Help, "alignment") {
								t.Fatalf("malformed proof diagnostic: %+v", e)
							}
						case diagnostics.ArenaDemandProofUnavailable:
							if policy != layout.BoundedMemoryStrict || e.ProofState != diagnostics.ProofUnproven {
								t.Fatal(e)
							}
						default:
							t.Fatal(e)
						}
						seen[e.ID] = true
					}
					if test.impossible != seen[diagnostics.ArenaAllocationSuccessImpossible] ||
						(policy == layout.BoundedMemoryStrict) != seen[diagnostics.ArenaDemandProofUnavailable] {
						t.Fatal(errors)
					}
					found := false
					for _, allocation := range a.arenaOperationPlans {
						if (allocation.Operation == ArenaOperationAlloc || allocation.Operation == ArenaOperationNew) && allocation.ResultType.Kind == ResultType {
							found = true
						}
					}
					if !found {
						t.Fatal("lost typed Result operation plan")
					}
				})
			}
		}
	}
}
