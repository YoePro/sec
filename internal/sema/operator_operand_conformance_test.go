package sema

import (
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

const operatorOperandPrelude = "type E enum { A, B }\ntype P struct { v: int }\ntype Count int\n"

// Each operator accepts its own operand families and no other, and every
// rejection carries a stable identifier and a correction.
// Rules: rules/foundations/operators.md — §§ 15, 16, 22, 23, 33, 38, 41, 56, 63–69, 75, 84–87, 100, 108.
func TestOperatorOperandMatrix(t *testing.T) {
	valid := []string{
		"-i", "+i", "+u", "-f", "+f", "-d", "~i", "~u", "!flag", "-n", "~n",
		"i + 1", "u + 1", "f + 1.5", "d + 1.5m", "i % 2", "f % 2.0", "d % 2m", "i / 2",
		"i & 1", "i | 1", "i ^ 1", "i << 1", "u >> 1", "n << 1",
		"flag && flag", "flag || flag", "i < 2", "f <= 2.0", "d > 1m", "c < c", "text < text",
		"i == 1", "i == d", "u < d", "i < i32", "i == i32", "n < n", "n == 1", "f < 2.0", "p == p", "e != e", "arr == arr", "text == text", "flag == flag",
		"i in 1..3", "i not in 1..<3", "i in arr", "c in 'a'..'z'", "n + n",
	}
	invalid := []struct{ expression, id string }{
		{"-flag", diagnostics.OperatorIncompatibleOperands}, {"+flag", diagnostics.OperatorIncompatibleOperands},
		{"-text", diagnostics.OperatorIncompatibleOperands}, {"-u", diagnostics.OperatorIncompatibleOperands},
		{"-e", diagnostics.OperatorIncompatibleOperands}, {"+p", diagnostics.OperatorIncompatibleOperands},
		{"-arr", diagnostics.OperatorIncompatibleOperands}, {"-c", diagnostics.OperatorIncompatibleOperands},
		{"!i", diagnostics.OperatorIncompatibleOperands}, {"!text", diagnostics.OperatorIncompatibleOperands},
		{"~f", diagnostics.OperatorIncompatibleOperands}, {"~flag", diagnostics.OperatorIncompatibleOperands},
		{"~d", diagnostics.OperatorIncompatibleOperands},
		{"flag + 1", diagnostics.OperatorIncompatibleOperands}, {"text - text", diagnostics.OperatorIncompatibleOperands},
		{"p + p", diagnostics.OperatorIncompatibleOperands}, {"e + e", diagnostics.OperatorIncompatibleOperands},
		{"arr + arr", diagnostics.OperatorIncompatibleOperands}, {"text * 3", diagnostics.OperatorIncompatibleOperands},
		{"i + u", diagnostics.OperatorIncompatibleOperands}, {"i + f", diagnostics.OperatorIncompatibleOperands},
		{"f + d", diagnostics.OperatorIncompatibleOperands}, {"n + i", diagnostics.OperatorIncompatibleOperands},
		{"i & f", diagnostics.OperatorIncompatibleOperands}, {"i & u", diagnostics.OperatorIncompatibleOperands},
		{"flag & flag", diagnostics.OperatorIncompatibleOperands}, {"e | e", diagnostics.OperatorIncompatibleOperands},
		{"f << 1", diagnostics.OperatorIncompatibleOperands}, {"i << f", diagnostics.OperatorIncompatibleOperands},
		{"i && flag", diagnostics.OperatorIncompatibleOperands}, {"flag || 1", diagnostics.OperatorIncompatibleOperands},
		{"i x i", diagnostics.OperatorIncompatibleOperands},
		{"c + 1", diagnostics.OperatorInvalidConcatOperand}, {"text + i", diagnostics.OperatorInvalidConcatOperand},
		{"p < p", diagnostics.OperatorNonOrderable}, {"e < e", diagnostics.OperatorNonOrderable},
		{"flag < flag", diagnostics.OperatorNonOrderable}, {"arr < arr", diagnostics.OperatorNonOrderable},
		{"i == flag", diagnostics.OperatorNonComparable}, {"arr == p", diagnostics.OperatorNonComparable},
		{"i == text", diagnostics.OperatorNonComparable},
		{"i == u", diagnostics.OperatorNonComparable}, {"i == f", diagnostics.OperatorNonComparable},
		{"f != d", diagnostics.OperatorNonComparable}, {"n == i", diagnostics.OperatorNonComparable},
		{"i < u", diagnostics.OperatorNonOrderable}, {"i < f", diagnostics.OperatorNonOrderable},
		{"f >= d", diagnostics.OperatorNonOrderable}, {"n < i", diagnostics.OperatorNonOrderable},
		{"i in 1..text", diagnostics.OperatorInvalidMembership}, {"flag in 1..3", diagnostics.OperatorInvalidMembership},
		{"i in p", diagnostics.OperatorInvalidMembership}, {"text in arr", diagnostics.OperatorInvalidMembership},
		{"i < 2 < 3", diagnostics.ParserChainedComparison}, {"i == 1 == flag", diagnostics.ParserChainedComparison},
		{"i << 64", diagnostics.OperatorInvalidShiftCount}, {"i >> -1", diagnostics.OperatorInvalidShiftCount},
		{"1 / 0", diagnostics.OperatorDivisionByZero}, {"i / 0", diagnostics.OperatorDivisionByZero},
		{"u % 0", diagnostics.OperatorRemainderByZero}, {"n / 0", diagnostics.OperatorDivisionByZero},
		{"d / 0m", diagnostics.OperatorDivisionByZero}, {"d % 0m", diagnostics.OperatorRemainderByZero},
	}
	for _, expression := range valid {
		t.Run(expression, func(t *testing.T) { checkOperatorDiagnostic(t, "discard "+expression, "") })
	}
	for _, test := range invalid {
		t.Run(test.expression, func(t *testing.T) { checkOperatorDiagnostic(t, "discard "+test.expression, test.id) })
	}
}

// Compound assignment follows the operand rules of its underlying operator.
// Rules: rules/foundations/operators.md — §§ 84–87, 108.
func TestCompoundOperatorOperandMatrix(t *testing.T) {
	for _, test := range []struct{ statement, id string }{
		{"i += 1", ""}, {"i -= 1", ""}, {"i *= 2", ""}, {"i /= 2", ""}, {"i %= 2", ""}, {"i &= 1", ""}, {"i |= 1", ""}, {"i ^= 1", ""},
		{"i <<= 1", ""}, {"i >>= 1", ""}, {"i++", ""}, {"i--", ""}, {"f += 1.5", ""}, {"f %= 2.0", ""}, {"d *= 2m", ""}, {"text += \"x\"", ""},
		{"i += flag", diagnostics.OperatorIncompatibleOperands}, {"i += u", diagnostics.OperatorIncompatibleOperands},
		{"i += f", diagnostics.OperatorIncompatibleOperands}, {"i &= f", diagnostics.OperatorIncompatibleOperands},
		{"u <<= flag", diagnostics.OperatorIncompatibleOperands}, {"f &= 1", diagnostics.OperatorIncompatibleOperands},
		{"f <<= 1", diagnostics.OperatorIncompatibleOperands}, {"flag += flag", diagnostics.OperatorIncompatibleOperands},
		{"flag &= flag", diagnostics.OperatorIncompatibleOperands}, {"e += e", diagnostics.OperatorIncompatibleOperands},
		{"p += p", diagnostics.OperatorIncompatibleOperands}, {"arr += arr", diagnostics.OperatorIncompatibleOperands},
		{"flag++", diagnostics.OperatorIncompatibleOperands}, {"text -= text", diagnostics.OperatorIncompatibleOperands},
		{"text += i", diagnostics.OperatorInvalidConcatOperand},
		{"i /= 0", diagnostics.OperatorDivisionByZero}, {"i %= 0", diagnostics.OperatorRemainderByZero}, {"d /= 0m", diagnostics.OperatorDivisionByZero},
	} {
		t.Run(test.statement, func(t *testing.T) { checkOperatorDiagnostic(t, test.statement, test.id) })
	}
}

func checkOperatorDiagnostic(t *testing.T, statement, id string) {
	t.Helper()
	source := "module main\n" + operatorOperandPrelude + `fn Run(startI: int, startU: uint, startF: float64, startD: decimal, startText: string, startFlag: bool, c: char, startE: E, startP: P, startN: Count, i32: int32) void {
    let mut i := startI
    let mut u := startU
    let mut f := startF
    let mut d := startD
    let mut text := startText
    let mut flag := startFlag
    let mut e := startE
    let mut p := startP
    let mut n := startN
    let mut arr: int[2] := [1, 2]
    i = i | 0
    u = u | 0
    f = 1.0
    d = 1m
    text = "t"
    flag = true
    e = E.B
    p = P { v: 2 }
    n = Count(3)
    arr = [3, 4]
    ` + statement + `
    Keep(i, u, f, d, text, flag, c, e, p, n, arr, i32)
}
fn Keep(i: int, u: uint, f: float64, d: decimal, text: string, flag: bool, c: char, e: E, p: P, n: Count, arr: int[2], i32: int32) void {
    discard i
    discard u
    discard f
    discard d
    discard text
    discard flag
    discard c
    discard e
    discard p
    discard n
    discard arr
    discard i32
}
`
	parsed := parser.New(lexer.NewWithFile(source, "operators.sec")).Parse()
	if len(parsed.Diagnostics) != 0 {
		t.Fatalf("parse: %+v", parsed.Diagnostics)
	}
	analyzer := NewAnalyzer()
	analyzer.Analyze(parsed.Program)
	errors := analyzer.errors
	if id == "" {
		if len(errors) != 0 {
			t.Fatalf("unexpected errors: %v", errors)
		}
		return
	}
	if len(errors) != 1 || errors[0].ID != id || errors[0].Help == "" {
		t.Fatalf("errors = %+v, want one %s with help", errors, id)
	}
}
