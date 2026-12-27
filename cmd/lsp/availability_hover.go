package main

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// availabilityHover tells, on `is available`, whether control flow decides the
// test, and on every operation Sema lists as needing ownership state at run
// time, what is undecided and where the value may have ended. It reads
// ResolvedAvailabilityTestOf and RuntimeOwnershipRequirements only.
// Rules: rules/memory/ownership.md — §§ 21.3, 34; rules/tooling/lsp.md — "Hover".
func availabilityHover(program *ast.Program, analyzer *sema.Analyzer, token lexer.Token) string {
	if program == nil || analyzer == nil {
		return ""
	}
	lines := []string{}
	for _, node := range astNodesInProgram(program) {
		test, ok := node.(*ast.AvailabilityExpression)
		if !ok || !sameSourceToken(test.Token, token) {
			continue
		}
		if fact, found := analyzer.ResolvedAvailabilityTestOf(test); found && fact.StaticallyKnown {
			lines = append(lines, fmt.Sprintf("- `%s`: always %t here; decided at compile time", test.String(), fact.Value))
		}
	}
	for _, requirement := range analyzer.RuntimeOwnershipRequirements() {
		if sameSourceToken(requirement.Source, token) {
			lines = append(lines, runtimeOwnershipLine(analyzer, requirement))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\n**Availability**\n\n" + strings.Join(lines, "\n")
}

// runtimeOwnershipLine spells one operation that only the running program can
// decide.
// Rules: rules/memory/ownership.md — §§ 21.3, 34.
func runtimeOwnershipLine(analyzer *sema.Analyzer, requirement sema.RuntimeOwnershipRequirement) string {
	place := "`" + requirement.Place.String() + "`"
	text := ""
	switch requirement.Operation {
	case sema.RuntimeOwnershipTest:
		text = place + ": tested at run time"
	case sema.RuntimeOwnershipDiscard:
		text = place + ": destroys at run time only what is still held"
	case sema.RuntimeOwnershipReplacement:
		text = place + ": destroys the old value at run time only if one is still held"
	case sema.RuntimeOwnershipScopeExit:
		text = place + ": destroyed at run time on this exit (" + string(requirement.Exit) + ") only if still held"
	}
	ends := []string{}
	for _, end := range analyzer.AvailabilityEndsAffecting(requirement.Place) {
		// An exit at the end of a block is named by the block's start.
		if requirement.Exit != sema.CleanupExitFallthrough && end.Token.Line > requirement.Source.Line {
			continue
		}
		line := fmt.Sprint(end.Token.Line)
		if len(ends) == 0 || ends[len(ends)-1] != line {
			ends = append(ends, line)
		}
	}
	if len(ends) != 0 {
		text += "; the value may have ended on line " + strings.Join(ends, ", ")
	}
	return "- " + text
}
