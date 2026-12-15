package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// TestStoragePlacementKeepsTrivialValuesSSA builds source where immutable
// trivial locals stay SSA (a shared borrow uses their value root) while
// mutation and ref mut materialize local-automatic storage, and a module-level let stays a static, not a
// function Storage.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §25.
func TestStoragePlacementKeepsTrivialValuesSSA(t *testing.T) {
	source := `module main
let limit := 40
type Pair struct { left: int, right: int, }
fn Read(value: ref int) int { return *value }
fn Bump(slot: ref mut int) void { *slot = *slot + 1 }
fn Probe() int {
	let fixed := 1
	let pair := Pair { left: 2, right: 3 }
	let total := fixed + pair.left + limit
	let mut counter := 0
	counter = counter + total
	let borrowed := 5
	let mut slot := 0
	Bump(ref mut slot)
	return counter + slot + Read(ref borrowed)
}
`
	p := parser.New(lexer.NewWithFile(source, "placement.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	a := sema.NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if err != nil {
		t.Fatal(err)
	}
	var probe *Function
	for _, fn := range module.Functions {
		if fn.Name == "Probe" {
			probe = fn
		}
	}
	if probe == nil {
		t.Fatal("Probe not built")
	}
	byName := map[string]Storage{}
	for _, s := range probe.Storages {
		if s.Class != StorageLocalAutomatic {
			t.Fatalf("storage %q has class %q", s.Name, s.Class)
		}
		byName[s.Name] = s
	}
	for _, name := range []string{"fixed", "pair", "total", "limit"} {
		if _, ok := byName[name]; ok {
			t.Fatalf("%q materialized storage; immutable trivial values stay SSA:\n%v", name, probe.Storages)
		}
	}
	if s, ok := byName["counter"]; !ok || !s.Mutable {
		t.Fatalf("mutable counter needs storage, got %+v", probe.Storages)
	}
	if _, ok := byName["borrowed"]; ok {
		t.Fatalf("a shared borrow of an immutable local borrows its value root, not storage: %+v", probe.Storages)
	}
	if !hasValueRootBorrow(probe) {
		t.Fatalf("shared borrow of an immutable local must use place.value-root:\n%s", Format(module))
	}
	if s, ok := byName["slot"]; !ok || !s.Mutable || !s.AddressTaken {
		t.Fatalf("ref mut of a mutable local needs address-taken storage, got %+v", probe.Storages)
	}
}

// TestStoragePlacementVerifierRejectsUnjustifiedStorage rejects function
// storage outside local-automatic and immutable storage without an address,
// mutation or defer reason.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §25.
func TestStoragePlacementVerifierRejectsUnjustifiedStorage(t *testing.T) {
	cases := []struct {
		storage Storage
		want    string
	}{
		{Storage{ID: 1, Class: "static", Mutable: true}, "local-automatic only"},
		{Storage{ID: 1, Class: StorageLocalAutomatic}, "must stay SSA"},
	}
	for _, c := range cases {
		err := verifyStoragePlacement(c.storage)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%+v: got %v, want %q", c.storage, err, c.want)
		}
	}
	for _, ok := range []Storage{
		{ID: 1, Class: StorageLocalAutomatic, Mutable: true},
		{ID: 1, Class: StorageLocalAutomatic, AddressTaken: true},
		{ID: 1, Class: StorageLocalAutomatic, DeferInstance: true},
	} {
		if err := verifyStoragePlacement(ok); err != nil {
			t.Fatalf("%+v: %v", ok, err)
		}
	}
}

func hasValueRootBorrow(fn *Function) bool {
	for _, b := range fn.Blocks {
		for _, op := range b.Operations {
			if op.Kind == OpPlaceValueRoot {
				return true
			}
		}
	}
	return false
}
