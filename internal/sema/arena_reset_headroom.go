package sema

import (
	"fmt"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// arenaHasResetHeadroomID is the compiler-known identity of the MD-153
// get-only Arena headroom query.
const arenaHasResetHeadroomID = "CKM-ARENA-HASRESETHEADROOM"

// arenaHeadroomObservation is one read of Arena.HasResetHeadroom: the
// canonical ArenaDomain, its epoch generation at the read, and the headroom
// proof barrier in force. A true observation proves one nonexhausting advance
// only while all three still match at a Reset.
// Rules: rules/memory/arena.md — § 132(6)-(7).
type arenaHeadroomObservation struct {
	domain     string
	generation int
	barrier    uint64
	source     lexer.Token
}

// arenaResetHeadroomVisit is the proof outcome of every final-pass visit of
// one Reset call: proven only when every visit consumed a valid observation.
type arenaResetHeadroomVisit struct {
	proven bool
	source lexer.Token
}

// arenaResetHeadroomAdvisory is one deduplicated A2013 occurrence.
type arenaResetHeadroomAdvisory struct {
	call  *ast.CallExpression
	token lexer.Token
	bits  uint16
}

// arenaHeadroomState is the per-analysis MD-153 proof state.
type arenaHeadroomState struct {
	observations map[*ast.MemberExpression]arenaHeadroomObservation
	bindings     map[sourceTokenKey]arenaHeadroomObservation
	resets       map[*ast.CallExpression]arenaResetHeadroomVisit
	advisories   map[*ast.CallExpression]arenaResetHeadroomAdvisory
}

// recordArenaHeadroomObservation records a read of HasResetHeadroom on an
// identifier receiver, resolving the same canonical domain as a Reset of that
// receiver: an owner's own domain, or the referenced owner's domain through a
// local reference. Other receiver shapes are valid reads without a proof.
// Rules: rules/memory/arena.md — § 132(2), § 132(6).
func (a *Analyzer) recordArenaHeadroomObservation(expr *ast.MemberExpression) {
	receiver, ok := expr.Object.(*ast.Identifier)
	if !ok {
		return
	}
	domain, ok := a.arenaReceiverDomain(receiver)
	if !ok {
		return
	}
	if a.arenaHeadroom.observations == nil {
		a.arenaHeadroom.observations = map[*ast.MemberExpression]arenaHeadroomObservation{}
	}
	generation := a.arenaGenerations[domain]
	a.arenaHeadroom.observations[expr] = arenaHeadroomObservation{domain: domain,
		generation: generation, barrier: a.arenaHeadroomBarrier, source: expr.Property.Token}
	a.recordArenaHeadroomPlan(expr, domain, generation)
}

// ResolvedArenaHeadroomObservation is the frozen plan of one reachable
// HasResetHeadroom read for Semantic IR: the canonical domain, its current
// epoch identity (the same identity a following Reset names as EpochBefore),
// the proof identity a guarded Reset cites, the plan's logical width and the
// runtime-predicate query mode. Unresolved names facts that keep the read
// from executable lowering.
// Rules: rules/memory/arena.md — § 132(10)-(11).
type ResolvedArenaHeadroomObservation struct {
	// CallerSupplied preserves a parameter domain through local reference moves.
	// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §106.
	CallerSupplied bool
	// Received marks a by-value Arena from another function (ArenaBackingReceived).
	Received           bool
	Domain             string
	InvalidationDomain InvalidationDomainID
	Epoch              EpochDependencyID
	Generation         int
	Proof              string
	LogicalEpochBits   uint16
	Query              string
	Source             lexer.Token
	Unresolved         []string
}

// arenaHeadroomProofID is the provenance identity shared by an observation
// and every Reset whose proof consumes it.
// Rules: rules/memory/arena.md — § 132(10).
func arenaHeadroomProofID(token lexer.Token) string {
	return fmt.Sprintf("has-reset-headroom@%s:%d:%d", token.File, token.Line, token.Column)
}

// recordArenaHeadroomPlan publishes the observation plan of a reachable read
// in the final analysis. The query is always the runtime predicate: no
// elimination or bound proof folds it to a constant yet (§ 132(5)).
// Rules: rules/memory/arena.md — § 132(5), § 132(10).
func (a *Analyzer) recordArenaHeadroomPlan(expr *ast.MemberExpression, domain string, generation int) {
	if a.summaryPass || !a.callGraphPathReachable {
		return
	}
	plan := ResolvedArenaHeadroomObservation{Domain: domain, CallerSupplied: a.callerSuppliedArenaReceiver(expr.Object, domain),
		Received:           a.receivedArenaReceiver(expr.Object, domain),
		InvalidationDomain: a.placeIdentities.invalidationDomain("arena:" + domain),
		Epoch:              a.placeIdentities.epochDependency(fmt.Sprintf("arena:%s@%d", domain, generation)),
		Generation:         generation, Proof: arenaHeadroomProofID(expr.Property.Token), Query: "runtime-predicate", Source: expr.Property.Token}
	if policy, err := a.referencePolicy.ResolveArenaEpochPolicy(); err != nil {
		plan.Unresolved = append(plan.Unresolved, "Arena epoch policy: "+err.Error())
	} else {
		plan.LogicalEpochBits = policy.LogicalEpochBits
	}
	if a.arenaHeadroomPlans == nil {
		a.arenaHeadroomPlans = map[*ast.MemberExpression]ResolvedArenaHeadroomObservation{}
	}
	a.arenaHeadroomPlans[expr] = plan
}

// ResolvedArenaHeadroomObservationOf returns the plan of a reachable
// HasResetHeadroom read with an identifier receiver.
// Rules: rules/memory/arena.md — § 132(10)-(11).
func (a *Analyzer) ResolvedArenaHeadroomObservationOf(expr *ast.MemberExpression) (ResolvedArenaHeadroomObservation, bool) {
	if a == nil || expr == nil {
		return ResolvedArenaHeadroomObservation{}, false
	}
	plan, ok := a.arenaHeadroomPlans[expr]
	plan.Unresolved = append([]string(nil), plan.Unresolved...)
	return plan, ok
}

// arenaReceiverDomain mirrors the receiver-domain resolution of
// inferArenaCall so an observation and a Reset name one ArenaDomain.
// Rules: rules/memory/arena.md — §§ 4.2, 132(6); MD-153 § 4(8).
func (a *Analyzer) arenaReceiverDomain(receiver *ast.Identifier) (string, bool) {
	symbol, ok := a.symbols.lookup(receiver.Value)
	if !ok {
		return "", false
	}
	if symbol.Type.Kind == ReferenceType {
		if symbol.Type.Element == nil || symbol.Type.Element.Name != "Arena" {
			return "", false
		}
		domain, _, _ := a.referencedArenaDomain(receiver, symbol)
		return domain, domain != ""
	}
	if symbol.Type.Name != "Arena" {
		return "", false
	}
	if symbol.Type.ArenaDomainID == "" {
		symbol.Type.ArenaDomainID = a.newArenaDomainID(symbol.Token, "owner")
		a.symbols.set(receiver.Value, symbol)
	}
	return symbol.Type.ArenaDomainID, true
}

// recordArenaHeadroomBinding snapshots an observation stored in an immutable
// local bool. The stored value is not a capability: its proof still needs the
// same domain, generation and barrier at the Reset.
// Rules: rules/memory/arena.md — § 132(6); MD-153 § 4(3).
func (a *Analyzer) recordArenaHeadroomBinding(name string, value ast.Expression) {
	member, ok := value.(*ast.MemberExpression)
	if !ok {
		return
	}
	observation, observed := a.arenaHeadroom.observations[member]
	symbol, found := a.symbols.lookup(name)
	if !observed || !found || symbol.Mutable || symbol.Volatile {
		return
	}
	if a.arenaHeadroom.bindings == nil {
		a.arenaHeadroom.bindings = map[sourceTokenKey]arenaHeadroomObservation{}
	}
	a.arenaHeadroom.bindings[sourceTokenLocation(symbol.Token)] = observation
}

// arenaHeadroomOperand resolves a condition operand to its observation: a
// direct HasResetHeadroom read or an immutable binding of one.
// Rules: rules/memory/arena.md — § 132(6); MD-153 § 4(3).
func (a *Analyzer) arenaHeadroomOperand(expr ast.Expression) (arenaHeadroomObservation, bool) {
	switch operand := expr.(type) {
	case *ast.MemberExpression:
		observation, ok := a.arenaHeadroom.observations[operand]
		return observation, ok
	case *ast.Identifier:
		symbol, ok := a.symbols.lookup(operand.Value)
		if !ok || symbol.Mutable || symbol.Volatile {
			return arenaHeadroomObservation{}, false
		}
		observation, ok := a.arenaHeadroom.bindings[sourceTokenLocation(symbol.Token)]
		return observation, ok
	}
	return arenaHeadroomObservation{}, false
}

// arenaHeadroomProofs lists the observations that condition evaluating to
// truth establishes as true: the operand itself, through `!`, either side of a
// true conjunction, and either side of a false disjunction.
// Rules: rules/memory/arena.md — § 132(6); rules/foundations/operators.md — §§ 13, 15.3.
func (a *Analyzer) arenaHeadroomProofs(condition ast.Expression, truth bool) []arenaHeadroomObservation {
	if observation, ok := a.arenaHeadroomOperand(condition); ok {
		if truth {
			return []arenaHeadroomObservation{observation}
		}
		return nil
	}
	switch expr := condition.(type) {
	case *ast.PrefixExpression:
		if expr.Operator == "!" {
			return a.arenaHeadroomProofs(expr.Right, !truth)
		}
	case *ast.InfixExpression:
		if expr.Operator == "&&" && truth || expr.Operator == "||" && !truth {
			return append(a.arenaHeadroomProofs(expr.Left, truth), a.arenaHeadroomProofs(expr.Right, truth)...)
		}
	}
	return nil
}

// negatedArenaHeadroomCondition keeps the false edge of a condition built only
// from headroom observations, `!`, `&&` and `||` (for example the continuing
// path after `if !arena.HasResetHeadroom { return }`). The reads are effect
// free, so the negation overlooks no change during condition evaluation.
// Rules: rules/memory/arena.md — § 132(6); MD-153 § 4(3).
func (a *Analyzer) negatedArenaHeadroomCondition(condition ast.Expression) (ast.Expression, bool) {
	if !a.pureArenaHeadroomCondition(condition) {
		return nil, false
	}
	return &ast.PrefixExpression{Token: expressionToken(condition), Operator: "!", Right: condition}, true
}

// pureArenaHeadroomCondition reports a condition built only from headroom
// observations and boolean connectives.
// Rules: rules/memory/arena.md — § 132(6).
func (a *Analyzer) pureArenaHeadroomCondition(condition ast.Expression) bool {
	if _, ok := a.arenaHeadroomOperand(condition); ok {
		return true
	}
	switch expr := condition.(type) {
	case *ast.PrefixExpression:
		return expr.Operator == "!" && a.pureArenaHeadroomCondition(expr.Right)
	case *ast.InfixExpression:
		return (expr.Operator == "&&" || expr.Operator == "||") && a.pureArenaHeadroomCondition(expr.Left) && a.pureArenaHeadroomCondition(expr.Right)
	}
	return false
}

// isArenaEpochPreservingCall names the calls proven not to change any
// ArenaDomain epoch: typed Arena allocation, which advances only the state
// version. Every other call stays a conservative headroom proof barrier;
// Reset itself advances the generation, which already ends its proof.
// Rules: rules/memory/arena.md — § 132(7); MD-153 § 4(5)-(6).
func (a *Analyzer) isArenaEpochPreservingCall(call *ast.CallExpression) bool {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil || member.Property.Value != "New" && member.Property.Value != "Alloc" {
		return false
	}
	receiver, ok := member.Object.(*ast.Identifier)
	if !ok {
		return false
	}
	symbol, ok := a.symbols.lookup(receiver.Value)
	if !ok {
		return false
	}
	return symbol.Type.Name == "Arena" || isArenaReferenceType(symbol.Type)
}

// noteArenaResetHeadroomProof records, for one visit of an otherwise valid
// Reset of domain, whether a dominating active condition fact establishes a
// true observation of the same domain at the current generation with no
// intervening barrier. A Reset proven on one visit and unproven on another
// stays unproven. Inside a defer body only observations made in the body
// count.
// Rules: rules/memory/arena.md — § 132(6)-(8); MD-153 §§ 4(1)-(7);
// rules/control-flow/defer.md — § 24.
func (a *Analyzer) noteArenaResetHeadroomProof(call *ast.CallExpression, domain string) {
	if a.summaryPass || !a.callGraphPathReachable {
		return
	}
	var source lexer.Token
	proven := false
	facts := a.activeConditionFacts
	if a.inDeferBlock && a.deferFactBase <= len(facts) {
		// A defer body runs at cleanup time, after operations that may
		// advance the epoch: an observation made where the defer registered
		// proves nothing there (defer.md § 24; arena.md § 132(7)).
		facts = facts[a.deferFactBase:]
	}
	for _, active := range facts {
		if active.fact.Condition == nil {
			continue
		}
		truth := active.fact.Kind != ConditionFactLogicalRHSFalse
		for _, observation := range a.arenaHeadroomProofs(active.fact.Condition, truth) {
			if observation.domain == domain && observation.generation == a.arenaGenerations[domain] && observation.barrier == a.arenaHeadroomBarrier {
				source, proven = observation.source, true
				break
			}
		}
		if proven {
			break
		}
	}
	if a.arenaHeadroom.resets == nil {
		a.arenaHeadroom.resets = map[*ast.CallExpression]arenaResetHeadroomVisit{}
	}
	if previous, seen := a.arenaHeadroom.resets[call]; seen && !previous.proven {
		return
	}
	a.arenaHeadroom.resets[call] = arenaResetHeadroomVisit{proven: proven, source: source}
}

// arenaResetHeadroomProven reports the consumed observation's provenance for
// a Reset proven on every visit.
// Rules: rules/memory/arena.md — § 132(10); rules/memory/arena.md — § 39(9).
func (a *Analyzer) arenaResetHeadroomProven(call *ast.CallExpression) (string, bool) {
	visit, ok := a.arenaHeadroom.resets[call]
	if !ok || !visit.proven {
		return "", false
	}
	return arenaHeadroomProofID(visit.source), true
}

// recordArenaResetHeadroomAdvisory keeps one A2013 occurrence per unproven
// Reset call; a later proven visit cannot clear an unproven one.
// Rules: rules/memory/arena.md — § 132(9); rules/tooling/diagnostics.md — § 31B.
func (a *Analyzer) recordArenaResetHeadroomAdvisory(call *ast.CallExpression, plan *ResolvedArenaOperationPlan, proven bool, bits uint16) {
	if a.arenaHeadroom.advisories == nil {
		a.arenaHeadroom.advisories = map[*ast.CallExpression]arenaResetHeadroomAdvisory{}
	}
	if proven {
		return
	}
	a.arenaHeadroom.advisories[call] = arenaResetHeadroomAdvisory{call: call, token: plan.Source, bits: bits}
}

// emitArenaResetHeadroomAdvisories publishes the deduplicated A2013
// occurrences in source order through the ordinary diagnostic policy, after
// mandatory analysis, so policy never changes effects or plans.
// Rules: rules/memory/arena.md — § 132(9); rules/tooling/diagnostics.md — §§ 18, 31B.
func (a *Analyzer) emitArenaResetHeadroomAdvisories() {
	occurrences := make([]arenaResetHeadroomAdvisory, 0, len(a.arenaHeadroom.advisories))
	for call, occurrence := range a.arenaHeadroom.advisories {
		if visit, ok := a.arenaHeadroom.resets[call]; ok && visit.proven {
			continue
		}
		occurrences = append(occurrences, occurrence)
	}
	sort.Slice(occurrences, func(i, j int) bool {
		left, right := occurrences[i].token, occurrences[j].token
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		return left.Column < right.Column
	})
	for _, occurrence := range occurrences {
		token := occurrence.token
		endLine, endColumn := token.EndPosition()
		help := "Check HasResetHeadroom before Reset(), or establish a bound on the number of resets."
		if occurrence.bits != 0 {
			help += fmt.Sprintf(" The resolved logical epoch width is %d bits; the advice is the same for every width.", occurrence.bits)
		}
		a.appendWarning(Error{ID: diagnostics.ArenaResetHeadroomUnproven, Severity: diagnostics.SeverityInformation,
			Message: "Cannot prove that this Arena.Reset() has sufficient validity epoch headroom.", Help: help,
			File: token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn})
	}
}
