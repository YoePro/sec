package sema

import (
	"math/big"

	"sec/internal/ast"
)

// StackParameterRange stores detached canonical entry bounds in parameter order.
// Empty bounds denote missing evidence, not an empty or zero-valued domain.
// Rules: rules/analysis/stack_analysis.md — §§21–23.
type StackParameterRange struct{ Minimum, Maximum string }

// StackArgumentProgress certifies target[j] = caller[i] - positive constant
// without arithmetic overflow, using the current dominating interval facts.
// The source parameter must remain unchanged throughout its callable body.
// Rules: rules/analysis/stack_analysis.md — §§22(1–6),26.
type StackArgumentProgress struct {
	CallerParameter, TargetParameter int
	Decrease                         string
}

// stackParameterRanges consumes resolved input contracts and scalar bounds;
// it never supplies a host width, collection size or an invented root contract.
// Rules: rules/analysis/stack_analysis.md — §§21(4–6),22,23,68.
func stackParameterRanges(function Function) []StackParameterRange {
	var result []StackParameterRange
	for _, parameter := range function.Parameters {
		bound := StackParameterRange{}
		typ := parameter.Type
		if !parameter.Ref && !parameter.MutableRef && !parameter.Variadic && isIntegerType(typ) && typ.Unit == "" && typ.Dimension.IsZero() {
			if low, high, known := stackRecursionInputRange(typ); known && low.Cmp(high) <= 0 {
				bound = StackParameterRange{low.String(), high.String()}
			}
		}
		result = append(result, bound)
	}
	return result
}

// stackRecursionInputRange excludes the compatibility int/uint width fallback.
// Explicit two-sided range contracts provide target-independent input bounds;
// fixed-width carriers retain their canonical finite representable range.
// Rules: rules/analysis/stack_analysis.md — §§21–22,68;
// rules/types/types.md — Target-sized integer types.
func stackRecursionInputRange(typ Type) (*big.Int, *big.Int, bool) {
	carrier := typ
	seen := map[*Type]bool{}
	for carrier.NamedBase != nil {
		if seen[carrier.NamedBase] {
			return nil, nil, false
		}
		seen[carrier.NamedBase] = true
		carrier = *carrier.NamedBase
	}
	if !isTargetSizedInteger(carrier) && !carrier.Named && !carrier.Declared {
		return integerTypeInterval(typ)
	}
	var low, high *big.Int
	for _, contract := range typ.Contracts {
		if interval, ok := contract.(RangeContract); ok {
			if interval.Min != nil && (low == nil || interval.Min.Cmp(low) > 0) {
				low = new(big.Int).Set(interval.Min)
			}
			if interval.Max != nil {
				end := new(big.Int).Set(interval.Max)
				if interval.Exclusive {
					end.Sub(end, big.NewInt(1))
				}
				if high == nil || end.Cmp(high) < 0 {
					high = end
				}
			}
		}
	}
	return low, high, low != nil && high != nil
}

// cloneStackCallableNode keeps exported graph views and plan-bound snapshots
// from sharing mutable parameter-range slices.
// Rules: rules/compiler/compiler_analysis.md — immutable analysis results;
// rules/analysis/stack_analysis.md — Summary invalidation.
func cloneStackCallableNode(node CallableNode) CallableNode {
	node.StackParameters = append([]StackParameterRange(nil), node.StackParameters...)
	return node
}

