package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// A fill count is unsigned or a non-negative compile-time constant; a signed
// runtime count or a negative constant is the mandatory S1267 error, for
// owning-array and string fill alike (MD-155, owner decision 2026-11-28).
// Rules: rules/compiler/compiler_known_members.md — § 50(2);
// rules/collections/collections.md — § 17.
func TestFillCountMustBeUnsignedOrNonNegativeConstant(t *testing.T) {
	valid := []string{
		"fn F(n: uint) Result[uint, CollectionError] {\n    let a: int[] := try fill(7, n)\n    return Ok(a.Len)\n}\n",
		"fn F(n: uint32) Result[uint, CollectionError] {\n    let a: int[] := try fill(7, n)\n    return Ok(a.Len)\n}\n",
		"fn F() Result[uint, CollectionError] {\n    let a: int[] := try fill(7, 5)\n    return Ok(a.Len)\n}\n",
		"fn F() Result[uint, CollectionError] {\n    let k := 3\n    let a: int[] := try fill(7, k)\n    return Ok(a.Len)\n}\n",
		"fn F() Result[uint, CollectionError] {\n    let a: int[] := try fill(7, 0)\n    return Ok(a.Len)\n}\n",
		"fn F(n: uint) Result[uint, CollectionError] {\n    let s: string := try fill(\"ab\", n)\n    return Ok(s.Len)\n}\n",
	}
	invalid := []struct{ body, message string }{
		{"fn F(n: int) Result[uint, CollectionError] {\n    let a: int[] := try fill(7, n)\n    return Ok(a.Len)\n}\n", "must be unsigned or a non-negative constant, got int"},
		{"fn F(n: int16) Result[uint, CollectionError] {\n    let a: int[] := try fill(7, n)\n    return Ok(a.Len)\n}\n", "must be unsigned or a non-negative constant, got int16"},
		{"fn F() Result[uint, CollectionError] {\n    let a: int[] := try fill(7, -1)\n    return Ok(a.Len)\n}\n", "must not be negative, got -1"},
		{"fn F() Result[uint, CollectionError] {\n    let mut k := 3\n    k = k + 1\n    let a: int[] := try fill(7, k)\n    return Ok(a.Len)\n}\n", "must be unsigned or a non-negative constant"},
		{"fn F(n: int) Result[uint, CollectionError] {\n    let s: string := try fill(\"ab\", n)\n    return Ok(s.Len)\n}\n", "must be unsigned or a non-negative constant, got int"},
	}
	analyze := func(body string) ([]Error, bool) {
		parsed := parser.New(lexer.NewWithFile("module main\n\n"+body+"\nfn main() int {\n    return 0\n}\n", "sample.sec")).Parse()
		a := NewAnalyzer()
		a.AssumeAllocationPolicy("hosted")
		return a.Analyze(parsed.Program), parsed.HasErrors
	}
	for _, body := range valid {
		if errs, parseErr := analyze(body); parseErr || len(errs) != 0 {
			t.Errorf("valid count rejected: %v\n%s", errs, body)
		}
	}
	for _, item := range invalid {
		errs, parseErr := analyze(item.body)
		if parseErr || len(errs) != 1 || !strings.Contains(errs[0].Message, item.message) || errs[0].ID != diagnostics.FillCountSigned {
			t.Errorf("want one S1267 %q, got %v\n%s", item.message, errs, item.body)
		}
	}
	definition, ok := diagnostics.Lookup(diagnostics.FillCountSigned)
	if !ok || !definition.Mandatory || definition.Name != "collections.fill-count-signed" {
		t.Fatalf("S1267 registry entry: %+v %v", definition, ok)
	}
}
