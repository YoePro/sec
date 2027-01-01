package sema

import (
	"errors"
	"math/big"
	"sort"

	"sec/internal/lexer"
)

// ComposeSemanticStackSummaries composes producer-supplied own-frame facts for
// one exact plan key using the canonical reachable call graph. Missing frame
// facts remain Unknown. Results are detached and do not change the inputs.
// Producers must supply a graph covering the reported scope, including cleanup
// and runtime calls; this API does not establish call-graph completeness.
// Rules: rules/analysis/stack_analysis.md — "Call-path composition",
// "Control-flow composition", "Call graph ownership", "Acyclic call graphs",
// "Closed indirect-call target sets", and "CompilationPlan dependence".
func ComposeSemanticStackSummaries(graph *CallGraph, frames *StackSummaryStore, plan string) []SemanticStackSummary {
	return ComposeSemanticStackSummariesWithContracts(graph, frames, plan, nil)
}

// ComposeSemanticStackSummariesWithContracts additionally consumes verified open
// callable guarantees at the exact semantic plan key. Without a usable contract
// or supported reentry proof, calls remain Unknown and retain known evidence.
// Rules: rules/analysis/stack_analysis.md — "Open callable contracts",
// "CompilationPlan dependence", and "Reentry through callable and foreign boundaries".
func ComposeSemanticStackSummariesWithContracts(graph *CallGraph, frames *StackSummaryStore, plan string, contracts *StackCallableContractStore) []SemanticStackSummary {
	return ComposeSemanticStackSummariesWithBoundaryContracts(graph, frames, plan, StackBoundaryContracts{Callable: contracts})
}

// StackBoundaryContracts collects independently verified producer facts.
// Rules: rules/analysis/stack_analysis.md — "Open callable contracts",
// "Foreign, runtime, and platform calls", "Recursive SCC stack contribution".
type StackBoundaryContracts struct {
	Callable  *StackCallableContractStore
	External  *StackExternalContractStore
	Recursion []*StackRecursionDepthProof
}

// ComposeSemanticStackSummariesWithBoundaryContracts consumes callable/external
// guarantees and verified SCC depth proofs at their exact plan key.
// Rules: rules/analysis/stack_analysis.md — "Foreign, runtime, and platform calls",
// "CompilationPlan dependence", "Recursive SCC stack contribution",
// and "Reentry through callable and foreign boundaries".
func ComposeSemanticStackSummariesWithBoundaryContracts(graph *CallGraph, frames *StackSummaryStore, plan string, contracts StackBoundaryContracts) []SemanticStackSummary {
	own := map[CallableID]StackBound{}
	for _, summary := range frames.SemanticSummaries() {
		if summary.CompilationPlanID == plan {
			own[summary.Callable] = summary.OwnFrame
		}
	}
	composed := composeKnownStack(graph, own, contracts.Callable, contracts.External, StackMeasurementSemantic, plan, inferredStackProofs(graph, StackMeasurementSemantic, plan, contracts.Recursion))
	var result StackSummaryStore
	for id, maximum := range composed {
		_ = result.RecordSemantic(SemanticStackSummary{Callable: id, CompilationPlanID: plan,
			OwnFrame: own[id], TransitiveMaximum: maximum.bound, MaximumCause: maximum.cause, Evidence: maximum.evidence})
	}
	return result.SemanticSummaries()
}

// ComposeMachineStackSummaries composes verified machine own-frame facts without
// using semantic estimates as machine evidence. Call-area/spill/layout costs
// must already belong to the supplied machine frame facts.
// The supplied graph must cover the reported scope, including cleanup/runtime
// calls, just as for ComposeSemanticStackSummaries.
// Rules: rules/analysis/stack_analysis.md — "Machine stack requirement",
// "Call-path composition", "Closed indirect-call target sets", "CompilationPlan dependence", and "Machine-level revalidation".
func ComposeMachineStackSummaries(graph *CallGraph, frames *StackSummaryStore, plan string) ([]MachineStackSummary, error) {
	return ComposeMachineStackSummariesWithContracts(graph, frames, plan, nil)
}

