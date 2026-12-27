package main

import (
	"strings"
	"testing"

	"sec/internal/sema"
)

// Hover names every guarantee a foreign declaration only promises, and says so.
// Rules: rules/platform/ffi.md — § 42.
func TestFunctionHoverNamesTrustedForeignContracts(t *testing.T) {
	for _, test := range []struct {
		function sema.Function
		want     string
	}{
		{sema.Function{Name: "F"}, ""},
		{sema.Function{Name: "F", TrustedNoPanic: true}, "Trusted foreign contract: `@noPanic` (declared, not verified by the compiler)"},
		{sema.Function{Name: "F", TrustedNoAlloc: true, TrustedNoBlock: true}, "Trusted foreign contract: `@noAlloc`, `@noBlock` (declared, not verified by the compiler)"},
	} {
		contents := functionHoverContents([]sema.Function{test.function}, nil, "")
		if test.want == "" && strings.Contains(contents, "Trusted") || !strings.Contains(contents, test.want) {
			t.Errorf("hover = %q, want %q", contents, test.want)
		}
	}
}
