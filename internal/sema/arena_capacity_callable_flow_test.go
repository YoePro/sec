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

// TestHelperReturnFlowTraces compares abstract exit channels with independent
// concrete source traces. Unknown local branch reads sample both bool values;
// the interpreter stops immediately at return and does not use window algebra.
// Rules: rules/control-flow/flowcontrol_if.md — §§2–4,18–19;
// rules/memory/arena.md — §§82–86,114A(3).
func TestHelperReturnFlowTraces(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/arena_capacity_helper_returns.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(string(source), "helper_returns.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	a := NewAnalyzerWithScalarPlanAndDepth(plan, AnalysisStandard)
	if errors := a.Analyze(parsed.Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	declarations := map[string]*ast.FunctionDeclaration{}
	for _, statement := range parsed.Program.Statements {
		if fn, ok := statement.(*ast.FunctionDeclaration); ok {
			declarations[fn.Name.Value] = fn
		}
	}
	type exit struct {
		trace           []int
		returned, value bool
	}
	var expression func(ast.Expression, bool) (bool, []int)
	var block func(*ast.BlockStatement, bool) exit
	expression = func(value ast.Expression, flag bool) (bool, []int) {
		switch node := value.(type) {
		case nil:
			return false, nil
		case *ast.BooleanLiteral:
			return node.Value, nil
		case *ast.Identifier:
			if node.Value != "branch" {
				t.Fatalf("unmodeled identifier %s", node.Value)
			}
			return flag, nil
		case *ast.OkExpression:
			return expression(node.Value, flag)
		case *ast.TryExpression:
			if len(node.Handlers) != 0 {
				t.Fatal("oracle encountered local handler")
			}
			return expression(node.Expression, flag)
		case *ast.CallExpression:
			if operation, ok := a.arenaOperationPlans[node]; ok {
				switch operation.Operation {
				case ArenaOperationReset:
					return false, []int{-1}
				case ArenaOperationAlloc:
					if operation.Count == nil || operation.ElementType.Name != "byte" {
						t.Fatal("oracle requires fixed byte allocation")
					}
					return false, []int{int(operation.Count.Int64())}
				}
			}
			name, ok := node.Callee.(*ast.Identifier)
			if !ok || declarations[name.Value] == nil || name.Value == "RecursiveHelper" {
				t.Fatal("oracle encountered unknown or executed recursive callee")
			}
			result := block(declarations[name.Value].Body, flag)
			return result.value, result.trace
		}
		t.Fatalf("unmodeled expression %T", value)
		return false, nil
	}
	block = func(body *ast.BlockStatement, flag bool) exit {
		result := exit{}
		if body == nil {
			return result
		}
		for _, statement := range body.Statements {
			switch node := statement.(type) {
			case *ast.LetStatement:
				_, trace := expression(node.Value, flag)
				result.trace = append(result.trace, trace...)
			case *ast.ExpressionStatement:
				_, trace := expression(node.Expression, flag)
				result.trace = append(result.trace, trace...)
			case *ast.ReturnStatement:
				value, trace := expression(node.Value, flag)
				result.trace = append(result.trace, trace...)
				result.returned, result.value = true, value
				return result
			case *ast.IfStatement:
				condition, trace := expression(node.Condition, flag)
				result.trace = append(result.trace, trace...)
				body := node.Alternative
				if condition {
					body = node.Consequence
				}
				arm := block(body, flag)
				result.trace = append(result.trace, arm.trace...)
				if arm.returned {
					result.returned, result.value = true, arm.value
					return result
				}
			default:
				t.Fatalf("unmodeled statement %T", statement)
			}
		}
		return result
	}
	cases := []struct {
		name            string
		result, boolean bool
	}{
		{"BothHelper", true, false}, {"FallthroughHelper", true, false},
		{"BeforeCommonHelper", true, false}, {"ResetCanFitHelper", true, false},
		{"CommonPrefixHelper", true, false}, {"BoolHelper", true, true},
		{"VoidHelper", false, false}, {"KnownSkipHelper", true, false},
		{"FalsePredicate", false, true}, {"AgreeHelper", true, true},
	}
	for _, test := range cases {
		fn := declarations[test.name]
		binding, found := a.ResolvedBindingOf(fn.Parameters[0].Name)
		if !found {
			t.Fatal("missing parameter binding", test.name)
		}
		walker := arenaPayloadWalker{analyzer: a, visiting: map[sourceTokenKey]bool{}, callees: map[arenaDemandParameter]arenaPayloadCondition{}}
		flow, known := walker.payloadCallableBlock(fn.Body, test.result, test.boolean, arenaArgumentDomain(binding.Type), big.NewInt(16))
		if !known {
			t.Fatal("missing flow proof", test.name)
		}
		for _, flag := range []bool{false, true} {
			concrete := block(fn.Body, flag)
			windows := flow.continuing
			if concrete.returned {
				if flow.returned == nil {
					t.Fatal("lost return", test.name)
				}
				if test.boolean && flow.returned.known && flow.returned.value != concrete.value {
					t.Fatal("invented return truth", test.name)
				}
				windows = &flow.returned.windows
			}
			if windows == nil {
				t.Fatal("lost continuing path", test.name)
			}
			cursor, first, peak, reset := 0, 0, 0, false
			for _, effect := range concrete.trace {
				if effect < 0 {
					if !reset {
						first = cursor
					}
					reset, cursor = true, 0
				} else {
					cursor += effect
					if cursor > peak {
						peak = cursor
					}
				}
			}
			if !reset {
				first = cursor
			}
			if windows.first.bytes.Int64() > int64(first) || windows.last.bytes.Int64() > int64(cursor) || windows.peak.bytes.Int64() > int64(peak) || reset && !windows.reset {
				t.Fatalf("%s flag=%t returned=%t trace=%v: excessive lower bound %+v", test.name, flag, concrete.returned, concrete.trace, windows)
			}
		}
	}
}
