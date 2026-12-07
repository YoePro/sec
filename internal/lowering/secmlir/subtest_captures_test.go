package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	semantic "sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

const subtestCaptureSource = `module entries

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

test "captures" {
    let limit := 3
    let mut count := 0
    let token := Token { id: 1 }
    testing.Run("reads", capture(ref limit) fn() void {
        testing.Expect(*limit == 3)
    })
    testing.Run("writes", capture(ref mut count) fn() void {
        *count = *count + 1
    })
    testing.Run("owns", capture(<-token) fn() void {
        testing.Log("owner")
    })
    testing.Expect(count == 1)
}
`

// TestSubtestCapturesEmitVerifiedSecMLIR emits subtest functions with
// borrow captures (reference parameters with caller-owned-borrow facts) and
// a move capture (an owned parameter tracked by the subtest's cleanup) at
// schema 15 and verifies places, references, cleanups and ownership with
// sec-mlir-opt (testing.md § 22.4; lambda-functions.md §§ 17–20).
func TestSubtestCapturesEmitVerifiedSecMLIR(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	parsed := parser.New(lexer.NewWithFile(subtestCaptureSource, "entries_test.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	analyzer := sema.NewAnalyzer()
	analyzer.SetCompilationMode(sema.CompilationTest)
	if errs := analyzer.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := semantic.Build(parsed.Program, analyzer, semantic.BuildOptions{RequestedModule: "entries", SourceFiles: []string{"entries_test.sec"}, MaxPackage: 19, Tests: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	output, err := EmitWithOptions(module, testPlan(64), EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	text := string(output)
	for _, want := range []string{`sec.subtest = {site = 1 : i32, test = 1 : i32}`, `"sec.ref.borrow_shared"`, `"sec.ref.borrow_mut"`, `"sec.cleanup.track_owned"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("module lacks %q:\n%s", want, text)
		}
	}
	verify := exec.Command(tool, "--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}
}
