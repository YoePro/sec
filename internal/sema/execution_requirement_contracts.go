package sema

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// requiresPhysicalThread: Thread.Current() needs a physical thread context
// (cancellation.md § 24A(4)). Execution roots keep their own target-profile
// check; this kind exists for contract inference and verification.
const requiresPhysicalThread executionRequirementKind = "physical-thread"

// executionRequirementEntries maps the Sec 0.1.1 clause vocabulary to the
// inferred requirement kinds (cancellation.md § 24A(1)).
var executionRequirementEntries = map[string]executionRequirementKind{
	"task": requiresLogicalTask, "thread": requiresPhysicalThread, "cancellable": requiresCancellableExecution,
}

// executionRequirementEntry is the clause spelling of a kind.
// Rules: rules/concurrency/cancellation.md — § 24A(1).
func executionRequirementEntry(kind executionRequirementKind) string {
	for entry, candidate := range executionRequirementEntries {
		if candidate == kind {
			return entry
		}
	}
	return string(kind)
}

// requirementWitness is the first originating operation or callee of an
// inferred requirement.
type requirementWitness struct {
	operation string
	source    lexer.Token
}

// executionRequirementSet is a normalized requirement summary with one
// witness per kind; task implies cancellable and nothing else implies
// anything (§ 24A(2)).
type executionRequirementSet map[executionRequirementKind]requirementWitness

// add inserts kind (and cancellable for task) when absent and reports whether
// the set grew.
// Rules: rules/concurrency/cancellation.md — § 24A(2).
func (s executionRequirementSet) add(kind executionRequirementKind, witness requirementWitness) bool {
	grew := false
	if _, ok := s[kind]; !ok {
		s[kind] = witness
		grew = true
	}
	if kind == requiresLogicalTask {
		if _, ok := s[requiresCancellableExecution]; !ok {
			s[requiresCancellableExecution] = witness
			grew = true
		}
	}
	return grew
}

// declaredExecutionContract is one verified-form clause on a callable node.
type declaredExecutionContract struct {
	clause *ast.ExecutionRequirementClause
	name   string
	set    executionRequirementSet
	kinds  []executionRequirementKind
}

// collectDeclaredExecutionContracts maps every accepted clause on a
// body-bearing native function, method or lambda to the call-graph nodes of
// that declaration (each generic specialization included).
// Rules: rules/concurrency/cancellation.md — § 24A(5).
func (a *Analyzer) collectDeclaredExecutionContracts(program *ast.Program) map[CallableID]declaredExecutionContract {
	byToken := map[sourceTokenKey]declaredExecutionContract{}
	record := func(clause *ast.ExecutionRequirementClause, name string, tokens ...lexer.Token) {
		if clause == nil || clause.Invalid {
			return
		}
		contract := declaredExecutionContract{clause: clause, name: name, set: executionRequirementSet{}}
		for _, entry := range clause.Entries {
			kind, ok := executionRequirementEntries[entry.Lexeme]
			if !ok {
				continue
			}
			contract.kinds = append(contract.kinds, kind)
			contract.set.add(kind, requirementWitness{operation: "require(" + entry.Lexeme + ")", source: entry})
		}
		for _, token := range tokens {
			if token.Line > 0 {
				byToken[sourceTokenLocation(token)] = contract
			}
		}
	}
	ast.Visit(program, func(node any) bool {
		switch declaration := node.(type) {
		case *ast.FunctionDeclaration:
			if declaration.Body != nil && !declaration.Extern && declaration.Name != nil {
				record(declaration.ExecutionRequirements, declaration.Name.Value, declaration.Token, declaration.Name.Token)
			}
		case *ast.LambdaExpression:
			if declaration.Body != nil {
				record(declaration.ExecutionRequirements, "lambda", declaration.Token)
			}
		}
		return true
	})
	contracts := map[CallableID]declaredExecutionContract{}
	if len(byToken) == 0 || a.callGraph == nil {
		return contracts
	}
	for _, node := range a.callGraph.Nodes() {
		if contract, ok := byToken[sourceTokenLocation(node.Declaration)]; ok {
			contracts[node.ID] = contract
		}
	}
	return contracts
}

