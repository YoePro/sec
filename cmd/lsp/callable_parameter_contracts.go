package main

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// callableValueSignatureHelp projects the compiler-owned invocation type:
// argument consuming modes and a final native pack remain independent of
// environment capability. It never guesses a concrete target or parameter names.
// Rules: rules/tooling/lsp.md — Signature help;
// rules/declarations/lambda-functions.md — §§7,11,30.
func callableValueSignatureHelp(analyzer *sema.Analyzer, call *ast.CallExpression, active int) (signatureHelp, bool) {
	typ, known := analyzer.ResolvedTypeOf(call.Callee)
	if !known || typ.Kind != sema.FunctionType && typ.Kind != sema.ForeignFunctionType {
		return signatureHelp{}, false
	}
	parameters := make([]parameterInformation, len(typ.FunctionParameterTypes))
	for i, parameter := range typ.FunctionParameterTypes {
		label := lspTypeName(parameter)
		if sema.FunctionParameterIsConsuming(typ, i) {
			label = "-> " + label
		}
		if typ.FunctionVariadic && i == len(parameters)-1 {
			label = "..." + label
		}
		parameters[i] = parameterInformation{Label: label}
	}
	if typ.FunctionCVariadic {
		// Every extra argument belongs to the bare `...` (ffi.md § 26).
		parameters = append(parameters, parameterInformation{Label: "..."})
	}
	if len(parameters) == 0 {
		active = 0
	} else if active >= len(parameters) {
		active = len(parameters) - 1
	}
	return signatureHelp{Signatures: []signatureInformation{{Label: sema.TypeDisplayName(typ), Parameters: parameters}}, ActiveParameter: active}, true
}
