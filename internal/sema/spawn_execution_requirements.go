package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
)

// recordSpawnExecutionRequirements separates a child invocation's contract from
// creator-side argument/capture preparation. Process checking records no runtime
// graph edge and cannot authorize process creation.
// Rules: rules/concurrency/cancellation.md §24A(10); rules/concurrency/spawn.md §§8(6),16(6).
func (a *Analyzer) recordSpawnExecutionRequirements(typ Type, source lexer.Token, execution CallExecutionRelation, origin ...lexer.Token) {
	if a.summaryPass || a.currentCallable == "" || sameStackExecution(execution) {
		return
	}
	if typ.FunctionRequirementBody == "" && len(typ.FunctionRequirements) == 0 {
		return
	}
	if a.executionRequirementInvocations == nil {
		a.executionRequirementInvocations = map[CallableID][]executionRequirementInvocation{}
	}
	for _, previous := range a.executionRequirementInvocations[a.currentCallable] {
		if previous.Execution == execution && sameSourceToken(previous.Source, source) {
			return
		}
	}
	introduced := source
	if len(origin) > 0 {
		introduced = origin[0]
	}
	a.executionRequirementInvocations[a.currentCallable] = append(a.executionRequirementInvocations[a.currentCallable], executionRequirementInvocation{
		Origin: introduced, Body: typ.FunctionRequirementBody, Direct: append([]string(nil), typ.FunctionRequirements...), Source: source, Operation: "spawn child", Execution: execution,
	})
}

// recordSpawnCallRequirements records only the selected child invocation;
// nested argument/receiver evaluations retain synchronous creator requirements.
// Rules: rules/concurrency/spawn.md §16(6); cancellation.md §24A(10).
func (a *Analyzer) recordSpawnCallRequirements(typ Type, call *ast.CallExpression, origin ...lexer.Token) bool {
	if call != a.spawnCallExpression {
		return false
	}
	if len(origin) == 0 {
		if identifier, ok := call.Callee.(*ast.Identifier); ok {
			if symbol, found := a.symbols.lookup(identifier.Value); found {
				origin = []lexer.Token{symbol.Token}
			}
		}
	}
	a.recordSpawnExecutionRequirements(typ, callCalleeDefinitionToken(call), a.spawnCallExecution, origin...)
	return true
}

// checkSpawnExecutionRequirements checks the public child contract, including
// transported and open callables, independently of graph target discovery. Kind
// supplies task/thread/cancellable identity; a task physical-thread requirement
// needs selected target evidence, and a process needs its own bootstrap proof.
// Rules: rules/concurrency/cancellation.md §24A(10); rules/concurrency/spawn.md §§8(6),25(3);
// rules/corrections/applied/MD-138-callable-execution-requirements-v0.1.1-correction-2026-11-24-20261124.md §8 (T31-T36).
func (a *Analyzer) checkSpawnExecutionRequirements(invocation resolvedExecutionRequirementInvocation, required executionRequirementSet) {
	for _, entry := range requirementEntries(required) {
		kind := executionRequirementEntries[entry]
		reason := ""
		switch invocation.Execution {
		case CallExecutionSpawnTask:
			if kind == requiresPhysicalThread {
				fact, err := a.targetCapabilityPlan.PhysicalThreadCapability()
				if err != nil {
					reason = "the child has no verified physical-thread target contract: " + err.Error()
				} else if fact.Availability.Requirement() != layout.RequirementValid {
					reason = "the task child has no proven physical-thread context on the selected target/profile"
				}
			}
		case CallExecutionSpawnThread:
			if kind == requiresLogicalTask {
				reason = "a spawned thread is a physical thread, not a logical task"
			}
			if kind == requiresPhysicalThread {
				reason = a.physicalThreadRootDenial()
			}
		case CallExecutionSpawnProcess:
			switch kind {
			case requiresLogicalTask:
				reason = "a process child has no established logical task context"
			case requiresCancellableExecution:
				reason = "a process child has no established cancellable task or thread context"
			case requiresPhysicalThread:
				reason = "a process child has no verified physical-thread bootstrap contract; the creator's thread is not proof"
			}
		}
		if reason == "" {
			continue
		}
		id := diagnostics.SpawnExecutionRequirementMismatch
		witness := required[kind]
		before := len(a.errors)
		a.addErrorAtTokenWithMetadataAndPrevious(invocation.Source, witness.source, id,
			"Choose a spawn kind and target whose child context satisfies require("+entry+"); establish creator-side requirements separately. A missing static context is not a creation-failure Result variant.",
			"spawn child requires a current %s; %s; requirement from %s at %d:%d", executionRequirementNoun(kind), reason, witness.operation, witness.source.Line, witness.source.Column)
		if len(a.errors) > before {
			a.errors[len(a.errors)-1].RelatedLabel = "child execution requirement introduced here"
		}
	}
}