// verifyExecutionRequirementContracts infers every callable's requirement
// summary as a fixed point over synchronous and deferred calls, where a
// callee with a declared contract contributes that contract. Carried inferred
// invocation contracts join the same fixed point without invented runtime edges. A declared
// contract must imply its body's summary: an insufficient declaration is
// diagnosed at the clause with the first originating operation or callee,
// and a stronger declaration is kept. The declared entries then become the
// callable's requirements for every root check, so callers see the public
// contract, never the body's weaker needs. The compiler neither strengthens
// nor weakens a declaration.
// Rules: rules/concurrency/cancellation.md — § 24A(4)-(6).
func (a *Analyzer) verifyExecutionRequirementContracts(program *ast.Program) {
	contracts := a.collectDeclaredExecutionContracts(program)
	a.executionContracts = map[CallableID]ResolvedExecutionContract{}
	if a.callGraph == nil {
		return
	}
	inferred := map[CallableID]executionRequirementSet{}
	nodes := a.callGraph.Nodes()
	for _, node := range nodes {
		set := executionRequirementSet{}
		for _, site := range a.executionRequirements[node.ID] {
			set.add(site.Kind, requirementWitness{operation: site.Operation, source: site.Source})
		}
		inferred[node.ID] = set
	}
	effective := func(id CallableID) executionRequirementSet {
		if contract, declared := contracts[id]; declared {
			return contract.set
		}
		return inferred[id]
	}
	invocations := a.resolveExecutionRequirementInvocations()
	for changed := true; changed; {
		changed = false
		for _, node := range nodes {
			for _, invocation := range invocations[node.ID] {
				if !sameStackExecution(invocation.Execution) {
					continue
				}
				for _, kind := range sortedRequirementKinds(effective(invocation.target)) {
					witness := requirementWitness{operation: invocation.Operation, source: invocation.Source}
					if inferred[node.ID].add(kind, witness) {
						changed = true
					}
				}
			}
			for _, site := range a.callGraph.Outgoing(node.ID) {
				if site.Execution != CallExecutionSynchronous && site.Execution != CallExecutionDeferred {
					continue
				}
				for _, target := range site.Targets {
					for _, kind := range sortedRequirementKinds(effective(target)) {
						witness := requirementWitness{operation: "the call to " + a.callableDisplayName(target), source: site.Source}
						if inferred[node.ID].add(kind, witness) {
							changed = true
						}
					}
				}
			}
		}
	}
	a.publishExecutionRequirementInvocations(invocations, effective)
	a.verifyCallableRequirementConversions(effective)
	for _, node := range nodes {
		resolved := ResolvedExecutionContract{Inferred: requirementEntries(inferred[node.ID])}
		if contract, declared := contracts[node.ID]; declared {
			resolved.Declared = true
			resolved.Clause = clauseSpelling(contract.clause)
		}
		a.executionContracts[node.ID] = resolved
	}
	reported := map[*ast.ExecutionRequirementClause]bool{}
	for _, node := range nodes {
		contract, declared := contracts[node.ID]
		if !declared {
			continue
		}
		for _, kind := range sortedRequirementKinds(inferred[node.ID]) {
			if _, covered := contract.set[kind]; covered || reported[contract.clause] {
				continue
			}
			reported[contract.clause] = true
			witness := a.executionRequirementDiagnosticWitness(node.ID, kind, inferred[node.ID][kind], effective)
			a.addErrorAtTokenWithMetadataAndPrevious(contract.clause.Token, witness.source, diagnostics.ExecutionRequirementContractMismatch,
				fmt.Sprintf("Declare require(%s) to cover the body while preserving the existing public contract, or remove the dependent operation; the compiler never strengthens the clause implicitly.", strings.Join(executionRequirementRepairEntries(requirementEntries(contract.set), requirementEntries(inferred[node.ID])), ", ")),
				"%s declares %s, which does not establish %s needed by %s at %d:%d", contract.name, clauseSpelling(contract.clause), executionRequirementEntry(kind), witness.operation, witness.source.Line, witness.source.Column)
		}
		// The public contract replaces the body's own needs for callers.
		for _, kind := range contract.kinds {
			a.addDeclaredRequirementSite(node.ID, kind, contract)
		}
	}
	a.validateInterfaceExecutionRequirements()
}

