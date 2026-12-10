package sema

import (
	"os"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"strings"
	"testing"
)

// The owner decision of 2026-12-10 supersedes MD-133 advisory expectations:
// ordinary final calls stay undiagnosed and never become implicit returns.
// Rules: rules/concurrency/spawn.md §3A(8); diagnostics.md §25(8).
func TestSpawnDiscardAdvisory(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/spawn_blocks/advice.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for _, policy := range []string{"default", "off", "warning", "error"} {
			p := parser.New(lexer.New(source))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithDepth(depth)
			if policy != "default" {
				a.SetDiagnosticRules(diagnostics.RulePolicy{"ownership.implicit-discarded-result": policy})
			}
			for attempt := 0; attempt < 2; attempt++ {
				if errors := a.Analyze(program); len(errors) != 0 {
					t.Fatal(depth, policy, errors)
				}
				if facts := a.Warnings(); len(facts) != 0 {
					t.Fatalf("spawn final call produced retired advice: %+v", facts)
				}
				for name, owner := range map[string]string{"Default": "Task", "TaskBody": "Task", "ThreadBody": "Thread", "NestedLambda": "Task", "EarlierCall": "Task"} {
					functions := a.functions[name]
					if len(functions) != 1 || functions[0].ReturnType.Kind != ResultType ||
						functions[0].ReturnType.TypeArgs[0].Name != owner || functions[0].ReturnType.TypeArgs[0].TypeArgs[0].Kind != VoidType {
						t.Fatalf("%s lost declared void child result: %+v", name, functions)
					}
				}
			}
		}
	}
}

// Invalid/must-use/non-void and unsupported process children never get a
// successful-void-handle explanation; advisory suppression changes no errors.
// Rules: rules/concurrency/spawn.md §3A(8); diagnostics.md §25(8).
func TestSpawnDiscardAdvisoryPrecedence(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/spawn_blocks/advice_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range strings.Split(string(data), "// CASE ")[1:] {
		name, source, _ := strings.Cut(part, "\n")
		t.Run(name, func(t *testing.T) {
			for _, policy := range []string{"off", "default", "error"} {
				p := parser.New(lexer.New(source))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzer()
				if policy != "default" {
					a.SetDiagnosticRules(diagnostics.RulePolicy{"ownership.implicit-discarded-result": policy})
				}
				errors := a.Analyze(program)
				if len(errors) == 0 {
					t.Fatal("mandatory error suppressed")
				}
				for _, fact := range append(errors, a.Warnings()...) {
					if strings.Contains(fact.Message, "successful handle") {
						t.Fatalf("invalid child got explanation: %+v", fact)
					}
					if name == "must-use" && fact.ID == diagnostics.ImplicitDiscardedResult {
						t.Fatalf("must-use got advisory: %+v", fact)
					}
				}
			}
		})
	}
}