// ComposeMachineStackSummariesWithContracts consumes independently verified
// machine contract/frame facts for one mandatory plan, never semantic estimates.
// Rules: rules/analysis/stack_analysis.md — "Machine stack requirement",
// "Open callable contracts", "CompilationPlan dependence", and "Machine-level revalidation".
func ComposeMachineStackSummariesWithContracts(graph *CallGraph, frames *StackSummaryStore, plan string, contracts *StackCallableContractStore) ([]MachineStackSummary, error) {
	return ComposeMachineStackSummariesWithBoundaryContracts(graph, frames, plan, StackBoundaryContracts{Callable: contracts})
}

// ComposeMachineStackSummariesWithBoundaryContracts consumes machine guarantees
// and recursive depth proofs independently of semantic estimates, for one
// mandatory CompilationPlan.
// Rules: rules/analysis/stack_analysis.md — "Machine stack requirement",
// "Foreign, runtime, and platform calls", "Recursive SCC stack contribution",
// and "Machine-level revalidation".
func ComposeMachineStackSummariesWithBoundaryContracts(graph *CallGraph, frames *StackSummaryStore, plan string, contracts StackBoundaryContracts) ([]MachineStackSummary, error) {
	if plan == "" {
		return nil, errors.New("machine stack composition requires a CompilationPlan identity")
	}
	own := map[CallableID]StackBound{}
	for _, summary := range frames.MachineSummaries() {
		if summary.CompilationPlanID == plan {
			own[summary.Callable] = summary.OwnFrame
		}
	}
	composed := composeKnownStack(graph, own, contracts.Callable, contracts.External, StackMeasurementMachine, plan, inferredStackProofs(graph, StackMeasurementMachine, plan, contracts.Recursion))
	var result StackSummaryStore
	for id, maximum := range composed {
		_ = result.RecordMachine(MachineStackSummary{Callable: id, CompilationPlanID: plan,
			OwnFrame: own[id], TransitiveMaximum: maximum.bound, MaximumCause: maximum.cause, Evidence: maximum.evidence})
	}
	return result.MachineSummaries(), nil
}

type stackCompositionValue struct {
	bound    StackBound
	cause    []StackCauseStep
	evidence StackEvidence
}

