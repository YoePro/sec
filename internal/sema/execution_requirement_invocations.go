package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// executionRequirementInvocation retains an inferred callable contract when
// transporting the value through a generic result loses its runtime target set.
// This is a contract dependency, never an invented executable call-graph edge.
// Rules: rules/concurrency/cancellation.md — §24A(4),(6),(9);
// rules/compiler/monomorphization.md — §8.3.
type executionRequirementInvocation struct {
	Body      CallableBodyID
	Direct    []string
	Origin    lexer.Token
	Source    lexer.Token
	Operation string
	Execution CallExecutionRelation
}

type resolvedExecutionRequirementInvocation struct {
	executionRequirementInvocation
	target CallableID
}

// recordExecutionRequirementInvocation defers an invocation's inferred contract
// until all bodies and concrete specializations have canonical graph identities.
// Constructing or transporting the value records no invocation requirement.
// Rules: rules/concurrency/cancellation.md — §24A(4),(6),(9).
func (a *Analyzer) recordExecutionRequirementInvocation(body CallableBodyID, call *ast.CallExpression) {
	if a.summaryPass || !a.callGraphPathReachable || a.currentCallable == "" {
		return
	}
	execution, recorded := a.callGraphExecutionForCall(call)
	if !recorded {
		return
	}
	source := callCalleeDefinitionToken(call)
	for _, previous := range a.executionRequirementInvocations[a.currentCallable] {
		if previous.Body == body && sameSourceToken(previous.Source, source) {
			return
		}
	}
	if a.executionRequirementInvocations == nil {
		a.executionRequirementInvocations = map[CallableID][]executionRequirementInvocation{}
	}
	a.executionRequirementInvocations[a.currentCallable] = append(a.executionRequirementInvocations[a.currentCallable], executionRequirementInvocation{
		Body: body, Source: source, Operation: "the invocation of " + call.Callee.String(), Execution: execution})
}

// resolveExecutionRequirementInvocations resolves contract-only dependencies.
// Existing exact synchronous graph edges retain their ordinary cause paths.
// Spawn contracts are retained for separate child-context validation; unknown
// bodies fail explicitly instead of becoming empty requirements.
// Rules: rules/concurrency/cancellation.md — §24A(4),(9)–(10);
// rules/compiler/compiler_pipeline.md — §32(2)–(4).
func (a *Analyzer) resolveExecutionRequirementInvocations() map[CallableID][]resolvedExecutionRequirementInvocation {
	result := map[CallableID][]resolvedExecutionRequirementInvocation{}
	for _, node := range a.callGraph.Nodes() {
		for _, invocation := range a.executionRequirementInvocations[node.ID] {
			if invocation.Body == "" && !sameStackExecution(invocation.Execution) {
				result[node.ID] = append(result[node.ID], resolvedExecutionRequirementInvocation{executionRequirementInvocation: invocation})
				continue
			}
			target, known := a.callGraph.bodyNodes[invocation.Body]
			_, hasNode := a.callGraph.nodes[target]
			if !known || !hasNode {
				a.reportCapabilityUnavailable(invocation.Source,
					"Declare an explicit require clause on the callable, or call a named native function whose execution contract is represented.",
					"cannot prove the inferred execution requirements for %s: callable body facts are unavailable", invocation.Operation)
				continue
			}
			represented := false
			for _, site := range a.callGraph.Outgoing(node.ID) {
				if !sameSourceToken(site.Source, invocation.Source) || site.Execution != invocation.Execution {
					continue
				}
				for _, existing := range site.Targets {
					if existing == target {
						represented = true
					}
				}
			}
			if represented && sameStackExecution(invocation.Execution) {
				continue
			}

			result[node.ID] = append(result[node.ID], resolvedExecutionRequirementInvocation{invocation, target})
		}
	}
	return result
}

// publishExecutionRequirementInvocations carries solved synchronous contracts
// into root checks and validates spawned contracts against child contexts,
// without claiming a discovered runtime target.
// Rules: rules/concurrency/cancellation.md — §24A(4),(6),(9).
func (a *Analyzer) publishExecutionRequirementInvocations(invocations map[CallableID][]resolvedExecutionRequirementInvocation, effective func(CallableID) executionRequirementSet) {
	for _, node := range a.callGraph.Nodes() {
		for _, invocation := range invocations[node.ID] {
			if !sameStackExecution(invocation.Execution) {
				required := effective(invocation.target)
				if invocation.Body == "" {
					required = executionRequirementSet{}
					for _, entry := range invocation.Direct {
						required.add(executionRequirementEntries[entry], requirementWitness{operation: "declared child contract", source: invocation.Origin})
					}
				}
				detached := executionRequirementSet{}
				for kind, witness := range required {
					if invocation.Body != "" {
						witness = a.executionRequirementDiagnosticWitness(invocation.target, kind, witness, effective)
					}
					detached[kind] = witness
				}
				a.checkSpawnExecutionRequirements(invocation, detached)
				continue
			}
			// A task requirement already includes cancellable. Publish the
			// canonical contract once, rather than duplicate root diagnostics.
			for _, entry := range requirementEntries(effective(invocation.target)) {
				kind := executionRequirementEntries[entry]
				site := executionRequirementSite{Kind: kind, Source: invocation.Source, Operation: invocation.Operation}
				duplicate := false
				for _, previous := range a.executionRequirements[node.ID] {
					if previous.Kind == kind && sameSourceToken(previous.Source, site.Source) {
						duplicate = true
						break
					}
				}
				if duplicate {
					continue
				}
				if a.executionRequirements == nil {
					a.executionRequirements = map[CallableID][]executionRequirementSite{}
				}
				a.executionRequirements[node.ID] = append(a.executionRequirements[node.ID], site)
			}
		}
	}
}
