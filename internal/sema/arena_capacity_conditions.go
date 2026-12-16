package sema

import (
	"math/big"

	"sec/internal/ast"
)

// arenaPayloadCondition retains evaluated Arena effects separately from known
// boolean truth. Unknown truth explores both arms without losing Reset barriers.
// Rules: rules/memory/arena.md — §§65–69,83,114A(3); operators.md — §13.
type arenaPayloadCondition struct {
	windows      arenaPayloadWindows
	value, known bool
}

// payloadCondition preserves left-to-right boolean evaluation, including lazy
// right operands. Only primitive boolean reads/operators and resolved closed
// Arena helpers with representable boolean returns supply condition evidence.
// Unknown calls/getters/counts/exits remain proof boundaries.
// Rules: rules/foundations/operators.md — §§11.1,13;
// rules/memory/arena.md — §§65–69,83–87,114A(3),(5).
func (w *arenaPayloadWalker) payloadCondition(expression ast.Expression, domain string, capacity *big.Int) (arenaPayloadCondition, bool) {
	empty := arenaPayloadCondition{windows: emptyArenaPayloadWindows()}
	switch node := expression.(type) {
	case *ast.BooleanLiteral:
		empty.value, empty.known = node.Value, true
		return empty, true
	case *ast.Identifier:
		binding, known := w.analyzer.ResolvedBindingOf(node)
		return empty, known && binding.Type.Kind == BoolType && (binding.Kind == BindingLocal || binding.Kind == BindingParameter)
	case *ast.PrefixExpression:
		if node.Operator != "!" {
			return empty, false
		}
		result, known := w.payloadCondition(node.Right, domain, capacity)
		result.value = !result.value
		return result, known
	case *ast.CallExpression:
		return w.payloadConditionCall(node, domain, capacity, false)
	case *ast.TryExpression:
		if len(node.Handlers) != 0 {
			return empty, false
		}
		call, ok := node.Expression.(*ast.CallExpression)
		if !ok {
			return empty, false
		}
		return w.payloadConditionCall(call, domain, capacity, true)
	case *ast.InfixExpression:
		if node.Operator != "&&" && node.Operator != "||" && node.Operator != "==" && node.Operator != "!=" {
			return empty, false
		}
		left, known := w.payloadCondition(node.Left, domain, capacity)
		if !known {
			return empty, false
		}
		lazy := node.Operator == "&&" || node.Operator == "||"
		if lazy && left.known && (node.Operator == "&&" && !left.value || node.Operator == "||" && left.value) {
			return left, true
		}
		right, known := w.payloadCondition(node.Right, domain, capacity)
		if !known {
			return empty, false
		}
		effects := right.windows
		if lazy && !left.known {
			effects = alternativeArenaPayloadWindows(emptyArenaPayloadWindows(), effects)
		}
		result := arenaPayloadCondition{windows: joinArenaPayloadWindows(left.windows, effects), known: left.known && right.known}
		switch node.Operator {
		case "&&":
			result.value = left.value && right.value
			if right.known && !right.value {
				result.known = true
				result.value = false
			}
		case "||":
			result.value = left.value || right.value
			if right.known && right.value {
				result.known = true
				result.value = true
			}
		case "==":
			result.value = left.value == right.value
		case "!=":
			result.value = left.value != right.value
		}
		return result, true
	}
	return empty, false
}

// payloadConditionCall consumes the cached closed-call effects and return-truth
// evidence together. Return expressions are evaluated inside the callee recursion
// guard, so forwarding and short circuit cannot hide recursive effects.
// Rules: rules/memory/arena.md — §§68,85–87,114A(3),(5); P19 §81.
func (w *arenaPayloadWalker) payloadConditionCall(call *ast.CallExpression, domain string, capacity *big.Int, protected bool) (arenaPayloadCondition, bool) {
	return w.closedCall(call, domain, capacity, protected, true)
}
