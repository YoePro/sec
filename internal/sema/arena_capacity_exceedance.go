package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// ArenaCapacityExceedanceProof is a payload-only lower bound for a
// known success continuation. Alignment or metadata can increase this
// demand, never reduce it. It is not the conservative reservation upper bound
// and is not a successful strict-capacity proof.
// Rules: rules/memory/arena.md — §§16,89,114A(2)–(5),(8);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§79–83.
type ArenaCapacityExceedanceProof struct {
	PayloadBytes    *big.Int
	AllocationSites []lexer.Token
}

// cloneArenaCapacityExceedanceProof detaches published proof evidence.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §76.
func cloneArenaCapacityExceedanceProof(proof *ArenaCapacityExceedanceProof) *ArenaCapacityExceedanceProof {
	if proof == nil {
		return nil
	}
	return &ArenaCapacityExceedanceProof{PayloadBytes: new(big.Int).Set(proof.PayloadBytes),
		AllocationSites: append([]lexer.Token(nil), proof.AllocationSites...)}
}

// provenSequentialArenaCapacityExceedance proves a fixed borrowed domain's
// excess from bodyless-try allocations, structured alternatives and fixed loops. Unsupported
// control flow/effects stop the proof; an upper bound alone never proves excess.
// Rules: rules/memory/arena.md — §§16,40,84,89,114A(2)–(5),(8);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§79–83.
func (a *Analyzer) provenSequentialArenaCapacityExceedance(body *ast.BlockStatement, domain string, capacity *big.Int) *ArenaCapacityExceedanceProof {
	if body == nil || capacity == nil {
		return nil
	}
	windows := emptyArenaPayloadWindows()
	walker := arenaPayloadWalker{analyzer: a, visiting: map[sourceTokenKey]bool{}, callees: map[arenaDemandParameter]arenaPayloadCondition{}}
	started := false
	for _, statement := range body.Statements {
		if !started {
			call, _ := arenaPayloadExpression(statement).(*ast.CallExpression)
			plan, known := a.arenaOperationPlans[call]
			if !known || plan.Domain != domain || plan.Operation != ArenaOperationCreate {
				continue
			}
			if plan.Constructor != "FromBuffer" || plan.BackingKind != "borrowed" || plan.GrowthKind != "fixed" {
				return nil
			}
			started = true
			continue
		}
		next, known := walker.boundedArenaPayloadStatement(statement, domain, capacity)
		if !known {
			break
		}
		windows = joinArenaPayloadWindows(windows, next)
	}
	if windows.peak.bytes.Cmp(capacity) <= 0 {
		return nil
	}
	return &ArenaCapacityExceedanceProof{PayloadBytes: windows.peak.bytes, AllocationSites: windows.peak.sites}
}

// arenaPayloadExpression accepts only immediately evaluated statement values;
// it does not walk handlers, nested expressions or deferred/lambda bodies.
// Rules: rules/memory/arena.md — §§84,89,114A(3).
func arenaPayloadExpression(statement ast.Statement) ast.Expression {
	switch node := statement.(type) {
	case *ast.LetStatement:
		return node.Value
	case *ast.ExpressionStatement:
		return node.Expression
	}
	return nil
}

