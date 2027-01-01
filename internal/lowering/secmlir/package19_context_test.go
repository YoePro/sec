package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// P19-36 (P19 § 154; P19 §§ 51-64, 77, 107-109, 119): the allocation-context
// matrix through schema-15 Sec MLIR. Allocation through an explicit Arena
// MayAllocate without requiring context; an ambient allocation (T[] Append)
// requires it and synchronous propagation carries it A -> B -> C as the
// hidden first input and first call operand; a function without the
// requirement gets none; a lexical Arena in scope is never taken as the
// context (the caller's hidden input is forwarded, no context is produced
// from the Arena); only the entry root produces the target-provided context.
// Missing context is tested separately by TestPackage19MissingContextDiagnostics
// without requiring the native tool. The spawn boundary is covered by
// TestAllocationContextRequirements and the foreign-ABI rejection by the
// Semantic IR verifier matrix. TestPackage19SelectedContextMatrix covers the
// remaining explicit/local logical producer rows; source producers are P19-10B.
func TestPackage19AllocationContextMatrix(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/lowering/package19_context_matrix.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := buildPackage19TargetSource(t, string(source), "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	text := string(output)
	const hidden = `(%v0: !sec.alloc_context {sec.hidden_allocation_context = true})`
	const forwarded = `"sec.call.direct"(%v0) <{callee = @`
	for _, name := range []string{"Grow", "Middle", "Outer", "Lexical"} {
		body := package19FunctionText(t, text, name)
		if !strings.Contains(body, hidden) || !strings.Contains(body, `sec.requires_allocation_context = true`) {
			t.Fatalf("%s: want the hidden context input:\n%s", name, body)
		}
		if strings.Contains(body, `"sec.alloc_context.`) {
			t.Fatalf("%s: a propagated context must not be produced locally:\n%s", name, body)
		}
		if name != "Grow" && (!strings.Contains(body, forwarded) || !strings.Contains(body, `sec.argument_actions = ["allocation-context"`)) {
			t.Fatalf("%s: the hidden input is not forwarded as the first call operand:\n%s", name, body)
		}
	}
	for _, name := range []string{"Explicit", "Pure"} {
		body := package19FunctionText(t, text, name)
		if strings.Contains(body, "!sec.alloc_context") || strings.Contains(body, "sec.requires_allocation_context") {
			t.Fatalf("%s: must not receive a context:\n%s", name, body)
		}
	}
	if body := package19FunctionText(t, text, "Explicit"); !strings.Contains(body, `sec.may_allocate = "may-allocate"`) || !strings.Contains(body, `"sec.arena.alloc"`) {
		t.Fatalf("Explicit: MayAllocate through the explicit Arena:\n%s", body)
	}
	if body := package19FunctionText(t, text, "Pure"); strings.Contains(body, `sec.may_allocate = "may-allocate"`) {
		t.Fatalf("Pure: must not allocate:\n%s", body)
	}
	entry := package19FunctionText(t, text, "main")
	if strings.Count(text, `"sec.alloc_context.target"`) != 1 || !strings.Contains(entry, `"sec.alloc_context.target"() <{origin_plan = "target-provided:hosted"}>`) || strings.Contains(entry, hidden) {
		t.Fatalf("only the entry root produces the target-provided context:\n%s", text)
	}
	if strings.Count(text, "sec.hidden_allocation_context = true") != 4 {
		t.Fatalf("exactly Grow, Middle, Outer and Lexical take a hidden context:\n%s", text)
	}
	verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions",
		"--sec-verify-places", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}

}

// TestPackage19MissingContextDiagnostics runs the source error rows without a
// native-tool prerequisite. Unresolved capabilities and a known noalloc policy
// are distinct causes; both reject allocation before IR on either target width.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§61,154;
// rules/platform/target_profiles.md — §41A(10).
func TestPackage19MissingContextDiagnostics(t *testing.T) {
	const file = "../../../testdata/lowering/package19_context_missing.sec"
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, profile := range []string{"noalloc", "freestanding"} {
			t.Run(arch+"/"+profile, func(t *testing.T) {
				parsed := parser.New(lexer.NewWithFile(string(source), file)).Parse()
				if parsed.HasErrors {
					t.Fatal(parsed.Diagnostics)
				}
				analyzer := sema.NewAnalyzerWithScalarPlan(plan)
				analyzer.AssumeAllocationPolicy(profile)
				errors := analyzer.Analyze(parsed.Program)
				if profile == "noalloc" {
					if len(errors) == 0 || errors[0].ID != diagnostics.NoAllocViolation || !strings.Contains(errors[0].Message, "main -> Outer -> Middle -> Grow") {
						t.Fatalf("want noalloc error with causal path: %v", errors)
					}
					if !analyzer.AllocationCapabilities().ProfileKnown {
						t.Fatal("known noalloc profile became Unknown")
					}
					return
				}
				if analyzer.AllocationCapabilities().ProfileKnown {
					t.Fatal("unresolved profile acquired known capabilities")
				}
				if len(errors) != 1 || errors[0].ID != diagnostics.CollectionGrowthWithoutAllocationContext || !strings.Contains(errors[0].Message, `target profile "freestanding" are unresolved`) {
					t.Fatalf("want targeted S1293 Unknown-context error: %v", errors)
				}
				diagnostic := errors[0]
				if diagnostic.Severity != diagnostics.SeverityError || diagnostic.File != file || diagnostic.Line <= 0 || diagnostic.Column <= 0 || !strings.Contains(diagnostic.Help, "resolved allocation profile") {
					t.Fatalf("incomplete context diagnostic: %+v", diagnostic)
				}
			})
		}
	}
}
