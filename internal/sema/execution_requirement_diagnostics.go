package sema

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportCallableRequirementErasure gives a requirement-only mismatch its own
// identity after selection has failed; speculative compatibility stays silent.
// Ordinary signature, capability and nominal mismatches keep their diagnostics.
// Rules: rules/concurrency/cancellation.md §24A(7)-(8), §60(5); MD-138 §6(3)-(6).
func (a *Analyzer) reportCallableRequirementErasure(at lexer.Token, target, value Type, expr ast.Expression, format string, args ...any) bool {
	if target.Kind != FunctionType || value.Kind != FunctionType || callableRequirementsPending(target) || callableRequirementsPending(value) || callableRequirementsCompatible(target, value) {
		return false
	}
	if !canInitialize(withoutCallableRequirements(target), withoutCallableRequirements(value), expr) {
		return false
	}
	required := strings.Join(executionRequirementRepairEntries(target.FunctionRequirements, value.FunctionRequirements), ", ")
	help := "Preserve require(" + required + ") on the destination callable type (or a contract that implies it); a known target or current task cannot justify erasing the invocation contract."
	origin := lexer.Token{}
	token := expressionToken(expr)
	if definitions := a.DefinitionsAt(token.File, token.Line, token.Column); len(definitions) > 0 {
		origin = definitions[0]
	}
	// Definition-use bindings can be withheld during summary validation;
	// already resolved declaration tokens still provide a stable origin.
	if origin.Line == 0 {
		switch source := expr.(type) {
		case *ast.Identifier:
			if symbol, found := a.symbols.lookup(source.Value); found {
				origin = symbol.Token
			} else if functions := a.functions[source.Value]; len(functions) == 1 {
				origin = functions[0].Token
			}
		case *ast.LambdaExpression:
			origin = source.Token
			if source.ExecutionRequirements != nil {
				origin = source.ExecutionRequirements.Token
			}
		}
	}
	before := len(a.errors)
	a.addErrorAtTokenWithMetadataAndPrevious(at, origin, diagnostics.ExecutionRequirementErasure, help, format, args...)
	if len(a.errors) > before && origin.Line > 0 {
		a.errors[len(a.errors)-1].RelatedLabel = "source callable declared here"
	}
	return true
}

// executionRequirementDiagnosticWitness follows only represented synchronous or
// deferred requirement dependencies to an originating operation/public clause.
// It never follows spawn edges or invents a runtime target for an open contract.
// The chain is presentation evidence; canonical summaries are not mutated.
// Rules: rules/tooling/diagnostics.md §29(7); cancellation.md §60(5); MD-138 §10(7).
func (a *Analyzer) executionRequirementDiagnosticWitness(id CallableID, kind executionRequirementKind, witness requirementWitness, effective func(CallableID) executionRequirementSet) requirementWitness {
	seen := map[CallableID]bool{}
	var chain []string
	for id != "" && !seen[id] {
		seen[id] = true
		next := CallableID("")
		for _, site := range a.callGraph.Outgoing(id) {
			if !sameStackExecution(site.Execution) || !sameSourceToken(site.Source, witness.source) {
				continue
			}
			for _, target := range site.Targets {
				if _, ok := effective(target)[kind]; ok {
					next = target
					break
				}
			}
			if next != "" {
				break
			}
		}
		if next == "" {
			for _, invocation := range a.executionRequirementInvocations[id] {
				if !sameStackExecution(invocation.Execution) || !sameSourceToken(invocation.Source, witness.source) {
					continue
				}
				target, known := a.callGraph.bodyNodes[invocation.Body]
				if _, ok := effective(target)[kind]; known && ok {
					next = target
					break
				}
			}
		}
		if next == "" || seen[next] {
			break
		}
		chain = append(chain, a.callableDisplayName(next))
		witness = effective(next)[kind]
		id = next
	}
	if len(chain) > 0 {
		witness.operation += " (via " + strings.Join(chain, " -> ") + ")"
	}
	return witness
}

// executionRequirementRepairEntries strengthens a destination/declaration to
// cover all missing requirements without dropping its existing public contract.
// Rules: rules/concurrency/cancellation.md §24A(2),(5),(7)-(8), §60(5).
func executionRequirementRepairEntries(declared, required []string) []string {
	set := executionRequirementSet{}
	for _, entries := range [][]string{declared, required} {
		for _, entry := range entries {
			if kind, known := executionRequirementEntries[entry]; known {
				set.add(kind, requirementWitness{})
			}
		}
	}
	return requirementEntries(set)
}
