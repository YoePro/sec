package main

import (
	"strings"
	"unicode"

	"sec/internal/ast"
	"sec/internal/sema"
)

// executionRequirementEntriesForCompletion is exactly the Sec 0.1.1 clause
// vocabulary (cancellation.md § 24A(1)).
var executionRequirementEntriesForCompletion = []struct{ label, detail string }{
	{"task", "require a current logical task (implies cancellable)"},
	{"thread", "require a current physical thread context"},
	{"cancellable", "require current cancellable execution"},
}

// requireClauseCompletionItems offers exactly task, thread and cancellable
// inside an open require(...) clause: the cursor follows `require(` with only
// entry names, commas, whitespace and comments before it.
// Rules: rules/tooling/lsp.md — § 13(3); rules/concurrency/cancellation.md — § 59(8).
func requireClauseCompletionItems(text string, offset int) ([]completionItem, bool) {
	if offset < 0 || offset > len(text) {
		return nil, false
	}
	before := text[:offset]
	start := strings.LastIndex(before, "require(")
	if start < 0 || start > 0 && isIdentifierByte(before[start-1]) {
		return nil, false
	}
	inside := before[start+len("require("):]
	for _, line := range strings.Split(inside, "\n") {
		if comment := strings.Index(line, "//"); comment >= 0 {
			line = line[:comment]
		}
		for _, r := range line {
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == ',' || unicode.IsSpace(r)) {
				return nil, false
			}
		}
	}
	items := make([]completionItem, 0, len(executionRequirementEntriesForCompletion))
	for _, entry := range executionRequirementEntriesForCompletion {
		items = append(items, completionItem{Label: entry.label, Kind: 14, Detail: entry.detail})
	}
	return items, true
}

// executionContractLines renders a callable's declared contract and its
// body's inferred requirements in clause spelling, marking inference.
// Rules: rules/tooling/lsp.md — § 13(3); rules/concurrency/cancellation.md — § 59(8).
func executionContractLines(analyzer *sema.Analyzer, id sema.CallableID) []string {
	contract, ok := analyzer.ExecutionContractOf(id)
	if !ok {
		return nil
	}
	return executionContractDisplayLines(contract)
}

// executionContractDisplayLines formats a canonical resolved summary shared by
// declaration hover and exact concrete-call signature help.
// Rules: rules/tooling/lsp.md — §13(3); rules/concurrency/cancellation.md — §59(8).
func executionContractDisplayLines(contract sema.ResolvedExecutionContract) []string {
	inferred := contract.InferredClause()
	switch {
	case contract.Declared && inferred != "" && inferred != contract.Clause:
		return []string{"Execution requirements: `" + contract.Clause + "` (declared)", "Body requires: `" + inferred + "` (inferred)"}
	case contract.Declared:
		return []string{"Execution requirements: `" + contract.Clause + "` (declared)"}
	case inferred != "":
		return []string{"Execution requirements: `" + inferred + "` (inferred)"}
	}
	return nil
}

// ordinarySignatureHelp shows the resolved native callable of a call with its
// parameters, result and execution-requirement contract: a declared clause
// is part of the signature label, an inferred one is documented as inferred.
// Rules: rules/tooling/lsp.md — "Signature help", § 13(3); rules/concurrency/cancellation.md — § 59(8).
func ordinarySignatureHelp(analyzer *sema.Analyzer, call *ast.CallExpression, active int) (signatureHelp, bool) {
	selected, ok := analyzer.ResolvedCallTarget(call)
	if !ok || selected.Function.Name == "" || selected.Function.CompilerKnownID != "" {
		return signatureHelp{}, false
	}
	function := selected.Function
	parameters := make([]parameterInformation, 0, len(function.Parameters))
	labels := make([]string, 0, len(function.Parameters))
	for _, parameter := range sema.DeclaredParameters(function) {
		label := initializerParameterLabel(parameter)
		labels = append(labels, label)
		parameters = append(parameters, parameterInformation{Label: label})
	}
	if function.CVariadic {
		// Every extra argument of a C variadic call belongs to the bare `...`
		// (ffi.md § 26).
		labels = append(labels, "...")
		parameters = append(parameters, parameterInformation{Label: "..."})
	}
	name := function.Name
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	label := "fn " + name + "(" + strings.Join(labels, ", ") + ")"
	if function.ReturnType.Kind != "" && function.ReturnType.Kind != sema.VoidType {
		label += " " + lspTypeName(function.ReturnType)
	}
	var documentation []string
	clause := ""
	// Interface/constraint members have a fixed clause without a native body.
	if len(function.ExecutionRequirements) != 0 {
		clause = "require(" + strings.Join(function.ExecutionRequirements, ", ") + ")"
		documentation = []string{"Execution requirements: `" + clause + "` (declared)"}
	}
	// Generic instances share source tokens with their template and siblings;
	// select by canonical semantic identity, never an arbitrary declaration hit.
	if contract, found := analyzer.ExecutionContractForFunction(function); found {
		if lines := executionContractDisplayLines(contract); len(lines) != 0 {
			documentation = lines
		}
		if contract.Declared {
			clause = contract.Clause
		}
	}
	if clause != "" {
		label += " " + clause
	}

	if len(parameters) == 0 {
		active = 0
	} else if active >= len(parameters) {
		active = len(parameters) - 1
	}
	return signatureHelp{Signatures: []signatureInformation{{Label: label, Parameters: parameters,
		Documentation: markupContent{Kind: "markdown", Value: strings.Join(documentation, "\n\n")}}}, ActiveParameter: active}, true
}
