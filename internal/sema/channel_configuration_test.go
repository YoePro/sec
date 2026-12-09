package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

const channelConfigurationPrelude = `module main

type Message struct {
    value: int,
}

fn Senders() uint {
    return 4
}

fn Caps() set[ChannelCapability] {
    return { ChannelCapability.Revocation }
}

`

func analyzeChannelConfiguration(t *testing.T, body string) (*Analyzer, *ast.Program, []Error) {
	t.Helper()
	p := parser.New(lexer.New(channelConfigurationPrelude + "fn Make(runtimeSenders: uint, capacity: uint) Result[void, AllocationError] { defer { discard runtimeSenders }\n" + body + "\n    return Ok()\n}\n\nfn main() int {\n    return 0\n}\n"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	analyzer := NewAnalyzer()
	return analyzer, program, analyzer.Analyze(program)
}

func channelCalls(program *ast.Program) []*ast.CallExpression {
	var calls []*ast.CallExpression
	ast.Visit(program, func(node any) bool {
		if call, ok := node.(*ast.CallExpression); ok {
			if identifier, named := call.Callee.(*ast.Identifier); named && identifier.Value == "Channel" {
				calls = append(calls, call)
			}
		}
		return true
	})
	return calls
}

// MD-137 required channel fields: MaxSenders and Capabilities are
// established by semantic CTE in a metadata context (a CTE-legal helper is
// accepted), Capacity stays runtime-capable, omitted, `{}` and
// `set[ChannelCapability] {}` give the same empty membership, and a direct
// capability literal is configuration metadata rather than a runtime set
// construction (MD137 T47, T49, T52, T55, T57).
//
// Rules:
//   - rules/concurrency/channels.md — §§6(3), 6(7) Amendment MD-137
//   - rules/compiler/compile_time_evaluation.md — §8(8)
func TestChannelConfigurationCompileTimeFields(t *testing.T) {
	analyzer, program, errors := analyzeChannelConfiguration(t, `    let a := try Channel[Message](ChannelOptions { Capacity: capacity, MaxSenders: 8 })
    let b := try Channel[Message](ChannelOptions { Capacity: 1, MaxSenders: Senders(), Capabilities: {} })
    let c := try Channel[Message](ChannelOptions { MaxSenders: 2, Capabilities: set[ChannelCapability] {} })
    discard a
    discard b
    discard c`)
	if len(errors) != 0 {
		t.Fatalf("valid configurations rejected: %v", errors)
	}
	calls := channelCalls(program)
	if len(calls) != 3 {
		t.Fatalf("channel constructions = %d", len(calls))
	}
	for index, want := range []int64{8, 4, 2} {
		configuration, ok := analyzer.ResolvedChannelConfigurationOf(calls[index])
		if !ok || configuration.MaxSenders.Int64() != want || len(configuration.Capabilities) != 0 {
			t.Errorf("configuration %d = %+v (%v)", index, configuration, ok)
		}
	}

	analyzer, program, _ = analyzeChannelConfiguration(t, "    let e := try Channel[Message](ChannelOptions { MaxSenders: 2, Capabilities: { ChannelCapability.Revocation, ChannelCapability.Expiration } })\n    discard e")
	direct := 0
	ast.Visit(program, func(node any) bool {
		if literal, ok := node.(*ast.SetLiteral); ok && len(literal.Elements) == 2 {
			direct++
			if _, planned := analyzer.setLiteralSites[literal]; planned {
				t.Errorf("direct capability literal %s was planned as a runtime set construction", literal.String())
			}
		}
		return true
	})
	if direct != 1 {
		t.Fatalf("direct capability literals = %d", direct)
	}
}

// Required fields that cannot be established are compile-time errors that
// name the field, never runtime channel errors and never accepted because a
// value happens to fold; a zero sender limit is rejected; capability
// membership counts duplicates once and, without CompilationPlan channel
// capability facts, a nonempty capability set (direct or from a CTE-legal
// helper) fails closed even under try (MD137 T48, T50, T51, T53, T54, T56, T67).
//
// Rules:
//   - rules/concurrency/channels.md — §§6(2)–(7), 56(4) Amendment MD-137
func TestChannelConfigurationRejections(t *testing.T) {
	for name, check := range map[string]struct{ body, id, want string }{
		"runtime MaxSenders":  {"    let d := try Channel[Message](ChannelOptions { MaxSenders: runtimeSenders })\n    discard d", diagnostics.CompileTimeEvaluationFailed, "channel MaxSenders runtimeSenders is not compile-time evaluable"},
		"zero default":        {"    let g := try Channel[Message](ChannelOptions {})\n    discard g", "", "MaxSenders must be at least 1"},
		"capability boundary": {"    let e := try Channel[Message](ChannelOptions { MaxSenders: 2, Capabilities: { ChannelCapability.Revocation, ChannelCapability.Expiration, ChannelCapability.Revocation } })\n    discard e", diagnostics.CompilerCapabilityUnavailable, "channel capability ChannelCapability.Revocation, ChannelCapability.Expiration at"},
		"helper capability":   {"    let f := try Channel[Message](ChannelOptions { MaxSenders: 2, Capabilities: Caps() })\n    discard f", diagnostics.CompilerCapabilityUnavailable, "channel capability ChannelCapability.Revocation at"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, errors := analyzeChannelConfiguration(t, check.body)
			for _, err := range errors {
				if (check.id == "" || err.ID == check.id) && strings.Contains(err.Error(), check.want) {
					return
				}
			}
			t.Fatalf("missing %s %q in %v", check.id, check.want, errors)
		})
	}
}
