package sema

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/diagnostics"
)

// reportUnusedParameters rejects a parameter of an ordinary function, method
// or lambda that no read, write, move, borrow, capture or discard ever reaches
// (S3103, owner decision 2026-12-09). Both proofs must agree: the
// parameter-usage summary records no use, and no occurrence resolves to the
// parameter. A parameter whose existence a contract fixes is exempt (§ 22(7)):
// methods of an impl with an implements list, extern and ABI-exported
// definitions, link-named and interrupt/section-placed functions, `main`,
// functions or methods referenced as values (callback or function-type
// conversion), and every lambda except one bound by an untyped local `let`
// whose name is only ever called directly. Owners with observable
// destruction are exempt (§ 22(3)). Only user sources are reported.
// Rules: rules/tooling/diagnostics.md — §§ 22(2)-(3), 22(5a), 22(6)-(8); rules/analysis/parameter_usage_analysis.md.
func (a *Analyzer) reportUnusedParameters(program *ast.Program) {
	used := map[sourceTokenKey]bool{}
	for use, definitions := range a.definitionTokens {
		if len(definitions) != 1 {
			continue
		}
		if definition := sourceTokenLocation(definitions[0]); definition != use {
			used[definition] = true
		}
	}
	summarized := map[sourceTokenKey]bool{}
	if a.parameterUsageAnalysis != nil {
		for _, summary := range a.parameterUsageAnalysis.Summaries() {
			for _, parameter := range summary.Parameters {
				if len(parameter.Uses) != 0 {
					summarized[sourceTokenLocation(parameter.Declaration)] = true
				}
			}
		}
	}
	values := functionValueNames(program)
	check := func(owner string, parameters []*ast.Parameter, lambda bool) {
		for _, parameter := range parameters {
			if parameter == nil || parameter.Name == nil || parameter.Name.Value == "_" {
				continue
			}
			token := parameter.Name.Token
			key := sourceTokenLocation(token)
			if token.Line == 0 || used[key] || summarized[key] || !a.userSource(token) {
				continue
			}
			binding, resolved := a.bindingFacts[key]
			if !resolved || (binding.Kind != BindingParameter && !lambda) || destructionIsObservable(binding.Type) {
				continue
			}
			a.addErrorAtTokenWithMetadata(token, diagnostics.UnusedParameter,
				"Remove the parameter and its arguments, or use it; Sec has no underscore or prefix spelling that suppresses this error.",
				"parameter %s of %s is never used", token.Lexeme, owner)
		}
	}
	checkFunction := func(function *ast.FunctionDeclaration) {
		if function == nil || function.Name == nil || function.Body == nil || function.Extern ||
			function.ABI != "" || function.LinkName != "" || values[function.Name.Value] || hasFixedSignatureAttribute(function.Attributes) {
			return
		}
		check(function.Name.Value, function.Parameters, false)
	}
	for _, statement := range program.Statements {
		switch statement := statement.(type) {
		case *ast.FunctionDeclaration:
			if statement != nil && statement.Name != nil && statement.Name.Value != "main" {
				checkFunction(statement)
			}
		case *ast.ImplStatement:
			if statement == nil || len(statement.Implements) != 0 {
				continue
			}
			for _, member := range statement.Members {
				if function, ok := member.(*ast.FunctionDeclaration); ok {
					checkFunction(function)
				}
			}
		}
	}
	_ = walk.Inspect(program, func(node any) error {
		let, ok := node.(*ast.LetStatement)
		if !ok || let == nil || let.Name == nil || let.Type != nil || values[let.Name.Value] {
			return nil
		}
		if lambda, ok := let.Value.(*ast.LambdaExpression); ok && lambda != nil && lambda.Body != nil {
			check("lambda "+let.Name.Value, lambda.Parameters, true)
		}
		return nil
	})
}

// hasFixedSignatureAttribute reports placement and linkage attributes whose
// hardware, linker or ABI contract fixes the parameter list (§ 22(7)).
func hasFixedSignatureAttribute(attributes []*ast.Attribute) bool {
	for _, attribute := range attributes {
		if attribute == nil || attribute.Name == nil {
			continue
		}
		switch attribute.Name.Value {
		case "isr", "interrupt", "link", "section", "export":
			return true
		}
	}
	return false
}

// functionValueNames collects every function, method or local name that
// occurs other than as the direct callee of a call: such a callable may be
// converted to a function type whose contract fixes its parameters. Names are
// compared by spelling, so the exemption over-approximates.
// Rules: rules/tooling/diagnostics.md §§22(2),22(5a),22(7); rules/declarations/functions.md — parameter declarations.
func functionValueNames(program *ast.Program) map[string]bool {
	callees := map[any]bool{}
	_ = walk.Inspect(program, func(node any) error {
		if call, ok := node.(*ast.CallExpression); ok && call != nil {
			if call.Callee != nil {
				callees[call.Callee] = true
				if member, ok := call.Callee.(*ast.MemberExpression); ok && member != nil && member.Property != nil {
					callees[member.Property] = true
				}
			}
			if call.Function != nil {
				callees[call.Function] = true
			}
		}
		return nil
	})
	declared := map[any]bool{}
	_ = walk.Inspect(program, func(node any) error {
		switch node := node.(type) {
		case *ast.FunctionDeclaration:
			if node != nil && node.Name != nil {
				declared[node.Name] = true
			}
		case *ast.LetStatement:
			if node != nil && node.Name != nil {
				declared[node.Name] = true
			}
		}
		return nil
	})
	values := map[string]bool{}
	_ = walk.Inspect(program, func(node any) error {
		switch node := node.(type) {
		case *ast.Identifier:
			if node != nil && !callees[node] && !declared[node] {
				values[lastQualifiedSegment(node.Value)] = true
			}
		case *ast.MemberExpression:
			if node != nil && !callees[node] && node.Property != nil {
				values[node.Property.Value] = true
				callees[node.Property] = true
			}
		}
		return nil
	})
	return values
}

// lastQualifiedSegment extracts the declaration name used by conservative callback-use detection.
// Rules: rules/tooling/diagnostics.md §§22(2),22(5a),22(7); rules/declarations/functions.md — parameter declarations.
func lastQualifiedSegment(name string) string {
	for index := len(name) - 1; index >= 0; index-- {
		if name[index] == '.' {
			return name[index+1:]
		}
	}
	return name
}