// addDeclaredRequirementSite makes a declared entry part of the callable's
// requirements checked at every execution root.
// Rules: rules/concurrency/cancellation.md — § 24A(5)-(6).
func (a *Analyzer) addDeclaredRequirementSite(id CallableID, kind executionRequirementKind, contract declaredExecutionContract) {
	if a.executionRequirements == nil {
		a.executionRequirements = map[CallableID][]executionRequirementSite{}
	}
	source := contract.set[kind].source
	for _, existing := range a.executionRequirements[id] {
		if existing.Kind == kind && existing.Source == source {
			return
		}
	}
	a.executionRequirements[id] = append(a.executionRequirements[id], executionRequirementSite{Kind: kind, Operation: "the " + clauseSpelling(contract.clause) + " contract of " + contract.name, Source: source})
}

// clauseSpelling renders the written clause in canonical spelling.
// Rules: rules/concurrency/cancellation.md — § 24A(1); rules/foundations/grammar.md — § 101A.
func clauseSpelling(clause *ast.ExecutionRequirementClause) string {
	entries := make([]string, 0, len(clause.Entries))
	for _, entry := range clause.Entries {
		entries = append(entries, entry.Lexeme)
	}
	return "require(" + strings.Join(entries, ", ") + ")"
}

// sortedRequirementKinds orders kinds deterministically for diagnostics.
// Rules: rules/tooling/diagnostics.md — § 9 (deterministic output).
func sortedRequirementKinds(set executionRequirementSet) []executionRequirementKind {
	kinds := make([]executionRequirementKind, 0, len(set))
	for kind := range set {
		kinds = append(kinds, kind)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	return kinds
}

// ResolvedExecutionContract is a callable's execution-requirement contract for
// tooling: the written clause when declared, and the normalized inferred
// summary of its body in clause spelling (task subsumes cancellable).
// Rules: rules/concurrency/cancellation.md — § 24A(4)-(5), § 59(8); rules/tooling/lsp.md — § 13(3).
type ResolvedExecutionContract struct {
	Declared bool
	Clause   string
	Inferred []string
}

// InferredClause renders the inferred summary as a require clause, or "" when
// the body needs no execution context.
// Rules: rules/concurrency/cancellation.md — § 24A(7).
func (c ResolvedExecutionContract) InferredClause() string {
	if len(c.Inferred) == 0 {
		return ""
	}
	return "require(" + strings.Join(c.Inferred, ", ") + ")"
}

// ExecutionContractOf returns the resolved contract of one call-graph node.
// Rules: rules/tooling/lsp.md — § 13(3).
func (a *Analyzer) ExecutionContractOf(id CallableID) (ResolvedExecutionContract, bool) {
	if a == nil {
		return ResolvedExecutionContract{}, false
	}
	contract, ok := a.executionContracts[id]
	contract.Inferred = append([]string(nil), contract.Inferred...)
	return contract, ok
}

// ExecutionContractForFunction selects the exact resolved declaration or
// concrete specialization. A declaration-token search can match a template
// and several instances and cannot choose the invocation's contract.
// Rules: rules/compiler/monomorphization.md — §8.3;
// rules/concurrency/cancellation.md — §24A(4),(9),§59(8).
func (a *Analyzer) ExecutionContractForFunction(function Function) (ResolvedExecutionContract, bool) {
	return a.ExecutionContractOf(callableID(function))
}

// requirementEntries normalizes a summary to canonical clause entries in
// vocabulary order, dropping cancellable when task implies it.
// Rules: rules/concurrency/cancellation.md — § 24A(2), § 24A(7).
func requirementEntries(set executionRequirementSet) []string {
	var entries []string
	_, task := set[requiresLogicalTask]
	for _, entry := range []string{"task", "thread", "cancellable"} {
		if _, ok := set[executionRequirementEntries[entry]]; ok && !(entry == "cancellable" && task) {
			entries = append(entries, entry)
		}
	}
	return entries
}

// callableRequirementCheck is one deferred assignment or conversion of a
// callable whose contract is inferred into a destination with a declared one.
type callableRequirementCheck struct {
	site        lexer.Token
	declared    []string
	body        CallableBodyID
	source      string
	destination string
}

// normalizedRequirementClause is the canonical identity of a written clause:
// a set in vocabulary order where task subsumes cancellable; nil for no
// (or an invalid) clause. Order and implied entries do not change it.
// Rules: rules/concurrency/cancellation.md — § 24A(2), § 24A(7); MD-138 § 6(1)-(2).
func normalizedRequirementClause(clause *ast.ExecutionRequirementClause) []string {
	if clause == nil || clause.Invalid {
		return nil
	}
	set := executionRequirementSet{}
	for _, entry := range clause.Entries {
		if kind, ok := executionRequirementEntries[entry.Lexeme]; ok {
			set.add(kind, requirementWitness{})
		}
	}
	entries := requirementEntries(set)
	if entries == nil {
		entries = []string{}
	}
	return entries
}

// callableRequirementsPending reports a function type whose contract is a
// still unresolved inferred summary.
// Rules: rules/concurrency/cancellation.md — § 24A(4), § 24A(7).
func callableRequirementsPending(typ Type) bool {
	return typ.Kind == FunctionType && typ.FunctionRequirements == nil && typ.FunctionRequirementBody != ""
}

// withoutCallableRequirements drops the requirement dimension for the
// structural signature/capability comparison; requirements are checked
// separately by implication, not equality.
// Rules: rules/concurrency/cancellation.md — § 24A(7); MD-138 § 6(7).
func withoutCallableRequirements(typ Type) Type {
	if typ.Kind != FunctionType {
		return typ
	}
	typ.FunctionRequirements, typ.FunctionRequirementBody = nil, ""
	return typ
}

// requirementsImply reports whether every environment satisfying declared
// satisfies required (task implies cancellable).
// Rules: rules/concurrency/cancellation.md — § 24A(2), § 24A(7).
func requirementsImply(declared, required []string) bool {
	have := map[string]bool{}
	for _, entry := range declared {
		have[entry] = true
		if entry == "task" {
			have["cancellable"] = true
		}
	}
	for _, entry := range required {
		if !have[entry] {
			return false
		}
	}
	return true
}

// sameCallableRequirements compares requirement identity. An unresolved
// inferred contract is not yet comparable and never treated as empty; the
// conversion that consumes it is checked once it is resolved.
// Rules: rules/concurrency/cancellation.md — § 24A(7); MD-138 § 6(1)-(2), § 6(8).
func sameCallableRequirements(left, right Type) bool {
	if callableRequirementsPending(left) || callableRequirementsPending(right) {
		return true
	}
	return requirementsImply(left.FunctionRequirements, right.FunctionRequirements) && requirementsImply(right.FunctionRequirements, left.FunctionRequirements)
}

// callableRequirementsCompatible is the requirement component of
// initializing target from value: D implies S, decided from the portable
// contract and independent of the site (§ 24A(7)-(8)).
// Rules: rules/concurrency/cancellation.md — § 24A(7)-(8); MD-138 § 6(3)-(4).
func callableRequirementsCompatible(target, value Type) bool {
	if callableRequirementsPending(target) || callableRequirementsPending(value) {
		return true
	}
	return requirementsImply(target.FunctionRequirements, value.FunctionRequirements)
}

// recordCallableRequirementConversion defers D-implies-S for a callable
// whose contract is inferred until its summary is resolved; a declared source
// was already checked structurally.
// Rules: rules/concurrency/cancellation.md — § 24A(7)-(8); MD-138 § 6(4), § 6(6).
func (a *Analyzer) recordCallableRequirementConversion(target, value Type, expr ast.Expression) {
	if a.summaryPass || expr == nil || target.Kind != FunctionType || callableRequirementsPending(target) || !callableRequirementsPending(value) {
		return
	}
	a.callableRequirementChecks = append(a.callableRequirementChecks, callableRequirementCheck{
		site: expressionToken(expr), declared: append([]string(nil), target.FunctionRequirements...), body: value.FunctionRequirementBody,
		source: expr.String(), destination: typeDisplayName(target)})
}

// recordCallableInvocationRequirements makes an invocation through a callable
// type require its declared contract or retain an inferred contract dependency
// for resolution after body/specialization analysis.
// Rules: rules/concurrency/cancellation.md — §24A(4),(7),(9); MD-138 §6(5).
func (a *Analyzer) recordCallableInvocationRequirements(calleeType Type, expr *ast.CallExpression) {
	if calleeType.Kind != FunctionType {
		return
	}
	if a.recordSpawnCallRequirements(calleeType, expr) {
		return
	}
	if callableRequirementsPending(calleeType) {
		a.recordExecutionRequirementInvocation(calleeType.FunctionRequirementBody, expr)
		return
	}
	if len(calleeType.FunctionRequirements) == 0 {
		return
	}
	for _, entry := range calleeType.FunctionRequirements {
		a.recordExecutionRequirement(executionRequirementEntries[entry], "the call through "+typeDisplayName(calleeType), expr.Token)
	}
}

// verifyCallableRequirementConversions resolves the deferred conversions
// against the effective contracts: a destination that does not imply the
// source's requirements is an erasure and is rejected, also for a known
// closed target and inside a task; an unresolvable source is never empty.
// Rules: rules/concurrency/cancellation.md — § 24A(7)-(8); MD-138 § 6(3)-(6).
func (a *Analyzer) verifyCallableRequirementConversions(effective func(CallableID) executionRequirementSet) {
	reported := map[string]bool{}
	for _, check := range a.callableRequirementChecks {
		key := tokenLocation(check.site)
		if reported[key] {
			continue
		}
		id, known := a.callGraph.bodyNodes[check.body]
		if !known {
			reported[key] = true
			a.addErrorAtTokenWithMetadata(check.site, diagnostics.CompilerCapabilityUnavailable, "Give the source callable a require clause, or use a destination type whose require clause states what it needs.",
				"cannot prove the execution requirements of %s for %s: its contract is unresolved", check.source, check.destination)
			continue
		}
		required := requirementEntries(effective(id))
		if requirementsImply(check.declared, required) {
			continue
		}
		reported[key] = true
		var witness requirementWitness
		for _, kind := range sortedRequirementKinds(effective(id)) {
			if !requirementsImply(check.declared, []string{executionRequirementEntry(kind)}) {
				witness = a.executionRequirementDiagnosticWitness(id, kind, effective(id)[kind], effective)
				break
			}
		}
		before := len(a.errors)
		a.addErrorAtTokenWithMetadataAndPrevious(check.site, witness.source, diagnostics.ExecutionRequirementErasure,
			"Preserve require("+strings.Join(executionRequirementRepairEntries(check.declared, required), ", ")+") on the destination callable type; converting to a weaker contract would let the callable run where it cannot execute.",
			"cannot use %s, which requires require(%s), as %s", check.source, strings.Join(required, ", "), check.destination)
		if len(a.errors) > before {
			a.errors[len(a.errors)-1].RelatedLabel = "execution requirement introduced here"
		}
	}
}
