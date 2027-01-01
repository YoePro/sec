package sema

import (
	"path/filepath"
	"sort"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportUnusedDeclarations runs every non-use proof (S3101-S3107) once the
// analysis has otherwise succeeded: unresolved uses in invalid code are no
// proof of non-use, and one proof must not suppress another (§ 22(5)). A part
// the parser recovered from is such code: its uses were never resolved.
// Rules: rules/tooling/diagnostics.md — §§ 22(5), 22(5a).
func (a *Analyzer) reportUnusedDeclarations(program *ast.Program) {
	if a == nil || program == nil {
		return
	}
	for _, err := range a.errors {
		if err.Severity == diagnostics.SeverityError || err.Severity == "" {
			return
		}
	}
	for _, recovered := range a.recoveryAdmission {
		if recovered {
			return
		}
	}
	a.reportUnusedLocalBindings(program)
	a.reportUnusedPatternBindings()
	a.reportUnusedCaptures(program)
	a.reportUnusedGenericParameters(program)
	a.reportUnusedImports(program)
	a.reportUnusedParameters(program)
	a.reportUnusedPrivateSymbols(program)
	a.reportDeadStores(program)
}

// reportUnusedLocalBindings rejects a local `let mut` (S3101) or immutable
// `let` (S3102) whose value no read, move, borrow, capture or discard ever
// reaches (owner decisions 2026-12-09). An occurrence that is only the whole
// target of an assignment is a write, not a use; for a reference or view
// binding every occurrence counts, because writing through it is observable.
// An owner whose destruction is observable is exempt (§ 22(3)). Only user
// (and unprovenanced) sources are reported, and only when the analysis
// reported no other error: unresolved uses in invalid code are no proof of
// non-use (§ 22(5)). Module-level statics, pattern bindings and parameters
// are owned by other analyses.
// Rules: rules/tooling/diagnostics.md — §§ 22(1)-(3), 22(5), 22(5a); rules/control-flow/discard.md — § 28.
func (a *Analyzer) reportUnusedLocalBindings(program *ast.Program) {
	moduleLevel := map[*ast.LetStatement]bool{}
	for _, statement := range program.Statements {
		switch statement := statement.(type) {
		case *ast.LetStatement:
			moduleLevel[statement] = true
		case *ast.LetGroupStatement:
			if statement == nil {
				continue
			}
			for _, let := range statement.Lets {
				moduleLevel[let] = true
			}
		case *ast.ImplStatement:
			if statement == nil {
				continue
			}
			for _, member := range statement.Members {
				if let, ok := member.(*ast.LetStatement); ok {
					moduleLevel[let] = true
				}
			}
		}
	}
	var locals []*ast.LetStatement
	writes := map[sourceTokenKey]bool{}
	_ = walk.Inspect(program, func(node any) error {
		switch node := node.(type) {
		case *ast.LetStatement:
			if node != nil && !moduleLevel[node] && !node.Static && node.Name != nil && node.Name.Value != "_" {
				locals = append(locals, node)
			}
		case *ast.AssignmentStatement:
			if node != nil {
				if target, ok := node.Target.(*ast.Identifier); ok && target != nil {
					writes[sourceTokenLocation(target.Token)] = true
				}
			}
		}
		return nil
	})
	used := map[sourceTokenKey]bool{}
	written := map[sourceTokenKey]bool{}
	for use, definitions := range a.definitionTokens {
		if len(definitions) != 1 {
			continue
		}
		definition := sourceTokenLocation(definitions[0])
		if definition == use {
			continue
		}
		if writes[use] {
			written[definition] = true
			continue
		}
		used[definition] = true
	}
	sort.SliceStable(locals, func(i, j int) bool {
		left, right := locals[i].Name.Token, locals[j].Name.Token
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		return left.Column < right.Column
	})
	for _, let := range locals {
		token := let.Name.Token
		key := sourceTokenLocation(token)
		binding, resolved := a.bindingFacts[key]
		if !resolved || binding.Kind != BindingLocal || used[key] || !a.userSource(token) {
			continue
		}
		if written[key] && localWritesAreObservable(binding.Type) {
			continue
		}
		if destructionIsObservable(binding.Type) || a.closureEnvironmentDestructionIsObservable(let.Value) {
			continue
		}
		a.reportUnusedLocal(token, let.Mutable)
	}
}

// reportUnusedLocal emits S3101 for a `let mut` and S3102 for a `let`.
// Rules: rules/tooling/diagnostics.md — §§ 22(4), 22(5a).
func (a *Analyzer) reportUnusedLocal(token lexer.Token, mutable bool) {
	help := "Use the value, remove the declaration, or write `discard " + token.Lexeme + "` after it to document that it is intentionally unused."
	if mutable {
		a.addErrorAtTokenWithMetadata(token, diagnostics.UnusedLocalVariable, help, "local variable %s is declared but its value is never used", token.Lexeme)
		return
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.UnusedLocalConstant, help, "local constant %s is declared but its value is never used", token.Lexeme)
}

// userSource reports a token of a user (or unprovenanced test) source;
// compiler-owned core, standard-library and platform bodies are diagnosed by
// their owners, not reported to the importing program (§ 22(5a)).
func (a *Analyzer) userSource(token lexer.Token) bool {
	provenance := a.sourceProvenance[filepath.Clean(token.File)]
	return provenance == "" || provenance == ast.SourceUser
}

// localWritesAreObservable reports a binding through which an assignment
// writes storage outside the local itself.
// Rules: rules/tooling/diagnostics.md — § 22(5a) (a write alone is not a use).
func localWritesAreObservable(typ Type) bool {
	switch typ.Kind {
	case ReferenceType, SliceType, StringViewType:
		return true
	}
	return false
}

// destructionIsObservable reports an owner whose end of lifetime has an
// effect beyond releasing memory: a custom free anywhere in its destruction,
// a compiler-known resource, a prepared reservation, or a plan the compiler
// cannot resolve (conservatively).
// Rules: rules/tooling/diagnostics.md — § 22(3); rules/memory/destruction.md.
func destructionIsObservable(typ Type) bool {
	if typ.Kind == InvalidType {
		return true
	}
	plans := ResolveDestructionPlans(typ)
	for _, id := range plans.IDs() {
		plan, _ := plans.Plan(id)
		if plan.CustomFree {
			return true
		}
		switch plan.Kind {
		case DestructionResource, DestructionPreparedOwner, DestructionUnsupported:
			return true
		}
	}
	return false
}

// closureEnvironmentDestructionIsObservable reports a closure whose
// environment owns a moved capture with observable destruction: releasing the
// unused closure releases that value (§ 22(3)).
// Rules: rules/tooling/diagnostics.md — § 22(3); rules/analysis/closure_analysis.md — § 24.
func (a *Analyzer) closureEnvironmentDestructionIsObservable(value ast.Expression) bool {
	lambda, ok := a.convertedOperand(value).(*ast.LambdaExpression)
	if !ok || lambda == nil {
		return false
	}
	for _, capture := range lambda.Captures {
		if capture.Mode != ast.LambdaCaptureMove || capture.Name == nil {
			continue
		}
		definitions := a.definitionTokens[sourceTokenLocation(capture.Name.Token)]
		if len(definitions) != 1 {
			return true
		}
		captured, resolved := a.bindingFacts[sourceTokenLocation(definitions[0])]
		if !resolved || destructionIsObservable(captured.Type) {
			return true
		}
	}
	return false
}
