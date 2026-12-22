package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

const nativeDefaultArenaSource = `module main

@noAlloc
fn Scratch() int {
    let mut arena := Arena{}
    if arena.HasResetHeadroom {
        arena.Reset()
    }
    arena.Release()
    return 0
}

fn main() int {
    return Scratch()
}
`

// TestNativeDefaultArenaWithoutContext: below package 19 the native build
// lowers the allocation-free default Arena{} with its Reset, headroom query
// and Release on profiles without an active Arena context, and inside
// @noAlloc (MD-136; arena.md § 131(3)).
// Rules: rules/memory/arena.md — §§ 131-132; rules/memory/allocation.md — § 22.
func TestNativeDefaultArenaWithoutContext(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"hosted", "noalloc", "freestanding"} {
		t.Run(profile, func(t *testing.T) {
			parsed := parser.New(lexer.NewWithFile(nativeDefaultArenaSource, "default.sec")).Parse()
			a := sema.NewAnalyzerWithScalarPlan(plan)
			a.SetAllocationProfile(profile)
			if errs := a.Analyze(parsed.Program); len(errs) != 0 {
				t.Fatal(errs)
			}
			module, err := Build(parsed.Program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"default.sec"}, MaxPackage: 14, NativeOwnedArena: true})
			if err != nil {
				t.Fatal(err)
			}
			seen := map[OpKind]bool{}
			for _, function := range module.Functions {
				for _, block := range function.Blocks {
					for _, op := range block.Operations {
						seen[op.Kind] = true
					}
				}
			}
			for _, kind := range []OpKind{OpArenaCreateDefault, OpArenaReset, OpArenaRelease} {
				if !seen[kind] {
					t.Fatalf("missing %s:\n%s", kind, Format(module))
				}
			}
		})
	}
}

const nativeReceivedArenaSource = `module main

fn Make() Arena {
    return Arena{}
}

fn Take(given: Arena) int {
    let mut arena :<- given
    if arena.HasResetHeadroom {
        arena.Reset()
    }
    arena.Release()
    return 0
}

fn main() int {
    let mut got := Make()
    got.Reset()
    return Take(<-got)
}
`

// TestNativeReceivedArena: an Arena received by value (call result, moved
// parameter) lowers its HasResetHeadroom, Reset and Release natively with
// the received backing kind, an owning relation and the provider its backing
// may return through: the interim hosted mapping, or absent where no owned
// backing can exist (arena.md §§ 35, 43-46, 131(7)).
// Rules: rules/memory/arena.md — §§ 35, 43-46, 132; rules/mlir/packages/sec-mlir-dialect_package19.md — § 121.
func TestNativeReceivedArena(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	for profile, provider := range map[string]string{"hosted": "interim-hosted-profile (pending MD-151)", "noalloc": "absent"} {
		t.Run(profile, func(t *testing.T) {
			parsed := parser.New(lexer.NewWithFile(nativeReceivedArenaSource, "received.sec")).Parse()
			a := sema.NewAnalyzerWithScalarPlan(plan)
			a.SetAllocationProfile(profile)
			if errs := a.Analyze(parsed.Program); len(errs) != 0 {
				t.Fatal(errs)
			}
			module, err := Build(parsed.Program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"received.sec"}, MaxPackage: 14, NativeOwnedArena: true})
			if err != nil {
				t.Fatal(err)
			}
			received := map[OpKind]int{}
			for _, function := range module.Functions {
				for _, block := range function.Blocks {
					for _, op := range block.Operations {
						if op.Arena == nil || op.Arena.BackingKind != sema.ArenaBackingReceived {
							continue
						}
						if op.Arena.GrowthKind != sema.ArenaBackingReceived || op.Arena.ProviderPlan != provider || op.Backing.Relation != string(sema.BackingRelationOwned) {
							t.Fatalf("received facts of %s: %+v %+v", op.Kind, op.Arena, op.Backing)
						}
						received[op.Kind]++
					}
				}
			}
			if received[OpArenaHasResetHeadroom] != 1 || received[OpArenaReset] != 2 || received[OpArenaRelease] != 1 {
				t.Fatalf("received operations %v:\n%s", received, Format(module))
			}
		})
	}
}

const nativeArenaReferenceSource = `module main

fn Clear(arena: ref mut Arena) int {
    if arena.HasResetHeadroom {
        arena.Reset()
    }
    return 0
}

fn Forward(arena: ref mut Arena) int {
    return Clear(arena)
}

fn main() int {
    let mut arena := Arena{}
    return Forward(ref mut arena)
}
`

