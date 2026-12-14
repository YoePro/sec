package sema

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/diagnostics"
)

// reportUnusedCaptures rejects a capture(...) entry that the lambda body
// never uses (S3105, owner decision 2026-12-09). A use is any occurrence in
// the body — including a nested lambda's own capture — that resolves to the
// captured binding; an occurrence the analysis cannot resolve counts as a
// use. A move capture of an owner whose destruction is observable is exempt:
// the environment keeps that value alive until the closure is destroyed
// (§ 22(3)). Only user sources are reported.
// Rules: rules/tooling/diagnostics.md — §§ 22(2)-(5a); rules/declarations/lambda-functions.md — § 15.
func (a *Analyzer) reportUnusedCaptures(program *ast.Program) {
	_ = walk.Inspect(program, func(node any) error {
		lambda, ok := node.(*ast.LambdaExpression)
		if !ok || lambda == nil || lambda.Body == nil {
			return nil
		}
		for _, capture := range lambda.Captures {
			if capture.Name == nil || !a.userSource(capture.Name.Token) {
				continue
			}
			if a.captureUsedInBody(lambda, capture) {
				continue
			}
			if capture.Mode == ast.LambdaCaptureMove && a.capturedDestructionIsObservable(capture) {
				continue
			}
			a.addErrorAtTokenWithMetadata(capture.Name.Token, diagnostics.UnusedCapture,
				"Remove `"+capture.Name.Value+"` from the capture list, or use it in the lambda body.",
				"capture %s is never used in the lambda body", capture.Name.Value)
		}
		return nil
	})
}

// captureUsedInBody reports whether any occurrence of the captured name in
// the lambda body resolves to the capture or to the binding it captures.
// Rules: rules/tooling/diagnostics.md §§22(2)–(5a); rules/declarations/lambda-functions.md §15; rules/memory/destruction.md — observable destruction.
func (a *Analyzer) captureUsedInBody(lambda *ast.LambdaExpression, capture ast.LambdaCapture) bool {
	captureKey := sourceTokenLocation(capture.Name.Token)
	targets := map[sourceTokenKey]bool{captureKey: true}
	for _, definition := range a.definitionTokens[captureKey] {
		targets[sourceTokenLocation(definition)] = true
	}
	used := false
	resolves := func(identifier *ast.Identifier) {
		if identifier == nil || identifier.Value != capture.Name.Value {
			return
		}
		definitions := a.definitionTokens[sourceTokenLocation(identifier.Token)]
		if len(definitions) != 1 || targets[sourceTokenLocation(definitions[0])] {
			used = true
		}
	}
	_ = walk.Inspect(lambda.Body, func(node any) error {
		switch node := node.(type) {
		case *ast.Identifier:
			resolves(node)
		case *ast.LambdaExpression:
			if node != nil {
				for _, nested := range node.Captures {
					resolves(nested.Name)
				}
			}
		}
		return nil
	})
	return used
}

// capturedDestructionIsObservable reports a captured binding whose type has
// an observable destruction (or cannot be resolved, conservatively).
// Rules: rules/tooling/diagnostics.md §§22(2)–(5a); rules/declarations/lambda-functions.md §15; rules/memory/destruction.md — observable destruction.
func (a *Analyzer) capturedDestructionIsObservable(capture ast.LambdaCapture) bool {
	definitions := a.definitionTokens[sourceTokenLocation(capture.Name.Token)]
	if len(definitions) != 1 {
		return true
	}
	captured, resolved := a.bindingFacts[sourceTokenLocation(definitions[0])]
	return !resolved || destructionIsObservable(captured.Type)
}
