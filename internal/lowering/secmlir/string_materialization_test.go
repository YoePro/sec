package secmlir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// buildMD039Module builds one MD-039 fixture at package 19, where Semantic IR
// prepares runtime concatenation as one string.materialize.
func buildMD039Module(t *testing.T, fixture string) *semantic.Module {
	t.Helper()
	source, err := os.ReadFile("../../../testdata/semantic_ir/md039/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(source), fixture))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	analyzer := sema.NewAnalyzer()
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := semantic.Build(program, analyzer, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 19})
	if err != nil {
		t.Fatal(err)
	}
	return module
}

// Runtime concatenation emits one sec.string.materialize per maximal plan,
// with the selected context, the segment kinds and the source failure mode,
// and the module verifies with the real tool under the shared verification
// passes, --sec-verify-arenas, --sec-verify-strings and
// --sec-verify-string-materialization.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21-22, 34, 36.
func TestStringMaterializeEmitsSecMLIR(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	for _, test := range []struct {
		fixture string
		want    []string
	}{
		{"runtime_concat.sec", []string{
			`segment_kinds = ["constant-string", "string", "char", "rune"], failure = "panic", panic_reason = `,
			`segment_kinds = ["constant-string", "string"], failure = "try"}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.result<!sec.string, `,
			`segment_kinds = ["constant-string", "string", "string"], failure = "panic"`,
		}},
		{"fallible_operands.sec", []string{`segment_kinds = ["constant-string", "fallible-text", "constant-string", "fallible-text", "string"], failure = "try"`}},
		{"interpolation.sec", []string{
			`segment_kinds = ["constant-string", "builtin-formatted"], failure = "try", formatters = ["", "CKM-TOSTRING-SIGNED-INTEGER"]}> : (!sec.alloc_context, !sec.string, !sec.int)`,
			`"CKM-TOSTRING-UNSIGNED-INTEGER", "", "CKM-TOSTRING-BOOL", "", "CKM-TOSTRING-FLOAT", "", "CKM-TOSTRING-STRING"]}> : (!sec.alloc_context, !sec.string, !sec.int, !sec.string, ui8, !sec.string, i1, !sec.string, f64, !sec.string, !sec.named<"main::Label", !sec.string>)`,
			`segment_kinds = ["string", "constant-string", "builtin-formatted"], failure = "try"`,
			`segment_kinds = ["constant-string", "string", "constant-string", "char", "rune"], failure = "try"}>`,
		}},
		{"interpolation_user_tostring.sec", []string{
			`"sec.call.direct"`,
			`segment_kinds = ["constant-string", "materialized-string"], failure = "try"}>`,
		}},
		{"interpolation_sequences.sec", []string{
			`formatters = ["", "CKM-TOSTRING-CHAR-SEQUENCE"]}> : (!sec.alloc_context, !sec.string, !sec.array<`,
			`formatters = ["", "CKM-TOSTRING-RUNE-SEQUENCE", ""]}>`,
		}},
		{"append.sec", []string{`segment_kinds = ["string", "string"], failure = "panic"`, `segment_kinds = ["string", "constant-string", "fallible-text", "string"], failure = "try"`}},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			output, err := EmitWithOptions(buildMD039Module(t, test.fixture), testPlan(64), EmitOptions{DialectVersion: 16})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range test.want {
				if !strings.Contains(string(output), want) {
					t.Fatalf("missing %q in:\n%s", want, output)
				}
			}
			path := filepath.Join(t.TempDir(), "module.mlir")
			if err := os.WriteFile(path, output, 0600); err != nil {
				t.Fatal(err)
			}
			if combined, err := exec.Command(tool, path, "--sec-verify-checked-integer-guards", "--sec-verify-result-guards", "--sec-verify-try-handlers", "--sec-verify-union-guards", "--sec-verify-match-cfg", "--sec-verify-arenas", "--sec-verify-strings", "--sec-verify-string-materialization", "-o", os.DevNull).CombinedOutput(); err != nil {
				t.Fatalf("sec-mlir-opt: %v\n%s\nGenerated:\n%s", err, combined, output)
			}
		})
	}
}

// Below schema 15 there is no allocation-context type, so the emitter names
// the boundary instead of printing a partial module.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 105-107.
func TestStringMaterializeNeedsSchema15(t *testing.T) {
	output, err := EmitWithOptions(buildMD039Module(t, "runtime_concat.sec"), testPlan(64), EmitOptions{DialectVersion: 14})
	if len(output) != 0 || err == nil || !strings.Contains(err.Error(), "schema 15") {
		t.Fatalf("expected a schema-15 boundary and no artifact: %s %v", output, err)
	}
}
