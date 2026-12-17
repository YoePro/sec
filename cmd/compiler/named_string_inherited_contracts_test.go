package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"sec/internal/sema/stringcontract"
	"sec/internal/testsupport"
)

// Compare native inherited conjunctions to the canonical string-plan evaluator:
// execution order is effective order, while payload indices stay declaration-local.
// Rules: rules/types/contracts.md — §§9(7),13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§12,30.
func TestNamedStringInheritedContractMatrix(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	plan, err := stringcontract.New([]stringcontract.Requirement{
		{Kind: "minByteLen", Bound: "4", DeclarationIndex: 0},
		{Kind: "maxLen", Bound: "3", DeclarationIndex: 1},
		{Kind: "minLen", Bound: "2", DeclarationIndex: 0},
		{Kind: "maxByteLen", Bound: "6", DeclarationIndex: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile("../../testdata/build/native/named_string_inherited_contracts.sec.in")
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{"", "a", "ab", "abcd", "😀", "😀😀", "éΩ", "e\u0301", "a😀", "\x00\x00😀", "\x00abc", "ééé", "😀é", "界界", "界界界", "\U0010ffffa"}
	var checks strings.Builder
	codes := map[string]int{"minByteLen": 10, "maxLen": 20, "minLen": 30, "maxByteLen": 40}
	for i, text := range texts {
		expected := 0
		if violation, valid := plan.Validate(text); !valid {
			expected = codes[violation.Kind] + int(violation.DeclarationIndex)
		}
		// Sec uses braced Unicode escapes and accepts raw valid Unicode.
		literal := strconv.Quote(text)
		literal = strings.NewReplacer(`\x00`, `\u{0000}`, `\U0010ffff`, `\u{10FFFF}`).Replace(literal)
		fmt.Fprintf(&checks, "    if Check(%s) != %d { return %d }\n", literal, expected, i+1)
	}
	source := strings.Replace(string(input), "$CHECKS", checks.String(), 1)
	path := filepath.Join(t.TempDir(), "inherited.sec")
	if err = os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err = runNativeProgram(t, path); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("native differential: %v; exit 1..%d identifies text index", err, len(texts))
	}
}