// TestNativeArenaReference: below package 15 the native build lowers the
// P26-07 slice of address-only references for Arenas only: a proven
// `ref mut Arena` borrow of a local, the parameter passed on unchanged and the
// caller-supplied Reset and HasResetHeadroom through the dereferenced
// parameter; a reference of another type keeps its named package boundary.
// Rules: rules/memory/reference_model.md — § 13; rules/memory/arena.md — §§ 51, 68;
// rules/mlir/packages/sec-mlir-dialect_package19.md — § 106.
func TestNativeArenaReference(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	build := func(source string) (*Module, error) {
		parsed := parser.New(lexer.NewWithFile(source, "refs.sec")).Parse()
		a := sema.NewAnalyzerWithScalarPlan(plan)
		a.SetAllocationProfile("hosted")
		if errs := a.Analyze(parsed.Program); len(errs) != 0 {
			t.Fatal(errs)
		}
		return Build(parsed.Program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"refs.sec"}, MaxPackage: 14, NativeOwnedArena: true})
	}
	module, err := build(nativeArenaReferenceSource)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[OpKind]int{}
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				seen[op.Kind]++
				if op.Arena != nil && op.Kind != OpArenaCreateDefault && op.Arena.BackingKind != sema.ArenaBackingCallerSupplied {
					t.Fatalf("%s through the reference is not caller-supplied: %+v", op.Kind, op.Arena)
				}
			}
		}
	}
	if seen[OpReferenceBorrowMutable] != 1 || seen[OpReferenceDerefPlace] != 2 || seen[OpDirectCall] != 2 || seen[OpArenaReset] != 1 || seen[OpArenaHasResetHeadroom] != 1 {
		t.Fatalf("reference operations %v:\n%s", seen, Format(module))
	}
	other := strings.Replace(nativeArenaReferenceSource, "fn main() int {", "fn Peek(value: ref mut int) int {\n    *value = 1\n    return 1\n}\n\nfn main() int {", 1)
	other = strings.Replace(other, "    return Forward(ref mut arena)", "    let mut count := 0\n    return Forward(ref mut arena) + Peek(ref mut count)", 1)
	if _, err := build(other); err == nil || !strings.Contains(err.Error(), "reference type ref mut int") {
		t.Fatalf("a non-Arena reference must keep its package boundary: %v", err)
	}
}

const nativeArenaNewSource = `module main

fn Make() Result[int, AllocationError] {
    let mut arena := try Arena.WithCapacity(64)
    let value := try arena.New[int]()
    *value = 5
    return Ok(*value)
}

fn main() int {
    match Make() {
        Ok(code) => {
            return code
        }
        Err(_) => {
            return 9
        }
    }
}
`