// boundedArenaPayloadStatement summarizes a fixed loop, structured if, or direct
// operation or closed helper in its known success continuation. Exits, handlers,
// runtime bounds/counts and individually impossible allocations provide no
// composable loop witness. A zero-trip loop contributes no executed body.
// Rules: rules/memory/arena.md — §§40,83–84,89,114A(3)–(5);
// rules/control-flow/flowcontrol_for.md — ranges.
func (w *arenaPayloadWalker) boundedArenaPayloadStatement(statement ast.Statement, domain string, capacity *big.Int) (arenaPayloadWindows, bool) {
	// A bool holder has no Arena storage dependency of its own. Its initializer
	// still executes exactly once here, before any subsequent read or return.
	// Reads keep unknown truth: no value environment or alias substitution is
	// inferred, and assignments remain an unsupported statement boundary.
	// Rules: rules/foundations/operators.md — §11.1;
	// rules/memory/arena.md — §§82–86,114A(3).
	if declaration, ok := statement.(*ast.LetStatement); ok && !declaration.Static && declaration.Contract == nil && declaration.Address == nil && len(declaration.Attributes) == 0 {
		binding, known := w.analyzer.ResolvedBindingOf(declaration.Name)
		if known && binding.Kind == BindingLocal && binding.Type.Kind == BoolType {
			condition, known := w.payloadCondition(declaration.Value, domain, capacity)
			return condition.windows, known
		}
	}

	if branch, ok := statement.(*ast.IfStatement); ok {
		if branch.OptionBinding != nil {
			return arenaPayloadWindows{}, false
		}
		condition, known := w.payloadCondition(branch.Condition, domain, capacity)
		if !known {
			return arenaPayloadWindows{}, false
		}
		if condition.known {
			body := branch.Alternative
			if condition.value {
				body = branch.Consequence
			}
			arm, known := w.payloadBlock(body, domain, capacity)
			if !known {
				return arenaPayloadWindows{}, false
			}
			return joinArenaPayloadWindows(condition.windows, arm), true
		}
		left, known := w.payloadBlock(branch.Consequence, domain, capacity)
		if !known {
			return arenaPayloadWindows{}, false
		}
		right, known := w.payloadBlock(branch.Alternative, domain, capacity)
		if !known {
			return arenaPayloadWindows{}, false
		}
		return joinArenaPayloadWindows(condition.windows, alternativeArenaPayloadWindows(left, right)), true
	}

	if loop, ok := statement.(*ast.ForStatement); ok {
		count := constantTripCount(loop)
		if count == nil {
			return arenaPayloadWindows{}, false
		}
		windows := emptyArenaPayloadWindows()
		if count.Sign() == 0 {
			return windows, true
		}
		if loop.Body == nil {
			return arenaPayloadWindows{}, false
		}
		for _, statement := range loop.Body.Statements {
			next, known := w.boundedArenaPayloadStatement(statement, domain, capacity)
			if !known {
				return arenaPayloadWindows{}, false
			}
			windows = joinArenaPayloadWindows(windows, next)
		}
		return repeatArenaPayloadWindows(windows, count), true
	}
	expression := arenaPayloadExpression(statement)
	attempt, protected := expression.(*ast.TryExpression)
	if protected {
		if len(attempt.Handlers) != 0 {
			return arenaPayloadWindows{}, false
		}
		expression = attempt.Expression
	}
	call, direct := expression.(*ast.CallExpression)
	plan, known := w.analyzer.arenaOperationPlans[call]
	if !direct {
		return arenaPayloadWindows{}, false
	}
	if !known {
		summary, known := w.closedCall(call, domain, capacity, protected, false)
		return summary.windows, known
	}
	if plan.Domain != domain {
		return arenaPayloadWindows{}, false
	}
	windows := emptyArenaPayloadWindows()
	switch plan.Operation {
	case ArenaOperationReset:
		windows.reset = true
	case ArenaOperationNew, ArenaOperationAlloc:
		if !protected || plan.Count == nil || plan.Count.Sign() < 0 || plan.ElementLayout == nil {
			return arenaPayloadWindows{}, false
		}
		payload := new(big.Int).Mul(plan.Count, plan.ElementLayout.SizeBytes)
		if payload.Cmp(capacity) > 0 {
			return arenaPayloadWindows{}, false
		}
		witness := arenaPayloadWitness{bytes: payload, sites: []lexer.Token{plan.Source}}
		windows.first, windows.last, windows.peak = witness, witness, witness
	default:
		return arenaPayloadWindows{}, false
	}
	return windows, true
}
