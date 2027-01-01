package semantic

import (
	"os"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"strings"
	"testing"
)

// noPanicBodyFixture builds real initializer and lambda declarations using the
// ordinary verified pipeline; the source itself owns expected annotations.
// Rules: rules/foundations/attributes.md — Callable-body attachment (MD-030);
// rules/errors/panic.md §21; semantic_ir.md §55(3).
func noPanicBodyFixture(t *testing.T, name string) (*Module, string) {
	t.Helper()
	source, err := os.ReadFile("../../../testdata/semantic_ir/no_panic_bodies/" + name + ".sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(source), 27)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	return module, string(source)
}

// sourceBodyLine locates an independently authored source anchor, never an IR
// dump or inferred function name.
// Rules: rules/compiler/compiler_testing.md §§37,53–54.
func sourceBodyLine(t *testing.T, source, anchor string) int {
	t.Helper()
	index := strings.Index(source, anchor)
	if index < 0 || strings.Count(source, anchor) != 1 {
		t.Fatal("ambiguous/missing body anchor", anchor)
	}
	return strings.Count(source[:index], "\n") + 1
}

// TestInitAndLambdaNoPanicContract retains the attribute on each actual body,
// including generic init specialization, capture adapters and typed lambdas.
// Nearby or enclosing annotations never certify an unannotated callable body.
// Rules: applied md030-no-panic-attribute-placement-correction-20261017.md §9(5);
// rules/compiler/semantic_ir.md §55(3); rules/errors/panic.md §21.
func TestInitAndLambdaNoPanicContract(t *testing.T) {
	module, source := noPanicBodyFixture(t, "contracts")
	// Distinct line anchors are used because several bodies share a signature.
	expectations := []struct {
		anchor  string
		written bool
	}{
		{"init(value: bool)", true}, {"init()", false}, {"init(-> value: T)", true},
		{"let identity :=", true}, {"let captured :=", true}, {"let typed:", true},
		{"let unmarked :=", false}, {"return fn(item:", false}, {"fn MakePlain()", true}, {"fn Use(value:", false},
	}
	for _, test := range expectations {
		line := sourceBodyLine(t, source, test.anchor)
		found := 0
		for _, fn := range module.Functions {
			if fn.Location.Line != line || len(fn.Blocks) == 0 {
				continue
			}
			found++
			if fn.NoPanic != test.written || test.written && fn.NoPanicSource != "written" || !test.written && fn.NoPanicSource != "" {
				t.Errorf("%s (%s) contract=%v origin=%q, want written=%v", test.anchor, fn.ID, fn.NoPanic, fn.NoPanicSource, test.written)
			}
		}
		if found == 0 {
			t.Errorf("source body %q was not emitted", test.anchor)
		}
	}
	assertSerializationRoundTrip(t, module)
}

// TestInitAndLambdaNoPanicVerifier rejects missing evidence provenance and a
// forged guarantee on a body that can panic, before any serialization succeeds.
// Rules: rules/errors/panic.md §21; rules/compiler/semantic_ir.md §§55(3),106.
func TestInitAndLambdaNoPanicVerifier(t *testing.T) {
	for _, test := range []struct{ name, fixture, anchor, want string }{
		{"init missing source", "contracts", "init(value: bool)", "no guarantee source"},
		{"lambda missing source", "contracts", "let identity :=", "no guarantee source"},
		{"init contradiction", "contradictions", "init(value: bool)", "reaches panic"},
		{"lambda contradiction", "contradictions", "let fail :=", "reaches panic"},
	} {
		t.Run(test.name, func(t *testing.T) {
			module, source := noPanicBodyFixture(t, test.fixture)
			line := sourceBodyLine(t, source, test.anchor)
			found := false
			for _, fn := range module.Functions {
				if fn.Location.Line != line || len(fn.Blocks) == 0 {
					continue
				}
				found = true
				fn.NoPanic = true
				fn.NoPanicSource = "written"
				if strings.Contains(test.name, "missing source") {
					fn.NoPanicSource = ""
				}
			}
			if !found {
				t.Fatal("body not emitted")
			}
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("want %q, got %v", test.want, err)
			}
			if encoded, err := Serialize(module); err == nil || len(encoded) != 0 {
				t.Fatal("invalid contract was serialized", err)
			}
		})
	}
}

// TestInitAndLambdaNoPanicSemaRejectsContradiction establishes that the source
// annotation is verified before the builder receives it; a raw attribute is
// never sufficient evidence for either callable form.
// Rules: rules/errors/panic.md §21; applied MD-030 correction §§8(2),9(4).
func TestInitAndLambdaNoPanicSemaRejectsContradiction(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/semantic_ir/no_panic_bodies/contradictions.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, anchor := range []string{"    init(value: bool)", "    let fail :="} {
		t.Run(strings.TrimSpace(anchor), func(t *testing.T) {
			annotated := strings.Replace(string(source), anchor, "    @noPanic\n"+anchor, 1)
			parsed := parser.New(lexer.NewWithFile(annotated, "body.sec")).Parse()
			if parsed.HasErrors {
				t.Fatal(parsed.Diagnostics)
			}
			failures := sema.NewAnalyzer().Analyze(parsed.Program)
			found := false
			for _, failure := range failures {
				found = found || failure.ID == diagnostics.NoPanicViolation
			}
			if !found {
				t.Fatalf("unverified noPanic body was accepted: %v", failures)
			}
		})
	}
}
