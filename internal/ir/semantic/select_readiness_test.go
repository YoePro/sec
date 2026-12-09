package semantic

import (
	"errors"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// TestSelectLoweringBoundary consumes analyzed preparation facts, names the
// missing semantic lowering and retains source location without partial IR.
// Facts alone never turn an unsupported select into native execution support.
// Rules: rules/compiler/semantic_ir.md — §§6,80(11–12);
// rules/compiler/compiler_pipeline.md — §§33–34.
func TestSelectLoweringBoundary(t *testing.T) {
	for _, branch := range []string{"after 1<selecttick> => {}", "after Timeout() => {}", "after 0<selecttick> => {} after 0<selecttick> => {}"} {
		source := "module main\nfn Probe() void {\nselect {\n" + branch + "\n}\n}\nfn Timeout() duration { return duration(0<selecttick>) }\n" + selectDurationUnits(t)
		p := parser.New(lexer.NewWithFile(source, "select-boundary.sec"))
		program := p.ParseProgram()
		if errs := p.Errors(); len(errs) != 0 {
			t.Fatal(errs)
		}
		a := sema.NewAnalyzer()
		if errs := a.Analyze(program); len(errs) != 0 {
			t.Fatal(errs)
		}
		module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 20})
		var unsupported *UnsupportedFeatureError
		if module != nil || !errors.As(err, &unsupported) {
			t.Fatalf("select produced IR or lost capability error: %v, %v", module, err)
		}
		if !strings.Contains(unsupported.Feature, "select [after") || !strings.Contains(unsupported.Feature, "commit") || strings.Contains(unsupported.Feature, "*ast.") {
			t.Fatal("select did not retain its semantic limitation", err)
		}
		capability := unsupported.ImplementationCapability()
		if capability.File != "select-boundary.sec" || capability.Line != 3 || capability.Column != 1 {
			t.Fatal("lost select source location", capability)
		}
		// Same source positions are not proof that the new AST was analyzed.
		other := parser.New(lexer.NewWithFile(source, "select-boundary.sec")).ParseProgram()
		module, err = Build(other, a, BuildOptions{RequestedModule: "main", MaxPackage: 20})
		var stale *sema.IteratorLoweringReadinessError
		if module != nil || !errors.As(err, &stale) {
			t.Fatalf("stale snapshot reached representation: %v, %v", module, err)
		}
		otherSelect := other.Statements[1].(*ast.FunctionDeclaration).Body.Statements[0].(*ast.SelectStatement)
		fb := &functionBuilder{owner: &builder{analyzer: a, maxPackage: 20}}
		err = fb.buildSelectStatement(otherSelect)
		if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "without resolved preparation facts") {
			t.Fatal("select boundary reused stale facts", err)
		}
	}
}

// TestSelectBoundedReadinessDoesNotAuthorizeErasure separates non-waiting
// readiness proof from a pure constant operand. Runtime conversion/evaluation
// must retain its capability boundary instead of becoming an empty commit.
// Rules: rules/concurrency/select.md — §§7,31,42,55;
// rules/compiler/semantic_ir.md — §§6,80(11–12).
func TestSelectBoundedReadinessDoesNotAuthorizeErasure(t *testing.T) {
	source := "module main\ntype Zero int8 range 0..0\nfn Probe(count: Zero<selecttick>) void { select { after duration(count) => {} } }\n" + selectDurationUnits(t)
	p := parser.New(lexer.NewWithFile(source, "bounded-select.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	a := sema.NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	var selectStmt *ast.SelectStatement
	for _, stmt := range program.Statements {
		if function, ok := stmt.(*ast.FunctionDeclaration); ok && function.Name.Value == "Probe" {
			selectStmt = function.Body.Statements[0].(*ast.SelectStatement)
		}
	}
	plan, ok := a.ResolvedSelectOf(selectStmt)
	if !ok || plan.MayWait || plan.Candidates[0].ZeroDuration {
		t.Fatalf("invalid readiness/erasure facts: %+v", plan)
	}
	fb := &functionBuilder{owner: &builder{analyzer: a, maxPackage: 20}}
	err := fb.buildSelectStatement(selectStmt)
	var unsupported *UnsupportedFeatureError
	if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "select [after]") {
		t.Fatalf("runtime evaluation was erased: %v", err)
	}
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 20})
	if module != nil || err == nil {
		t.Fatalf("runtime conversion yielded partial IR: %v %v", module, err)
	}
}
