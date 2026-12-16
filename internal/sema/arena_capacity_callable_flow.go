package sema

import (
	"math/big"

	"sec/internal/ast"
)

// arenaPayloadFlow keeps already-returned helper paths separate from continuing
// paths. A missing path is not an executed empty path; only represented success
// returns may contribute to the caller's success-continuation lower bound.
// Rules: rules/declarations/functions.md — §12; rules/memory/arena.md — §§82–86,114A(3).
type arenaPayloadFlow struct {
	continuing *arenaPayloadWindows
	returned   *arenaPayloadCondition
}

// payloadCallableBlock sequences effects only along continuing paths, retaining
// earlier returns independently. Unsupported reachable effects stop refinement;
// statements after a proven return are not executed or inspected for effects.
// Rules: rules/control-flow/flowcontrol_if.md — §§2–4,18–19;
// rules/memory/arena.md — §§82–86,114A(3),(5).
func (w *arenaPayloadWalker) payloadCallableBlock(block *ast.BlockStatement, result, boolean bool, domain string, capacity *big.Int) (arenaPayloadFlow, bool) {
	empty := emptyArenaPayloadWindows()
	flow := arenaPayloadFlow{continuing: &empty}
	if block == nil {
		return flow, true
	}
	for _, statement := range block.Statements {
		if flow.continuing == nil {
			break
		}
		next, known := w.payloadCallableStatement(statement, result, boolean, domain, capacity)
		if !known {
			return arenaPayloadFlow{}, false
		}
		next = prefixArenaPayloadFlow(*flow.continuing, next)
		flow.returned = alternativeArenaPayloadReturns(flow.returned, next.returned)
		flow.continuing = next.continuing
	}
	return flow, true
}

// payloadCallableStatement separates structured helper returns from statements
// that continue. Branch conditions execute before either arm. Loops containing
// exits and locally handled failures keep the existing conservative boundary.
// Rules: rules/control-flow/flowcontrol_if.md — §§2–4,18–19;
// rules/errors/errorhandling.md — §§5,26; arena.md — §§82–86,114A(3),(5).
func (w *arenaPayloadWalker) payloadCallableStatement(statement ast.Statement, result, boolean bool, domain string, capacity *big.Int) (arenaPayloadFlow, bool) {
	if terminal, ok := statement.(*ast.ReturnStatement); ok {
		if terminal.BlockTarget.Line != 0 {
			return arenaPayloadFlow{}, false
		}
		returned, known := w.payloadReturn(terminal, result, boolean, domain, capacity)
		return arenaPayloadFlow{returned: &returned}, known
	}
	if branch, ok := statement.(*ast.IfStatement); ok {
		if branch.OptionBinding != nil {
			return arenaPayloadFlow{}, false
		}
		condition, known := w.payloadCondition(branch.Condition, domain, capacity)
		if !known {
			return arenaPayloadFlow{}, false
		}
		if condition.known {
			body := branch.Alternative
			if condition.value {
				body = branch.Consequence
			}
			flow, known := w.payloadCallableBlock(body, result, boolean, domain, capacity)
			if !known {
				return arenaPayloadFlow{}, false
			}
			return prefixArenaPayloadFlow(condition.windows, flow), true
		}
		left, known := w.payloadCallableBlock(branch.Consequence, result, boolean, domain, capacity)
		if !known {
			return arenaPayloadFlow{}, false
		}
		right, known := w.payloadCallableBlock(branch.Alternative, result, boolean, domain, capacity)
		if !known {
			return arenaPayloadFlow{}, false
		}
		joined := arenaPayloadFlow{returned: alternativeArenaPayloadReturns(left.returned, right.returned)}
		switch {
		case left.continuing == nil:
			joined.continuing = right.continuing
		case right.continuing == nil:
			joined.continuing = left.continuing
		default:
			windows := alternativeArenaPayloadWindows(*left.continuing, *right.continuing)
			joined.continuing = &windows
		}
		return prefixArenaPayloadFlow(condition.windows, joined), true
	}
	windows, known := w.boundedArenaPayloadStatement(statement, domain, capacity)
	return arenaPayloadFlow{continuing: &windows}, known
}

// prefixArenaPayloadFlow charges an executed prefix on each reachable exit kind
// without mutating shared cached summaries or charging nonexistent paths.
// Rules: rules/memory/arena.md — §§82–86,114A(3).
func prefixArenaPayloadFlow(prefix arenaPayloadWindows, flow arenaPayloadFlow) arenaPayloadFlow {
	if flow.continuing != nil {
		windows := joinArenaPayloadWindows(prefix, *flow.continuing)
		flow.continuing = &windows
	}
	if flow.returned != nil {
		returned := *flow.returned
		returned.windows = joinArenaPayloadWindows(prefix, returned.windows)
		flow.returned = &returned
	}
	return flow
}

// alternativeArenaPayloadReturns joins only represented successful returns.
// Truth is known only if every return agrees; payload windows remain per-path
// minima, never demand maxima. A nonexistent return supplies no empty alternative.
// Rules: rules/memory/arena.md — §§83,86,114A(3); operators.md — §13.
func alternativeArenaPayloadReturns(left, right *arenaPayloadCondition) *arenaPayloadCondition {
	if left == nil {
		return right
	}
	if right == nil {
		return left
	}
	joined := arenaPayloadCondition{
		windows: alternativeArenaPayloadWindows(left.windows, right.windows),
		value:   left.value,
		known:   left.known && right.known && left.value == right.value,
	}
	return &joined
}
