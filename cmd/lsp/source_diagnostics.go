package main

import (
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// analyze projects parser and shared compiler diagnostics for one document.
// A rename simulation has its own text/overlay identity and cannot mutate the
// original analysis. The lease ends before the next snapshot is requested.
// Rules: rules/tooling/lsp.md — §§5.3,7,15; rules/tooling/diagnostics.md.
func analyze(uri string, text string, overlays ...sourceOverlay) []diagnostic {
	path := pathFromURI(uri)
	if isProjectManifest(path) {
		return analyzeProjectManifest(uri, text, firstSourceOverlay(overlays))
	}
	l := lexer.NewWithFile(text, path)
	p := parser.New(l)
	parseResult := p.Parse()
	program := parseResult.Program

	diagnostics := []diagnostic{}
	for _, parserError := range parseResult.Diagnostics {
		diagnostics = append(diagnostics, structuredParserDiagnostic(parserError, text))
	}
	if parseResult.Fatal {
		return diagnostics
	}
	result, release := cachedLSPAnalysisResult(uri, text, program, firstSourceOverlay(overlays))
	defer release()
	importErrors := result.importErrors
	for _, err := range importErrors {
		if diagnosticBelongsToSource(err, path) {
			diagnostics = append(diagnostics, semaDiagnosticWithSources(err, 1, uri, text, firstSourceOverlay(overlays)))
		}
	}
	if len(importErrors) != 0 {
		return diagnostics
	}

	analyzer := result.analyzer
	for _, err := range result.semanticErrors {
		if diagnosticBelongsToSource(err, path) && !semanticDiagnosticComesFromRecovery(err, parseResult.Recovery, text) && !nonUseProofNeedsValidSyntax(err, len(parseResult.Diagnostics) != 0) {
			diagnostics = append(diagnostics, semaDiagnosticWithSources(err, 1, uri, text, firstSourceOverlay(overlays)))
		}
	}
	for _, warning := range analyzer.Warnings() {
		if diagnosticBelongsToSource(warning, path) {
			diagnostics = append(diagnostics, semaDiagnosticWithSources(warning, 2, uri, text, firstSourceOverlay(overlays)))
		}
	}
	for _, advisory := range analyzer.UnsafeAdvisories() {
		if diagnosticBelongsToSource(advisory, path) {
			diagnostics = append(diagnostics, semaDiagnosticWithSources(advisory, 3, uri, text, firstSourceOverlay(overlays)))
		}
	}
	diagnostics = append(diagnostics, pitfallDiagnostics(analyzer, uri, text, firstSourceOverlay(overlays), pitfallDiagnosticSettings{})...)
	return diagnostics
}

// nonUseProofNeedsValidSyntax drops an unused-declaration proof from a
// document with parser diagnostics: the malformed region may hold the use.
// Rules: rules/tooling/diagnostics.md — §§ 22(5), 22(5a).
func nonUseProofNeedsValidSyntax(err sema.Error, syntaxInvalid bool) bool {
	return syntaxInvalid && diagnostics.IsNonUseProof(err.ID)
}

func semanticDiagnosticComesFromRecovery(err sema.Error, recovery []parser.RecoveryEvent, text string) bool {
	if err.Line <= 0 || err.Column <= 0 {
		return false
	}
	location := diagnosticTokenStart(text, lexer.Token{Line: err.Line, Column: err.Column})
	for _, event := range recovery {
		if event.Start.Line <= 0 || event.Start.Column <= 0 || event.End.Line <= 0 || event.End.Column <= 0 {
			continue
		}
		start := diagnosticTokenStart(text, event.Start)
		end := diagnosticTokenRange(event.End, text).End
		if comparePosition(location, start) >= 0 && comparePosition(location, end) < 0 {
			return true
		}
	}
	return false
}
