package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// TestDecimalLiteralMatrixDiagnostics checks the negative half of the P21
// literal matrix end to end through the CLI: a coefficient just beyond the
// signed 64/128-bit width, a scale outside int32, a huge exponent (bounded
// time, no expansion), the retired `d` suffix, a hexadecimal-float spelling
// and a malformed digit separator each stop with their own diagnostic.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 7–8, 35.
func TestDecimalLiteralMatrixDiagnostics(t *testing.T) {
	directory := t.TempDir()
	huge := "1e" + strings.Repeat("9", 200000) + "m"
	for index, test := range []struct {
		name, typ, literal, want string
	}{
		{"decimal-beyond-i64", "decimal", "9223372036854775808m", "has no exact decimal representation"},
		{"decimal-below-i64", "decimal", "-9223372036854775809m", "has no exact decimal representation"},
		{"decimal128-beyond-i128", "decimal128", "170141183460469231731687303715884105728m", "has no exact decimal128 representation"},
		{"decimal128-below-i128", "decimal128", "-170141183460469231731687303715884105729m", "has no exact decimal128 representation"},
		{"scale-beyond-int32", "decimal", "1e-2147483649m", "has no exact decimal representation"},
		{"huge-exponent", "decimal", huge, "has no exact decimal representation"},
		{"retired-d-suffix", "decimal", "1.5d", "literal suffix 'd' was replaced by 'm' for decimal"},
		{"hex-float-spelling", "decimal", "0x1.8p1m", "fractional and exponent forms accept only g or m"},
		{"digit-separator", "decimal", "1__0m", "digit separators must occur between valid digits"},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := filepath.Join(directory, test.name+".sec")
			source := "module main\nfn main() int {\n    let x: " + test.typ + " := " + test.literal + "\n    discard x\n    return 42\n}\n"
			if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			_, stderr, code := runCLIForDiagnostics(t, "check", file)
			if elapsed := time.Since(start); elapsed > 20*time.Second {
				t.Fatalf("case %d took %s; literal checks must stay bounded", index, elapsed)
			}
			if code == 0 || !strings.Contains(stderr, test.want) {
				t.Fatalf("check exited %d, want a failure containing %q:\n%s", code, test.want, stderr)
			}
		})
	}
}

// TestDecimalLiteralsRoundTripToSecMLIR checks the positive half: every
// literal form of decimal_literals.sec (unsuffixed fraction, separators,
// leading dot, binary/octal/hex `m`, exponents, trailing zeros, negative
// zero, the signed 64/128-bit coefficient boundaries, and decimal128 shaped
// directly beyond the 64-bit range) reaches Sec MLIR with its source lexeme,
// exact coefficient and scale, and the module carries no binary float.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 7–8, 35.
func TestDecimalLiteralsRoundTripToSecMLIR(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", "../../testdata/build/native/decimal_literals.sec", "-o", "-")
	if code != 0 {
		t.Fatalf("emit-sec-mlir exited %d: %s", code, stderr)
	}
	for _, want := range []string{
		`coefficient = "314", lexeme = "3.14", scale = 2 : i32}> : () -> !sec.decimal`,
		`coefficient = "100025", lexeme = "1_000.25m", scale = 2 : i32`,
		`coefficient = "5", lexeme = ".5m", scale = 1 : i32`,
		`coefficient = "16", lexeme = "0x10m", scale = 0 : i32`,
		`coefficient = "5", lexeme = "0b101m", scale = 0 : i32`,
		`coefficient = "15", lexeme = "0o17m", scale = 0 : i32`,
		`coefficient = "1", lexeme = "1e3m", scale = -3 : i32`,
		`coefficient = "1250", lexeme = "1.250e-3m", scale = 6 : i32`,
		`coefficient = "1500", lexeme = "1.500m", scale = 3 : i32`,
		`coefficient = "0", lexeme = "(-0.0m)", scale = 1 : i32`,
		`coefficient = "9223372036854775807", lexeme = "9223372036854775807m", scale = 0 : i32}> : () -> !sec.decimal`,
		`coefficient = "-9223372036854775808", lexeme = "(-9223372036854775808m)", scale = 0 : i32}> : () -> !sec.decimal`,
		`coefficient = "9223372036854775807", lexeme = "0.9223372036854775807m", scale = 19 : i32`,
		// 92233720368547758070 needs 65 bits; only its exact trailing zero
		// moves, to the coarser scale 18.
		`coefficient = "9223372036854775807", lexeme = "9.2233720368547758070m", scale = 18 : i32`,
		`coefficient = "170141183460469231731687303715884105727", lexeme = "170141183460469231731687303715884105727m", scale = 0 : i32}> : () -> !sec.decimal128`,
		`coefficient = "-170141183460469231731687303715884105728", lexeme = "(-170141183460469231731687303715884105728m)", scale = 0 : i32}> : () -> !sec.decimal128`,
		`coefficient = "9223372036854775808", lexeme = "9223372036854775808m", scale = 0 : i32}> : () -> !sec.decimal128`,
		`coefficient = "1234567890123456789012345678901", lexeme = "1234567890123456789012345.678901m", scale = 6 : i32}> : () -> !sec.decimal128`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("Sec MLIR lacks %s", want)
		}
	}
	// Whole words only: an ABI fingerprint may hold the digits "f64".
	for _, forbidden := range []string{`sec\.const\.float`, `!sec\.float`, `\bf64\b`, `\bf32\b`} {
		if regexp.MustCompile(forbidden).MatchString(stdout) {
			t.Errorf("decimal literals pass through binary float: found %q", forbidden)
		}
	}
}