// TestNativeArenaNew checks the native Arena.New[T] slice below package 15
// (P26-08/P26-16): New of a scalar T on an owned Arena created in the
// function is a checked arena.new with its owned provider and a
// dynamic-epoch candidate, each read or write through the result validates
// it with ref.is-valid, New on a Growable Arena carries its growth plan,
// New on the growable default, through `ref mut Arena` and on a received
// Arena carries its run-time capacity plan, New of a struct of scalars
// projects its fields and writes a non-zero default, New of an enum and of
// a fixed array projects elements and writes the enum's default member, and
// a struct with a string field keeps its boundary.
// Rules: rules/memory/arena.md — §§ 18-20, 29; rules/memory/layout.md — § 22(6);
// rules/memory/reference_model.md — §§ 33-34, 45.
func TestNativeArenaNew(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	build := func(source string) (*Module, error) {
		parsed := parser.New(lexer.NewWithFile(source, "new.sec")).Parse()
		a := sema.NewAnalyzerWithScalarPlan(plan)
		a.SetAllocationProfile("hosted")
		if errs := a.Analyze(parsed.Program); len(errs) != 0 {
			t.Fatal(errs)
		}
		return Build(parsed.Program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"new.sec"}, MaxPackage: 14, NativeOwnedArena: true})
	}
	module, err := build(nativeArenaNewSource)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[OpKind]int{}
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				seen[op.Kind]++
				if op.Kind == OpArenaNew && (op.Arena.BackingKind != "owned" || op.Arena.GrowthKind != "fixed" || op.Arena.ProviderPlan == "" || op.Arena.CapacityPlan != "owned-fixed-bytes" || op.Reference == nil || op.Reference.Validity != ReferenceDynamicEpoch) {
					t.Fatalf("arena.new facts %+v, reference %+v", op.Arena, op.Reference)
				}
			}
		}
	}
	if seen[OpArenaNew] != 1 || seen[OpReferenceIsValid] != 2 || seen[OpReferenceGenerationFailure] != 2 || seen[OpReferenceDerefPlace] != 2 {
		t.Fatalf("New operations %v:\n%s", seen, Format(module))
	}
	growable, err := build(strings.Replace(nativeArenaNewSource, "Arena.WithCapacity(64)", "Arena.Growable(64)", 1))
	if err != nil {
		t.Fatal(err)
	}
	grows := false
	for _, function := range growable.Functions {
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				grows = grows || op.Kind == OpArenaNew && op.Arena.GrowthKind == "growable-nonrelocating" && op.Arena.CapacityPlan == "owned-growable-chunks"
			}
		}
	}
	if !grows {
		t.Fatalf("New on a Growable Arena is not a growable arena.new:\n%s", Format(growable))
	}
	// The growable default acquires its first backing; an Arena reached
	// through `ref mut Arena` or received from another function allocates
	// under the policy its creator froze, read at run time.
	for name, test := range map[string]struct{ from, to, backing, capacity string }{
		"default": {"try Arena.WithCapacity(64)", "Arena{}", "none", "default-growable-chunks"},
		"through": {"fn Make() Result[int, AllocationError] {\n    let mut arena := try Arena.WithCapacity(64)\n",
			"fn Make() Result[int, AllocationError] {\n    let mut arena := try Arena.WithCapacity(64)\n    return Fill(ref mut arena)\n}\n\nfn Fill(arena: ref mut Arena) Result[int, AllocationError] {\n", "caller-supplied", "caller-supplied"},
		"received": {"fn Make() Result[int, AllocationError] {\n    let mut arena := try Arena.WithCapacity(64)\n",
			"fn Give() Result[Arena, AllocationError] {\n    let arena := try Arena.Growable(8)\n    return Ok(<-arena)\n}\n\nfn Make() Result[int, AllocationError] {\n    let mut arena := try Give()\n", "received", "received"},
	} {
		module, err := build(strings.Replace(nativeArenaNewSource, test.from, test.to, 1))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		found := false
		for _, function := range module.Functions {
			for _, block := range function.Blocks {
				for _, op := range block.Operations {
					found = found || op.Kind == OpArenaNew && op.Arena.BackingKind == test.backing && op.Arena.CapacityPlan == test.capacity && op.Reference != nil && op.Reference.Validity == ReferenceDynamicEpoch
				}
			}
		}
		if !found {
			t.Fatalf("%s: no %s arena.new with capacity plan %s:\n%s", name, test.backing, test.capacity, Format(module))
		}
	}
	// A struct of scalar fields is a referent too: field reads and writes
	// project below the validated referent, and a default that is not
	// all-zero bytes (a range lower bound) is written after the allocation.
	structSource := strings.Replace(strings.Replace(nativeArenaNewSource, "fn Make()", "type Score int range 3..10\n\ntype Pair struct {\n    a: int,\n    b: Score\n}\n\nfn Make()", 1),
		"    let value := try arena.New[int]()\n    *value = 5\n    return Ok(*value)", "    let value := try arena.New[Pair]()\n    value.a = 2\n    return Ok(value.a + int(value.b))", 1)
	structs, err := build(structSource)
	if err != nil {
		t.Fatal(err)
	}
	fields, writes := 0, 0
	for _, function := range structs.Functions {
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpPlaceField {
					fields++
				}
				if op.Kind == OpPlaceWrite {
					writes++
				}
			}
		}
	}
	if fields != 3 || writes != 2 {
		t.Fatalf("struct New: %d field projections and %d writes, want 3 and 2 (default write, field write):\n%s", fields, writes, Format(structs))
	}
	// An integer enum and a fixed array are referents: elements project
	// below the validated referent, and the enum's default member is written.
	arraySource := strings.Replace(strings.Replace(nativeArenaNewSource, "fn Make()", "enum Level uint16 {\n    Low = 5\n    High = 300\n}\n\nfn Make()", 1),
		"    let value := try arena.New[int]()\n    *value = 5\n    return Ok(*value)", "    let level := try arena.New[Level]()\n    let values := try arena.New[int[3]]()\n    values[1] = 2\n    return Ok(values[1] + int(uint16(*level)))", 1)
	arrays, err := build(arraySource)
	if err != nil {
		t.Fatal(err)
	}
	elements, defaults := 0, 0
	for _, function := range arrays.Functions {
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpPlaceArrayElement {
					elements++
				}
				if op.Kind == OpPlaceWrite {
					defaults++
				}
			}
		}
	}
	if elements != 2 || defaults != 2 {
		t.Fatalf("enum/array New: %d element projections and %d writes, want 2 and 2 (enum default, element write):\n%s", elements, defaults, Format(arrays))
	}
	// A string field is part of the referent; its empty default is the zeroed
	// storage, so no default is written.
	boxed := strings.Replace(strings.Replace(nativeArenaNewSource, "fn Make()", "type Box struct {\n    name: string\n}\n\nfn Make()", 1),
		"    let value := try arena.New[int]()\n    *value = 5\n    return Ok(*value)", "    let value := try arena.New[Box]()\n    discard value\n    return Ok(0)", 1)
	box, err := build(boxed)
	if err != nil {
		t.Fatal(err)
	}
	if text := Format(box); strings.Contains(text, string(OpPlaceWrite)) {
		t.Fatalf("an all-zero default was written again:\n%s", text)
	}
}