// composeKnownStack evaluates direct and closed-target dependencies bottom-up,
// reusing canonical same-stack SCCs rather than rediscovering recursion.
// Whole-component verified depth proofs permit bounded recursive composition;
// otherwise recursion, unsupported reentry and new execution remain Unknown.
// Verified open callable and external contracts may contribute finite bounds.
// Finite non-leaf results are upper bounds: a per-function maximum own frame
// need not coincide with the path that has the largest callee contribution.
// Rules: rules/analysis/stack_analysis.md — "Acyclic call graphs", "Recursion and SCCs",
// "Control-flow composition", "UpperBound", "Open calls without stack contracts",
// "Closed indirect-call target sets",
// "Open callable contracts", "Reentry through callable and foreign boundaries",
// "Foreign, runtime, and platform calls", "Error and panic paths", and "Physical stack domains".
// Recursive proof use follows "Recursive SCC stack contribution" and
// "Recursive progress must cover relevant transitions".
// Declared asm stack follows rules/platform/inline_assembly.md — § 158.3.
// Legacy opaque invocations are represented by canonical unknown-callee effect
// sites rather than outgoing edges; they must not be mistaken for leaf bodies.
func composeKnownStack(graph *CallGraph, own map[CallableID]StackBound, contracts *StackCallableContractStore, external *StackExternalContractStore, level StackMeasurementLevel, plan string, proofs []*StackRecursionDepthProof) map[CallableID]stackCompositionValue {
	results := map[CallableID]stackCompositionValue{}
	if graph == nil {
		return results
	}
	recursive := map[CallableID]bool{}
	components := map[CallableID][]CallableID{}
	for _, component := range graph.SameStackComponents() {
		for _, id := range component.Members {
			components[id] = component.Members
			recursive[id] = component.Recursive
		}
	}
	var visit func(CallableID) stackCompositionValue
	var evaluate func(CallableID, func(CallableID) stackCompositionValue, bool) stackCompositionValue
	recursionStamp := ""
	if len(proofs) != 0 {
		recursionStamp = stackRecursionGraphStamp(graph)
	}
	visit = func(id CallableID) stackCompositionValue {
		if result, ok := results[id]; ok {
			return result
		}
		if recursive[id] {
			if proof := matchingStackRecursionProof(graph, recursionStamp, components[id], level, plan, proofs); proof != nil {
				localVisit := func(target CallableID) stackCompositionValue {
					if proof.members[target] {
						zero, _ := NewExactStackBound(new(big.Int))
						return stackCompositionValue{bound: zero}
					}
					return visit(target)
				}
				bases := map[CallableID]stackCompositionValue{}
				for _, member := range components[id] {
					bases[member] = evaluate(member, localVisit, true)
				}
				for member, result := range composeRecursiveStackComponent(graph, proof, own, bases) {
					results[member] = result
				}
				return results[id]
			}
		}
		result := evaluate(id, visit, false)
		results[id] = result
		return result
	}
	evaluate = func(id CallableID, targetVisit func(CallableID) stackCompositionValue, allowRecursive bool) stackCompositionValue {
		node, exists := graph.Node(id)
		result := stackCompositionValue{bound: own[id], cause: []StackCauseStep{{Callable: id, Source: node.Declaration, Detail: "own frame"}}}
		frame := StackFrameContribution{Callable: id, Source: node.Declaration, Frame: own[id]}
		if _, finite := own[id].Bytes(); finite {
			result.evidence.KnownPrefix = []StackFrameContribution{frame}
			result.evidence.Contributors = []StackFrameContribution{frame}
		}
		if own[id].Kind() == StackBoundUnknown {
			result.cause[0].Detail = "own-frame facts unavailable"
			result.evidence = mergeStackEvidence(result.evidence, stackBoundaryEvidence([]StackFrameContribution{frame}, result.cause[0]))
		}
		if !exists || node.Extern || recursive[id] && !allowRecursive {
			result.bound = UnknownStackBound()
			result.cause[0].Detail = "callable body or finite recursion depth unavailable"
			result.evidence = mergeStackEvidence(result.evidence, stackBoundaryEvidence([]StackFrameContribution{frame}, result.cause[0]))
			for _, member := range components[id] {
				if _, finite := own[member].Bytes(); finite {
					memberNode, _ := graph.Node(member)
					result.evidence = mergeStackEvidence(result.evidence, StackEvidence{Contributors: []StackFrameContribution{{Callable: member, Source: memberNode.Declaration, Frame: own[member]}}})
				}
			}
			return result
		}
		effects := cloneEffectSites(graph.effects[id])
		sort.Slice(effects, func(i, j int) bool {
			left, right := effects[i].Source, effects[j].Source
			if left.File != right.File {
				return left.File < right.File
			}
			if left.Line != right.Line {
				return left.Line < right.Line
			}
			if left.Column != right.Column {
				return left.Column < right.Column
			}
			return effects[i].Kind < effects[j].Kind
		})
		sites := graph.Outgoing(id)
		for _, effect := range effects {
			if stackCallEffectCovered(graph, sites, effect, contracts, external, level, plan) {
				continue
			}
			if isPanicEffectKind(effect.Kind) {
				if runtime, usable := runtimeStackEffectContribution(id, effect, external, level, plan); usable {
					result.evidence = mergeStackEvidence(result.evidence, runtime.evidence)
					candidate := composeStackCall(own[id], runtime.bound)
					if stackCompositionStronger(candidate, result.bound) {
						result.bound = candidate
						result.cause = append([]StackCauseStep{{Callable: id, Source: node.Declaration, Detail: "own frame plus maximum runtime contribution"}}, runtime.cause...)
						result.evidence.KnownPrefix = []StackFrameContribution{frame}
					}
					continue
				}
				detail := "runtime panic-path stack contract unavailable"
				if effect.Kind == EffectMayPanicUnknownCallee {
					detail = "opaque callable stack contract unavailable"
				}
				boundary := StackCauseStep{Callable: id, Source: effect.Source, Detail: detail}
				if result.bound.Kind() != StackBoundUnknown && result.bound.Kind() != StackBoundUnbounded {
					result.cause = append(result.cause, boundary)
				}
				if result.bound.Kind() != StackBoundUnbounded {
					result.bound = UnknownStackBound()
				}
				result.evidence = mergeStackEvidence(result.evidence, stackBoundaryEvidence([]StackFrameContribution{frame}, boundary))
			}
		}
		for _, site := range graph.asmStack[id] {
			if site.Call {
				continue
			}
			// The declared extra stack of an asm lies on top of the frame; what
			// an opaque asm uses is unknown (inline_assembly.md § 158.3).
			candidate, detail := UnknownStackBound(), "asm runs code with unknown stack use"
			if !site.Opaque {
				bytes, _ := NewUpperStackBound(site.Bytes)
				candidate, detail = composeStackCall(own[id], bytes), "own frame plus the declared stack of an asm"
			}
			boundary := StackCauseStep{Callable: id, Source: site.Source, Detail: detail}
			if site.Opaque {
				result.evidence = mergeStackEvidence(result.evidence, stackBoundaryEvidence([]StackFrameContribution{frame}, boundary))
			}
			if stackCompositionStronger(candidate, result.bound) {
				result.bound, result.cause = candidate, []StackCauseStep{boundary}
			}
		}
		for _, site := range sites {
			callee, externalBound := externalStackCallContribution(graph, site, external, level, plan)
			if !externalBound {
				if !site.TargetSet.IsClosed {
					callee = openStackCallContribution(graph, site, targetVisit, contracts, level, plan)
				} else {
					callee = closedStackCallContribution(graph, site, targetVisit)
				}
			}
			result.evidence = mergeStackEvidence(result.evidence, prependStackEvidence(frame, callee.evidence))
			frameAtCall := own[id]
			for _, asm := range graph.asmStack[id] {
				if asm.Call && asm.Source == site.Source {
					bytes, _ := NewUpperStackBound(asm.Bytes)
					frameAtCall = composeStackCall(frameAtCall, bytes)
				}
			}
			candidate := composeStackCall(frameAtCall, callee.bound)
			if stackCompositionStronger(candidate, result.bound) {
				result.bound = candidate
				result.cause = append([]StackCauseStep{{Callable: id, Source: node.Declaration, Detail: "own frame plus maximum callee contribution"}}, callee.cause...)
				result.evidence.KnownPrefix = append([]StackFrameContribution{frame}, callee.evidence.KnownPrefix...)
			}
		}
		return result
	}
	for _, node := range graph.Nodes() {
		visit(node.ID)
	}
	return results
}

