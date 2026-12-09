package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// unusedLocalFindings returns the S3101/S3102 findings of source as
// "ID name line" strings, failing on any other error.
func unusedLocalFindings(t *testing.T, source string) []string {
	t.Helper()
	var findings []string
	for _, err := range analyzeSourceRaw(t, source) {
		if err.ID != diagnostics.UnusedLocalVariable && err.ID != diagnostics.UnusedLocalConstant {
			t.Fatalf("unexpected error: %+v", err)
		}
		if err.Severity != diagnostics.SeverityError || err.Help == "" {
			t.Fatalf("unused local is not a mandatory error with help: %+v", err)
		}
		name := strings.Fields(err.Message)[2]
		findings = append(findings, fmt.Sprintf("%s %s %d", err.ID, name, err.Line))
	}
	return findings
}

// A local `let mut` whose value is never used is S3101 and an immutable
// `let` is S3102 (owner decisions 2026-12-09). A write alone is not a use;
// `discard name`, a read, a borrow, a member write and a capture are uses.
// Rules: rules/tooling/diagnostics.md — §§ 22(1)-(3), 22(5), 22(5a); rules/control-flow/discard.md — § 1(1).
func TestUnusedLocalBindingsAreMandatoryErrors(t *testing.T) {
	got := unusedLocalFindings(t, `module main
type Pair struct { left: int, right: int }
fn Use(flag: bool) int { defer { discard flag }
    let constant := 1
    let mut variable := 2
    let mut written := 3
    written = 4
    written += 5
    let discarded := 6
    discard discarded
    let read := 7
    let mut pair := Pair { left: 1, right: 2 }
    let member := ref mut pair
    member.right = 3
    let captured := 8
    let closure := capture(captured) fn() int { return captured }
    return read + closure()
}
`)
	want := []string{"S3102 constant 4", "S3101 variable 5", "S3101 written 6"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("findings = %v, want %v", got, want)
	}
}

// Every function-like body is analysed: methods, accessors, init/free,
// lambdas, defer bodies, nested blocks and test blocks; module-level
// bindings, parameters and pattern bindings are not local lets.
// Rules: rules/tooling/diagnostics.md — §§ 22(1), 22(5a).
func TestUnusedLocalBindingsReachEveryBody(t *testing.T) {
	got := unusedLocalFindings(t, `module main
let Module := 1
type Counter struct { value: int }
impl Counter {
    fn Method() int {
        let inMethod := 1
        return self.value
    }
    property Doubled: int {
        get {
            let inGetter := 2
            return self.value * 2
        }
    }
}
fn Body(parameter: int, items: int[]) void {
    let lambda := fn() void {
        let inLambda := 3
    }
    lambda()
    defer {
        let inDefer := 4
    }
    if parameter > 0 {
        let inBranch := 5
    }
    for _ in items {
        let inLoop := 6
    }
}
`)
	want := []string{"S3102 inMethod 6", "S3102 inGetter 11", "S3102 inLambda 18", "S3102 inDefer 22", "S3102 inBranch 25", "S3102 inLoop 28"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("findings = %v, want %v", got, want)
	}
}

// An owner whose end of lifetime is observable is exempt: a custom free, or
// a closure whose environment owns such a value (§ 22(3)).
// Rules: rules/tooling/diagnostics.md — § 22(3); rules/memory/destruction.md.
func TestUnusedLocalObservableDestructionIsExempt(t *testing.T) {
	got := unusedLocalFindings(t, `module main
type Res struct { id: int }
impl Res {
    free {
    }
}
fn Use() int {
    let owner := Res { id: 1 }
    let source := Res { id: 2 }
    let take := capture(<-source) fn() Res {
        return source
    }
    let plain := 3
    return 0
}
`)
	if want := "S3102 plain 13"; strings.Join(got, ",") != want {
		t.Fatalf("findings = %v, want %s", got, want)
	}
}

// Unresolved or otherwise invalid code proves no non-use: the analysis is
// silent while another error is reported (§ 22(5)).
// Rules: rules/tooling/diagnostics.md — § 22(5).
func TestUnusedLocalSuppressedByOtherErrors(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
fn Use() void {
    let unused := 1
    let broken: int := Missing()
}
`)
	if len(errors) == 0 {
		t.Fatal("want the unresolved call error")
	}
	for _, err := range errors {
		if err.ID == diagnostics.UnusedLocalVariable || err.ID == diagnostics.UnusedLocalConstant {
			t.Fatalf("unused local reported beside another error: %+v", errors)
		}
	}
}

// Compiler-owned core, standard-library and platform bodies are diagnosed
// by their owners, never reported to the importing program (§ 22(5a)).
// Rules: rules/tooling/diagnostics.md — § 22(5a).
func TestUnusedLocalNotReportedForLibrarySources(t *testing.T) {
	for _, provenance := range []ast.SourceProvenance{ast.SourceStdlib, ast.SourcePlatform} {
		p := parser.New(lexer.NewWithFile("module main\nfn Use() void {\n    let unused := 1\n}\n", "library.sec"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		program.SourceProvenance = map[string]ast.SourceProvenance{"library.sec": provenance}
		if errors := NewAnalyzer().Analyze(program); len(errors) != 0 {
			t.Fatalf("%s: %v", provenance, errors)
		}
	}
}
