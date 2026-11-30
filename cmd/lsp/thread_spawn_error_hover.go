package main

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// threadSpawnErrorVariantHover presents a resolved enum value even when the
// builtin fallback has no source declaration token. No spelling-only lookup or
// source parsing supplies the owning type.
// Rules: rules/tooling/lsp.md — "Hover", "One semantic source of truth";
// rules/concurrency/thread_local.md — §38(1–5).
func threadSpawnErrorVariantHover(program *ast.Program, analyzer *sema.Analyzer, use lexer.Token) (string, bool) {
	for _, node := range astNodesInProgram(program) {
		member, ok := node.(*ast.MemberExpression)
		if !ok || member.Property == nil || !sameSourceToken(member.Property.Token, use) {
			continue
		}
		variant, resolved := analyzer.ResolvedEnumCaseOf(member)
		if !resolved {
			continue
		}
		if explanation := sema.ThreadSpawnErrorExplanation(variant.EnumType, variant.Name); explanation != "" {
			return "```sec\n" + lspTypeName(variant.EnumType) + "." + variant.Name + "\n```\n\n" + explanation, true
		}
	}
	return "", false
}