// unknownStackCall retains the boundary source without inventing a zero-frame
// guarantee for foreign, indirect or runtime execution operations.
// Rules: rules/analysis/stack_analysis.md — "Unknown" and "Stack cause paths".
func unknownStackCall(source lexer.Token, detail string) stackCompositionValue {
	boundary := StackCauseStep{Source: source, Detail: detail}
	return stackCompositionValue{bound: UnknownStackBound(), cause: []StackCauseStep{boundary}, evidence: stackBoundaryEvidence(nil, boundary)}
}

// composeStackCall sums simultaneously live finite frames using arbitrary
// precision. Unknown or unbounded callee demand is conservatively Unknown here:
// this slice lacks the path/depth witness needed to propagate unboundedness.
// Rules: rules/analysis/stack_analysis.md — "Call-path composition", "UpperBound",
// "Unknown", and "Proven unbounded recursion".
func composeStackCall(own, callee StackBound) StackBound {
	left, leftFinite := own.Bytes()
	right, rightFinite := callee.Bytes()
	if !leftFinite || !rightFinite {
		return UnknownStackBound()
	}
	bound, _ := NewUpperStackBound(left.Add(left, right))
	return bound
}

// stackCompositionStronger selects the largest finite contribution or unknown
// boundary deterministically. Equal bounds prefer the first sorted call site;
// an existing proven unbounded own frame is never weakened by uncertainty.
// Rules: rules/analysis/stack_analysis.md — "Call-path composition", "Unknown",
// "Unbounded", "Stack cause paths", and "Determinism".
func stackCompositionStronger(candidate, current StackBound) bool {
	if current.Kind() == StackBoundUnbounded || current.Kind() == StackBoundUnknown {
		return false
	}
	if candidate.Kind() == StackBoundUnknown {
		return true
	}
	left, _ := candidate.Bytes()
	right, _ := current.Bytes()
	comparison := left.Cmp(right)
	return comparison > 0 || (comparison == 0 && candidate.Kind() == StackBoundUpperBound && current.Kind() == StackBoundExact)
}