// recordStackArgumentProgress publishes only checked direct-call relations.
// It reuses the canonical constant evaluator, binding-stability and dominating
// range facts while they are in scope; stack composition never rewalks the AST.
// Other argument transformations, mutable parameters, indirect/opaque calls and
// unresolved generic operations retain no positive evidence.
// Rules: rules/analysis/stack_analysis.md — §§22(3–6),26;
// rules/errors/runtime_checks.md — Static proof and check elimination.
func (a *Analyzer) recordStackArgumentProgress(call *ast.CallExpression, target Function, dispatch CallDispatchKind, execution CallExecutionRelation) {
	if dispatch != CallDispatchDirect || !sameStackExecution(execution) || a.currentCallable == "" || len(target.GenericParameters) != 0 || target.GenericTypePack != "" {
		return
	}
	id := a.callGraph.semanticCallSiteID(a.currentCallable, callCalleeDefinitionToken(call), dispatch, execution)
	var progress []StackArgumentProgress
	for j, argument := range call.Arguments {
		expression, ok := argument.(*ast.InfixExpression)
		if !ok || expression.Operator != "-" {
			continue
		}
		source, ok := expression.Left.(*ast.Identifier)
		if !ok || !a.currentStableBindings[source.Value] {
			continue
		}
		decrease, constant := a.constantConditionIntegerValue(expression.Right)
		if !constant || decrease.Sign() <= 0 {
			continue
		}
		low, high, known := a.integerInterval(expression)
		typ := a.expressionTypes[expression]
		if !known || !isIntegerType(typ) || typ.Unit != "" || !typ.Dimension.IsZero() || typ.MinInteger == nil || typ.MaxInteger == nil || low.Cmp(high) > 0 || low.Cmp(typ.MinInteger) < 0 || high.Cmp(typ.MaxInteger) > 0 {
			continue
		}
		for i, parameter := range a.currentFunctionMetadata.Parameters {
			if parameter.Name == source.Value && !parameter.Ref && !parameter.MutableRef && !parameter.Variadic {
				progress = append(progress, StackArgumentProgress{i, j, decrease.String()})
			}
		}
	}
	for i := range a.callGraph.sites {
		if a.callGraph.sites[i].ID == id {
			a.callGraph.sites[i].StackProgress = progress
			return
		}
	}
}

// InferStackRecursionDepthProofs establishes a simple integer ranking measure
// for an entire canonical same-stack SCC. Every entry has a finite canonical
// input range; every internal invocation must strictly decrease the same
// parameter coordinate without overflow. Different names/ranges/step sizes are
// allowed. The shared lower floor bounds the number of simultaneously live
// frames, including entry. Missing evidence leaves Unknown, never Unbounded.
// This baseline deliberately does not attempt multivariate ranking functions.
// Rules: rules/analysis/stack_analysis.md — §§21–26,83,94(6).
func InferStackRecursionDepthProofs(graph *CallGraph, level StackMeasurementLevel, plan string) []*StackRecursionDepthProof {
	if graph == nil || graph.scope.CompilationPlan != "" && graph.scope.CompilationPlan != plan {
		return nil
	}
	var proofs []*StackRecursionDepthProof
	for _, component := range graph.SameStackComponents() {
		if !component.Recursive || len(component.Members) == 0 {
			continue
		}
		if !stackRecursionClosedCalls(graph, component.Members) {
			continue
		}
		entry := component.Members[0]
		node, _ := graph.Node(entry)
		for parameter := range node.StackParameters {
			depth, covered, known := boundedStackComponent(graph, component.Members, parameter)
			if !known {
				continue
			}
			bound, err := NewUpperRecursionDepth(depth)
			if err != nil {
				continue
			}
			proof, err := NewVerifiedStackRecursionDepthProof(graph, entry, level, plan, bound, covered, node.Declaration)
			if err == nil {
				proofs = append(proofs, proof)
				break
			}
		}
	}
	return proofs
}

