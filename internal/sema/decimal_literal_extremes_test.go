package sema

import (
	"strings"
	"testing"
	"time"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestDecimalLiteralExtremeInputs analyzes extreme decimal literals in
// bounded time with deterministic diagnostics:
//   - a legal int32 scale at either end (1e2147483647m, 1e2147483648m) is
//     accepted, also through constant folding, comparison and checked
//     arithmetic, and never materializes its power of ten;
//   - zero is exact at every spelled exponent;
//   - a literal without an exact legal representation is rejected even
//     without a declared target (`let a := 1e-2147483648m`), once.
//
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 6–8;
// rules/types/types.md — "Decimal scale" (MD-066 § 3(7)).
func TestDecimalLiteralExtremeInputs(t *testing.T) {
	unrepresentable := func(literal, typ string) string {
		return "decimal literal " + literal + " has no exact " + typ + " representation at 3:"
	}
	for _, test := range []struct {
		statement string
		want      string
	}{
		{"let a := 1e2147483647m", ""},
		{"let a := 1e2147483648m", ""},
		{"let a := 0e-2147483648m", ""},
		{"let a: decimal := 0e99999999999m", ""},
		{"let a := 1" + strings.Repeat("0", 40) + "m", ""},
		{"let a := -1.5e-2147483646m", ""},
		{"let a := 1e2147483647m * 2m", ""},
		{"let a := 1e2147483647m > 1m", ""},
		{"let a := 1e2147483647m == 10e2147483646m", ""},
		{"let a := 1e-2147483648m", unrepresentable("1e-2147483648m", "decimal")},
		{"let a := 1.5e-2147483647m", unrepresentable("1.5e-2147483647m", "decimal")},
		{"let a := 12345678901234567890.123e-2147483640m", unrepresentable("12345678901234567890.123e-2147483640m", "decimal")},
		{"let a := 1." + strings.Repeat("0", 5000) + "1m", "has no exact decimal representation"},
		{"let a: decimal := 1e-2147483648m", unrepresentable("1e-2147483648m", "decimal")},
		{"let a: decimal128 := 1e" + strings.Repeat("9", 400) + "m", "has no exact decimal128 representation"},
	} {
		name := test.statement
		if len(name) > 48 {
			name = name[:48]
		}
		t.Run(name, func(t *testing.T) {
			source := "module main\nfn F() Result[void, ArithmeticError] {\n\t" + test.statement + "\n\tdiscard a\n\treturn Ok(void)\n}\n"
			p := parser.New(lexer.New(source))
			program := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}
			start := time.Now()
			errors := NewAnalyzer().Analyze(program)
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Fatalf("analysis took %v; extreme literals must stay bounded", elapsed)
			}
			var decimalErrors []string
			for _, err := range errors {
				if strings.Contains(err.Error(), "decimal") {
					decimalErrors = append(decimalErrors, err.Error())
				}
			}
			if test.want == "" {
				if len(decimalErrors) != 0 {
					t.Fatalf("unexpected decimal diagnostics: %v", decimalErrors)
				}
				return
			}
			if len(decimalErrors) != 1 || !strings.Contains(decimalErrors[0], test.want) {
				t.Fatalf("decimal diagnostics = %v, want exactly one containing %q", decimalErrors, test.want)
			}
		})
	}
}
