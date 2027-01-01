package semantic

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

const functionValueSource = `module main
type Step fn(int) int
fn double(v: int) int { return v * 2 }
fn identity[T](-> v: T) T { return <-v }
fn apply(f: fn(int) int, v: int) int { return f(v) }
fn count(f: mut fn(int) int) int { return f(1) }
fn scaler(by: int) fn(int) int {
    return capture(by) fn(v: int) int { return v * by }
}
fn main() int {
    let mut total := 0
    let small: int16 := 3
    let on := true
    let same := identity[int]
    let named := Step(double)
    let plain := fn(v: int) int { return v + 1 }
    let pair := capture(small, on) fn(v: int) int {
        if on { return v + int(small) }
        return v
    }
    let mut add := capture(ref mut total) fn(v: int) int {
        *total += v
        return *total
    }
    let see := capture(ref small) fn(v: int) int { return v + int(*small) }
    return apply(double, 1) + same(2) + named(3) + plain(4) + pair(5) + see(6) + scaler(2)(7) + add(1) + count(double)
}
`

func functionValueModule(t *testing.T, source string) (*Module, error) {
	t.Helper()
	parsed := parser.New(lexer.NewWithFile(source, "values.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	definition, ok := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	if !ok {
		t.Fatal("no target linux-amd64")
	}
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyzer := sema.NewAnalyzerWithScalarPlan(plan)
	analyzer.AssumeAllocationPolicy("hosted")
	if errors := analyzer.Analyze(parsed.Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	return Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "main", SourceFiles: []string{"values.sec"}, MaxPackage: 19})
}

// TestFunctionValuesUseOneDeclarationPerCallableType checks the declaration
// and adapters behind function values, the lambda bodies, and which operation
// makes each value.
// Rules: rules/declarations/lambda-functions.md — §§ 7-12, 38, 44;
// rules/compiler/semantic_ir.md — §§ 62, 74.
func TestFunctionValuesUseOneDeclarationPerCallableType(t *testing.T) {
	module, err := functionValueModule(t, functionValueSource)
	if err != nil {
		t.Fatal(err)
	}
	slots, adapters, captures := 0, map[FunctionID]bool{}, 0
	kinds := map[OpKind]int{}
	var modes []string
	for _, fn := range module.Functions {
		if fn.CallableSlot != 0 {
			slots++
		}
		if fn.CallableAdapterOf != "" {
			if adapters[fn.CallableAdapterOf] {
				t.Errorf("two adapters of %s", fn.CallableAdapterOf)
			}
			adapters[fn.CallableAdapterOf] = true
			captures += len(capturesOf(fn))
		}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				kinds[op.Kind]++
				modes = append(modes, op.CaptureModes...)
			}
		}
	}
	// fn(int) int, mut fn(int) int and fn(-> int) int.
	if slots != 3 {
		t.Errorf("%d callable declarations, want 3", slots)
	}
	// double, identity[int], plain, pair, add, see and the closure of scaler.
	if len(adapters) != 7 || captures != 5 {
		t.Errorf("%d adapters reading %d captures: %v", len(adapters), captures, adapters)
	}
	if kinds[OpCallableClosure] != 4 || kinds[OpCallableStrengthen] != 1 {
		t.Errorf("operations %v", kinds)
	}
	slices.Sort(modes)
	if want := []string{"copy-capture", "copy-capture", "copy-capture", "mutable-borrow", "shared-borrow"}; !slices.Equal(modes, want) {
		t.Errorf("capture modes %v, want %v", modes, want)
	}
	printed := Format(module)
	for _, want := range []string{"callable.function \"callable-adapter:", "[copy-capture], %", "callable.capture %", " index=1", "callable.call \"callable-slot:fn(int) int\"", "callable.strengthen", "::lambda@"} {
		if !strings.Contains(printed, want) {
			t.Errorf("the printed module has no %q", want)
		}
	}
}

