package sema

import (
	"math/big"
	"os"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestConditionPayloadEffects checks conditional evidence against an independent
// concrete evaluation trace for both values of the source boolean parameter.
// This compares cursor effects and known truth, not the production join algebra.
// Rules: rules/foundations/operators.md — §§11.1,13;
// rules/memory/arena.md — §§83–87,114A(3).
func TestConditionPayloadEffects(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/arena_capacity_conditions.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(string(source), "conditions.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	a := NewAnalyzerWithScalarPlanAndDepth(plan, AnalysisStandard)
	if errors := a.Analyze(parsed.Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	var execute func(ast.Expression, bool) (bool, []int, bool)
	execute = func(expression ast.Expression, flag bool) (bool, []int, bool) {
		switch node := expression.(type) {
		case *ast.BooleanLiteral:
			return node.Value, nil, true
		case *ast.Identifier:
			return flag, nil, node.Value == "condition"
		case *ast.CallExpression:
			name, ok := node.Callee.(*ast.Identifier)
			if !ok {
				return false, nil, false
			}
			switch name.Value {
			case "AllocateTrue", "ForwardAllocate":
				return true, []int{8}, true
			case "AllocateFalse":
				return false, []int{8}, true
			case "AllocateThenReset":
				return true, []int{8, -1}, true
			case "ResetThenAllocate":
				return true, []int{-1, 8}, true
			case "SkipReset", "SkipRecursion":
				return true, nil, true
			case "SkipAllocation":
				return false, nil, true
			case "ResetTrue":
				return true, []int{-1}, true
			case "ResetFalse":
				return false, []int{-1}, true
			}
		case *ast.TryExpression:
			if len(node.Handlers) == 0 {
				return execute(node.Expression, flag)
			}
		case *ast.PrefixExpression:
			result, trace, known := execute(node.Right, flag)
			return !result, trace, known && node.Operator == "!"
		case *ast.InfixExpression:
			left, trace, known := execute(node.Left, flag)
			if !known {
				return false, nil, false
			}
			if node.Operator == "&&" && !left || node.Operator == "||" && left {
				return left, trace, true
			}
			right, after, known := execute(node.Right, flag)
			if !known {
				return false, nil, false
			}
			trace = append(trace, after...)
			switch node.Operator {
			case "&&":
				return left && right, trace, true
			case "||":
				return left || right, trace, true
			case "==":
				return left == right, trace, true
			case "!=":
				return left != right, trace, true
			}
		}
		return false, nil, false
	}
	seen, represented := 0, 0
	for _, statement := range parsed.Program.Statements {
		fn, ok := statement.(*ast.FunctionDeclaration)
		if !ok || fn.Body == nil {
			continue
		}
		domain := ""
		var condition ast.Expression
		for _, statement := range fn.Body.Statements {
			if branch, ok := statement.(*ast.IfStatement); ok {
				condition = branch.Condition
			}
			if call, ok := arenaPayloadExpression(statement).(*ast.CallExpression); ok {
				if fact, ok := a.arenaOperationPlans[call]; ok && fact.Operation == ArenaOperationCreate {
					domain = fact.Domain
				}
			}
		}
		if domain == "" || condition == nil {
			continue
		}
		seen++
		walker := arenaPayloadWalker{analyzer: a, visiting: map[sourceTokenKey]bool{}, callees: map[arenaDemandParameter]arenaPayloadCondition{}}
		got, known := walker.payloadCondition(condition, domain, big.NewInt(16))
		if known {
			represented++
		}
		for _, flag := range []bool{false, true} {
			result, trace, executable := execute(condition, flag)
			if executable != known {
				t.Fatalf("%s: evidence known=%t oracle known=%t", fn.Name.Value, known, executable)
			}
			if !known {
				continue
			}
			current, first, peak := 0, 0, 0
			reset := false
			for _, effect := range trace {
				if effect < 0 {
					if !reset {
						first = current
					}
					reset = true
					current = 0
				} else {
					current += effect
					if current > peak {
						peak = current
					}
				}
			}
			if !reset {
				first = current
			}
			if got.known && got.value != result || got.windows.first.bytes.Int64() > int64(first) || got.windows.last.bytes.Int64() > int64(current) || got.windows.peak.bytes.Int64() > int64(peak) || reset && !got.windows.reset {
				t.Fatalf("%s flag=%t trace=%v: incorrect condition evidence %+v", fn.Name.Value, flag, trace, got)
			}
		}
	}
	if seen != 30 || represented != 25 {
		t.Fatalf("missing condition coverage: %d/%d", seen, represented)
	}
}