// stackRecursionClosedCalls excludes opaque or foreign reentry on every
// reachable same-stack path. A decreasing source edge does not constrain an
// unknown callback's inputs. External NoReentry contracts remain owned by the
// explicit verified-proof producers, rather than inferred from names here.
// Rules: rules/analysis/stack_analysis.md — §§26,29–32.
func stackRecursionClosedCalls(graph *CallGraph, entries []CallableID) bool {
	seen := map[CallableID]bool{}
	work := append([]CallableID(nil), entries...)
	for len(work) > 0 {
		id := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[id] {
			continue
		}
		seen[id] = true
		node, exists := graph.Node(id)
		if !exists || node.Extern {
			return false
		}
		for _, effect := range graph.effects[id] {
			if effect.Kind == EffectMayPanicUnknownCallee {
				return false
			}
		}
		for _, site := range graph.Outgoing(id) {
			if !sameStackExecution(site.Execution) {
				continue
			}
			if !site.TargetSet.IsClosed || site.TargetSet.HasOpenContract || site.TargetSet.OpenContract != "" || len(site.Targets) == 0 {
				return false
			}
			work = append(work, site.Targets...)
		}
	}
	return true
}

// boundedStackComponent checks every permitted internal target, not one chosen
// cycle. Since each transition decreases by at least d, floor((max-min)/d)+1
// bounds live component frames. All arithmetic is arbitrary precision. An open
// target set cannot authorize this positive proof even if known targets decrease.
// Rules: rules/analysis/stack_analysis.md — §§21(4–6),25–26.
func boundedStackComponent(graph *CallGraph, members []CallableID, parameter int) (*big.Int, []CallSiteID, bool) {
	inside := map[CallableID]bool{}
	var minimum, maximum, step *big.Int
	for _, id := range members {
		inside[id] = true
		node, _ := graph.Node(id)
		if parameter >= len(node.StackParameters) {
			return nil, nil, false
		}
		input := node.StackParameters[parameter]
		low, lowOK := new(big.Int).SetString(input.Minimum, 10)
		high, highOK := new(big.Int).SetString(input.Maximum, 10)
		if !lowOK || !highOK || low.Cmp(high) > 0 {
			return nil, nil, false
		}
		if minimum == nil || low.Cmp(minimum) < 0 {
			minimum = low
		}
		if maximum == nil || high.Cmp(maximum) > 0 {
			maximum = high
		}
	}
	var covered []CallSiteID
	for _, id := range members {
		for _, site := range graph.Outgoing(id) {
			if !sameStackExecution(site.Execution) {
				continue
			}
			internal := false
			for _, target := range site.Targets {
				internal = internal || inside[target]
			}
			if !internal {
				continue
			}
			if !site.TargetSet.IsClosed || site.TargetSet.HasOpenContract || len(site.Targets) != 1 {
				return nil, nil, false
			}
			var decrease *big.Int
			for _, relation := range site.StackProgress {
				if relation.CallerParameter == parameter && relation.TargetParameter == parameter {
					decrease, _ = new(big.Int).SetString(relation.Decrease, 10)
					break
				}
			}
			if decrease == nil || decrease.Sign() <= 0 {
				return nil, nil, false
			}
			if step == nil || decrease.Cmp(step) < 0 {
				step = decrease
			}
			covered = append(covered, site.ID)
		}
	}
	if step == nil {
		return nil, nil, false
	}
	depth := new(big.Int).Sub(maximum, minimum)
	depth.Quo(depth, step).Add(depth, big.NewInt(1))
	return depth, covered, true
}

// inferredStackProofs supplements explicit verified contracts only for other
// components. Two competing proofs never silently select a smaller bound.
// Rules: rules/analysis/stack_analysis.md — §§26,68; Summary invalidation.
func inferredStackProofs(graph *CallGraph, level StackMeasurementLevel, plan string, supplied []*StackRecursionDepthProof) []*StackRecursionDepthProof {
	result := append([]*StackRecursionDepthProof(nil), supplied...)
	for _, proof := range InferStackRecursionDepthProofs(graph, level, plan) {
		overlap := false
		for _, existing := range supplied {
			if existing == nil {
				continue
			}
			for member := range proof.members {
				overlap = overlap || existing.members[member]
			}
		}
		if !overlap {
			result = append(result, proof)
		}
	}
	return result
}