// TestFunctionValueVerifierRejectsForeignFacts breaks one fact of a valid
// module at a time.
// Rules: rules/declarations/lambda-functions.md — §§ 10-20, 38;
// rules/compiler/semantic_ir.md — § 74.
func TestFunctionValueVerifierRejectsForeignFacts(t *testing.T) {
	operation := func(m *Module, kind OpKind, operands int) *Operation {
		for _, fn := range m.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if op := &block.Operations[index]; op.Kind == kind && len(op.Operands) == operands {
						return op
					}
				}
			}
		}
		t.Fatalf("no %s with %d operands", kind, operands)
		return nil
	}
	function := func(m *Module, matches func(*Function) bool) *Function {
		for _, fn := range m.Functions {
			if matches(fn) {
				return fn
			}
		}
		t.Fatal("no such function")
		return nil
	}
	slot := func(fn *Function) bool { return fn.CallableSlot != 0 }
	pair := func(fn *Function) bool { return fn.CallableAdapterOf != "" && len(capturesOf(fn)) == 2 }
	for name, test := range map[string]struct {
		change func(*Module)
		want   string
	}{
		"declaration promises no allocation": {func(m *Module) { function(m, slot).NoAlloc = true }, "a callable declaration"},
		"declaration promises no panic":      {func(m *Module) { function(m, slot).NoPanic = true }, "a callable declaration"},
		"value without an adapter":           {func(m *Module) { operation(m, OpCallableFunction, 0).Callee = "main::double" }, "names no adapter"},
		"adapter of nothing":                 {func(m *Module) { function(m, pair).CallableAdapterOf = "main::absent" }, "stands for one function"},
		"captures read out of order": {func(m *Module) {
			operations := function(m, pair).Blocks[0].Operations
			operations[0].CaptureIndex, operations[1].CaptureIndex = 1, 0
		}, "in order"},
		"forgotten capture": {func(m *Module) {
			op := operation(m, OpCallableClosure, 2)
			op.Operands, op.CaptureModes = op.Operands[:1], op.CaptureModes[:1]
		}, "takes 1 captures"},
		"exchanged captures": {func(m *Module) {
			op := operation(m, OpCallableClosure, 2)
			op.Operands[0], op.Operands[1] = op.Operands[1], op.Operands[0]
		}, "another type than its body reads"},
		"unknown mode":            {func(m *Module) { operation(m, OpCallableClosure, 2).CaptureModes[0] = "by-name" }, "no capture mode"},
		"copy called a borrow":    {func(m *Module) { operation(m, OpCallableClosure, 2).CaptureModes[0] = "shared-borrow" }, "is not a shared-borrow"},
		"half of the environment": {func(m *Module) { operation(m, OpCallableClosure, 2).CaptureOffsets = []int{0} }, "places 1 of 2"},
		"weakened authority": {func(m *Module) {
			op := operation(m, OpCallableStrengthen, 1)
			for id := TypeID(1); ; id++ {
				if typ, ok := m.Types.Lookup(id); !ok || typ.Kind == TypeInt {
					op.Results[0].Type = id
					return
				}
			}
		}, "only asks more of the caller"},
	} {
		t.Run(name, func(t *testing.T) {
			module, err := functionValueModule(t, functionValueSource)
			if err != nil {
				t.Fatal(err)
			}
			test.change(module)
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}

// TestClosureBoundariesAreNamed checks that every closure the environment
// word cannot hold stops with its own reason.
// Rules: rules/declarations/lambda-functions.md — §§ 18, 26-28; rules/memory/layout.md — § 23A.
func TestClosureBoundariesAreNamed(t *testing.T) {
	for name, test := range map[string]struct{ source, want string }{
		"copied state": {`module main
fn both(f: mut fn() int) int {
    let mut g := f
    let mut h := f
    return g() + h()
}
fn main() int {
    let mut n := 1
    return both(capture(n) fn() int {
        n += 1
        return n
    })
}
`, "closure that changes a value it owns and may be copied"},
		"large and returned": {`module main
fn line(a: int, b: int) fn(int) int { return capture(a, b) fn(v: int) int { return a * v + b } }
fn main() int { return line(1, 2)(3) }
`, "closure that may leave the frame that makes it"},
		"owns a value with cleanup": {`module main
fn main() int {
    let mut xs: int[] := []
    let f := capture(<-xs) fn() uint { return xs.Len }
    discard f()
    return 0
}
`, "closure that owns a value with cleanup"},
		"named, owns a value with cleanup": {`module main
@noCopy
type Count fn() uint
fn make() Count {
    let mut xs: int[] := []
    return Count(capture(<-xs) fn() uint { return xs.Len })
}
fn main() int {
    let f := make()
    discard f()
    return 0
}
`, "closure that owns a value with cleanup"},
		"returns a reference": {`module main
fn main() int {
    let x := 1
    let r := ref x
    let f := capture(r) fn(v: ref int) ref int {
        if *r == 2 { return v }
        return v
    }
    return *f(ref x)
}
`, "closure that returns a reference"},
		"named, copied state": {`module main
type Counter mut fn() int
fn main() int {
    let mut n := 1
    let mut a := Counter(capture(n) fn() int {
        n += 1
        return n
    })
    let mut b := a
    return a() + b()
}
`, "closure that changes a value it owns and may be copied"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := functionValueModule(t, test.source)
			var unsupported *UnsupportedFeatureError
			if !errors.As(err, &unsupported) || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}

// TestFrameEnvironmentsHoldLargeAndChangedCaptures checks where an environment
// lies: in the value while it fits and stays unchanged, otherwise in the frame,
// where a changed capture is read in place.
// Rules: rules/declarations/lambda-functions.md — §§ 18, 25, 27; rules/memory/layout.md — § 23A(3)-(5).
func TestFrameEnvironmentsHoldLargeAndChangedCaptures(t *testing.T) {
	source := `module main
fn apply(f: fn(int) int, v: int) int { return f(v) }
fn main() int {
    let a := 1
    let name := "ab"
    let mut n := 0
    let large := capture(a, name) fn(v: int) int {
        if name == "ab" { return v + a }
        return v
    }
    let small := capture(a) fn(v: int) int { return v + a }
    let mut next := capture(n) fn() int {
        n += 1
        return n
    }
    return apply(large, 1) + small(2) + next() + n
}
`
	build := func() (*Module, []*Operation) {
		module, err := functionValueModule(t, source)
		if err != nil {
			t.Fatal(err)
		}
		var closures []*Operation
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if op := &block.Operations[index]; op.Kind == OpCallableClosure {
						closures = append(closures, op)
					}
				}
			}
		}
		if len(closures) != 3 {
			t.Fatalf("%d closures, want 3", len(closures))
		}
		return module, closures
	}
	module, closures := build()
	reads := func(op *Operation) []Operation { return capturesOf(module.function(op.Callee)) }
	if closures[0].CaptureFrame == nil || closures[1].CaptureFrame != nil || closures[2].CaptureFrame == nil || *closures[2].CaptureFrame != (CaptureFrame{Size: 8, Align: 8}) {
		t.Errorf("frames %v, %v, %v", closures[0].CaptureFrame, closures[1].CaptureFrame, closures[2].CaptureFrame)
	}
	if reads(closures[0])[1].CaptureInPlace || !reads(closures[2])[0].CaptureInPlace {
		t.Error("only the changed capture is read in place")
	}
	if fn := module.function(module.function(closures[2].Callee).CallableAdapterOf); !slices.Equal(fn.CapturedState, []bool{true}) || !typeHasKind(module.Types, fn.Parameters[0].Value.Type, TypeReference) {
		t.Errorf("the body receives %v, state %v", fn.Parameters, fn.CapturedState)
	}
	for name, change := range map[string]func(*Module, []*Operation) string{
		"environment in two places": func(m *Module, c []*Operation) string {
			c[1].CaptureFrame = &CaptureFrame{Size: 8, Align: 8}
			return "disagree about where the environment lies"
		},
		"changed through another type": func(m *Module, c []*Operation) string {
			capturesOf(m.function(c[1].Callee))[0].CaptureInPlace = true
			return "not changed through its own type"
		},
	} {
		module, closures := build()
		want := change(module, closures)
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", name, err, want)
		}
	}
}

