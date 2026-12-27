package main

import (
	"fmt"
	"sec/internal/ast"
	"sec/internal/sema"
	"strings"
)

// functionHoverContents renders resolved signatures with their static receiver
// category and documentation, retaining trusted foreign contract provenance.
// Rules: rules/declarations/static.md — §9; rules/tooling/lsp.md — "Hover";
// rules/platform/ffi.md — §42.
func functionHoverContents(functions []sema.Function, program *ast.Program, sourcePath string) string {
	lines := make([]string, 0, len(functions)+2)
	for _, function := range functions {
		params := make([]string, 0, len(function.Parameters))
		for _, parameter := range sema.DeclaredParameters(function) {
			params = append(params, initializerParameterLabel(parameter))
		}
		if function.CVariadic {
			params = append(params, "...")
		}
		prefix := "fn"
		if function.Static {
			prefix = "static fn"
		}
		lines = append(lines, fmt.Sprintf("%s %s%s(%s) %s", prefix, function.Name, genericHeaderDisplay(function.GenericParameters, function.GenericConstraints, function.GenericTypePack), strings.Join(params, ", "), lspTypeName(function.ReturnType)))
	}
	contents := "```sec\n" + strings.Join(lines, "\n") + "\n```"
	// rules/platform/ffi.md §42: a guarantee on an extern declaration is a
	// trusted foreign contract, not a compiler-verified one; hover keeps that.
	if len(functions) == 1 {
		var trusted []string
		for _, contract := range []struct {
			name  string
			holds bool
		}{{"noAlloc", functions[0].TrustedNoAlloc}, {"noBlock", functions[0].TrustedNoBlock}, {"noPanic", functions[0].TrustedNoPanic}} {
			if contract.holds {
				trusted = append(trusted, "`@"+contract.name+"`")
			}
		}
		if len(trusted) != 0 {
			contents += "\n\nTrusted foreign contract: " + strings.Join(trusted, ", ") + " (declared, not verified by the compiler)"
		}
	}
	if len(functions) == 1 && functionSourceMatches(functions[0], sourcePath) {
		if doc := functionDocumentation(program, functions[0].Token); doc != "" {
			contents += "\n\n" + doc
		}
	}
	return contents
}
