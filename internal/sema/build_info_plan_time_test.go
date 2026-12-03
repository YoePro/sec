package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestBuildInfoPlanTimeExclusion prevents source-selection cycles with or
// without an existing snapshot, without treating semantic CTE as runtime-only.
// Rules: rules/compiler/compiler_known_members.md §113B(2)-(3);
// rules/compiler/compile_time_evaluation.md §§4-6; rules/foundations/attributes.md §28.
func TestBuildInfoPlanTimeExclusion(t *testing.T) {
	for _, condition := range []string{
		`BuildInfo.Current().VersionMajor == 1`,
		`BuildInfo.Current().OperatingSystem == "linux"`,
		`!(BuildInfo.Current().Architecture == "arm64")`,
		`false && BuildInfo.Current().VersionMajor == 1`,
		`true || BuildInfo.Current().VersionMajor == 1`,
	} {
		for _, snapshot := range []bool{false, true} {
			t.Run(condition+"/snapshot="+map[bool]string{false: "absent", true: "present"}[snapshot], func(t *testing.T) {
				source := "module main\n\n@when(" + condition + ")\nfn Selected() int { return 7 }\n"
				p := parser.New(lexer.NewWithFile(source, "selection.sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzer()
				a.SetSourceSelection(linuxAmd64(nil))
				if snapshot {
					a.SetBuildInfo(testBuildInfo)
				}
				errors := a.Analyze(program)
				if len(errors) != 1 {
					t.Fatalf("errors = %v", errors)
				}
				problem := errors[0]
				if problem.ID != diagnostics.AttributeArgumentNotCompileTime || problem.File != "selection.sec" || problem.Line != 3 || problem.EndColumn <= problem.Column ||
					!strings.Contains(problem.Message, "would be circular") || strings.Contains(problem.Message, "run-time execution") ||
					!strings.Contains(problem.Help, "semantic compile-time evaluation") || !strings.Contains(problem.Help, "config.<name>") {
					t.Fatalf("lost plan-time explanation or source span: %+v", problem)
				}
				if len(a.ExcludedDeclarations()) != 1 || len(a.ActiveProgram().Statements) != 1 {
					t.Fatalf("failed selection activated a declaration: %v", a.ActiveProgram())
				}
				ast.Visit(program, func(node any) bool {
					if call, ok := node.(*ast.CallExpression); ok {
						if _, accepted := a.BuildInfoCurrentOf(call); accepted {
							t.Error("plan-time call was materialized from a resolved snapshot")
						}
					}
					return true
				})
			})
		}
	}
}

// TestBuildInfoSemanticCTEAfterSelection permits the same metadata after
// config-based source selection, retaining the supplied target snapshot.
// Rules: rules/compiler/compiler_known_members.md §113B(1)-(4).
func TestBuildInfoSemanticCTEAfterSelection(t *testing.T) {
	source := `module main
@when(config.enabled)
type Major uint64 default BuildInfo.Current().VersionMajor

fn CurrentMajor() uint64 {
    return BuildInfo.Current().VersionMajor
}
`
	p := parser.New(lexer.NewWithFile(source, "semantic.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	a.SetSourceSelection(linuxAmd64(map[string]CompileTimeParameter{"enabled": {Kind: "bool", Bool: true}}))
	a.SetBuildInfo(testBuildInfo)
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	if len(a.ExcludedDeclarations()) != 0 {
		t.Fatal("valid source was excluded")
	}
	accepted := 0
	ast.Visit(program, func(node any) bool {
		if call, ok := node.(*ast.CallExpression); ok {
			if snapshot, ok := a.BuildInfoCurrentOf(call); ok {
				accepted++
				if snapshot.Architecture != testBuildInfo.Architecture || snapshot.VersionMajor != testBuildInfo.VersionMajor {
					t.Fatal("semantic CTE substituted host or default metadata")
				}
			}
		}
		return true
	})
	if accepted == 0 {
		t.Fatal("ordinary BuildInfo use was not resolved")
	}
}

// TestBuildInfoPlanTimeAttributeValidation checks the shared attribute gate
// when no source-selection evaluator is configured; unrelated Current members
// retain the generic call prohibition, never the build-metadata explanation.
// Rules: rules/compiler/compiler_known_members.md §113B(2);
// rules/foundations/attributes.md — "Compile-time arguments".
func TestBuildInfoPlanTimeAttributeValidation(t *testing.T) {
	for _, owner := range []string{"BuildInfo", "Other"} {
		source := "module main\n@when(" + owner + ".Current())\nfn Selected() void {}\n"
		_, errors := analyzeWithBuildInfo(t, source, &testBuildInfo)
		count := 0
		for _, problem := range errors {
			if problem.ID != diagnostics.AttributeArgumentNotCompileTime {
				continue
			}
			count++
			if strings.Contains(problem.Message, "would be circular") != (owner == "BuildInfo") {
				t.Fatalf("wrong plan-time reason for %s: %+v", owner, problem)
			}
		}
		if count != 1 {
			t.Fatalf("attribute gate lost its one required diagnostic: %v", errors)
		}
	}
}