// TestDeferRegionsOwnTheirRecords checks that matches, loops and block
// expressions in the body of a defer are recorded and numbered in its region,
// and that a call through a value there receives the context as an input.
// Rules: rules/control-flow/defer.md — §§ 9-11; rules/compiler/semantic_ir.md — §§ 43-44, 66(1), 69-70;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56, 58.
func TestDeferRegionsOwnTheirRecords(t *testing.T) {
	module, err := functionValueModule(t, `module main
enum Color { Red, Green }
fn work(c: Color, k: int, text: string) Result[void, StringError] {
    for _ in 0..2 {}
    match c {
        Red => {}
        Green => {}
    }
    defer {
        for _ in 0..k {}
        match c {
            Red => {}
            Green => {}
        }
        let sum := {
            let half := k
            return half + 1
        }
        let g := capture(sum) fn() int { return sum }
        discard g()
    }
    discard try text + "!"
    return Ok()
}
fn main() int {
    match work(Color.Red, 1, "a") {
        Ok => {}
        Err(_) => {}
    }
    return 0
}
`)
	if err != nil {
		t.Fatal(err)
	}
	var region *Region
	var work *Function
	var inputs int
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpCleanupDeferRegister {
					work, region, inputs = fn, op.Region, len(op.Operands)
				}
			}
		}
	}
	if region == nil {
		t.Fatal("no registered defer")
	}
	if len(work.Loops) != 1 || len(work.Matches) != 1 || len(work.BlockExpressions) != 0 {
		t.Errorf("the function has %d loops, %d matches and %d block expressions", len(work.Loops), len(work.Matches), len(work.BlockExpressions))
	}
	if len(region.Loops) != 1 || region.Loops[0].ID != 1 || len(region.Matches) != 1 || len(region.BlockExpressions) != 1 {
		t.Errorf("the region has loops %v, %d matches and %d block expressions", region.Loops, len(region.Matches), len(region.BlockExpressions))
	}
	entry := region.Blocks[0]
	if len(entry.Parameters) != inputs || !typeHasKind(module.Types, entry.Parameters[0].Type, TypeAllocationContext) {
		t.Errorf("the region receives %v", entry.Parameters)
	}
	// A body with foreign matches is rejected like a function with them.
	region.Matches[0].Arms[0].Flow = "future"
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "invalid flow") {
		t.Errorf("a broken match of a defer region gave %v", err)
	}
}
