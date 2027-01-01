package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Every accepted operator has one recorded description with its operation,
// operand and result types, evaluation order, precedence and failure class. An
// operator without a fact could not be lowered, explained or counted in an
// effect proof.
// Rules: rules/foundations/operators.md — §§ 94(2), 110, 113.
func TestEveryAcceptedOperatorIsDescribed(t *testing.T) {
	for _, op := range []string{"-i", "+i", "+u", "-f", "+f", "-d", "+d", "~i", "!flag", "-n", "+n", "~n", "i + 1", "i - i", "u * 2", "i / 2", "i % 2", "f + 1.5", "f % 2.0", "d + 1.5m", "d % 2m", "i + d", "i & 1", "i | 1", "i ^ 1", "i << 1", "u >> 1", "n << 1", "n + n",
		"flag && flag", "flag || flag", "i < 2", "f <= 2.0", "d > 1m", "c < c", "r < r", "text < text", "i < i32", "i == d", "u < d",
		"i == 1", "p == p", "e != e", "arr == arr", "text == text", "flag == flag", "flag != flag", "c == c", "r == r", "un == un", "du < du", "ts == ts",
		"i in 1..3", "i not in 1..<3", "i in arr", "c in 'a'..'z'", "f in 1.0..2.0", "d in 1m..2m", "text in ts", "m < m", "m + m", "m * m", "-m", "m == m", "text + text", "c + text", "c + c", "cn + 1", "cn * cn", "cn < cn", "cn == cn", "-cn", "~cu", "cn in 1..3", "ts != ts", "cp == cp", "o is None", "un is One", "i + i32"} {
		source := "module main\ntype E enum { A, B }\ntype P struct { v: int }\ntype Count int\ntype Small int range 0..9\ntype U union { One(int), Two }\nunit rpm physical\n" +
			"fn Run(i: int, u: uint, f: float64, d: decimal, text: string, flag: bool, c: char, r: rune, e: E, p: P, n: Count, i32: int32, arr: int[2], ts: string[2], un: U, du: duration, m: int<rpm>, cn: Small, cu: uint8, cp: P[2], o: Option[int]) void {\n let q := " + op + "\n discard q\n}\n"
		parsed := parser.New(lexer.NewWithFile(source, "o.sec")).Parse()
		if len(parsed.Diagnostics) != 0 {
			t.Errorf("%s: %s", op, parsed.Diagnostics[0].Message)
			continue
		}
		analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: "amd64", Profile: "hosted", Allocation: layout.AssumedAllocation("hosted"), PointerWidthBits: 64})
		analyzer.Analyze(parsed.Program)
		for _, finding := range analyzer.errors {
			if finding.ID != "S3103" {
				t.Errorf("%s: %s", op, finding.Message)
			}
		}
		var value ast.Expression
		for _, statement := range parsed.Program.Statements {
			if fn, ok := statement.(*ast.FunctionDeclaration); ok {
				value = fn.Body.Statements[0].(*ast.LetStatement).Value
			}
		}
		got, ok := analyzer.DescribeOperator(value)
		if !ok {
			t.Errorf("%s: no operator description", op)
			continue
		}
		if got.Name == "" || got.Left == nil || got.Result == nil || got.Evaluation == "" || got.Precedence == "" || got.Class == "" {
			t.Errorf("%s: incomplete description %+v", op, got)
		}
		if (got.Class == OperatorRuntimeCheck || got.Class == OperatorMaterializes) != (got.Failure != "") {
			t.Errorf("%s: class %s with failure %q", op, got.Class, got.Failure)
		}
	}
}

// Arithmetic on quantities overflows like arithmetic on its carrier, so it is
// no more a proof of @noPanic than the plain operation.
// Rules: rules/types/units.md — § 27; rules/errors/panic.md — § 25.
func TestQuantityArithmeticMayPanic(t *testing.T) {
	for body, fails := range map[string]bool{
		"return a + b": true, "return a - b": true, "return -a": true, "return a * 2": true, "return a % b": true,
		"return +a": false, "return a": false,
	} {
		source := "module main\nunit rpm physical\n@noPanic\nfn Run(a: int<rpm>, b: int<rpm>) int<rpm> {\n discard b\n " + body + "\n}\n"
		if strings.Contains(body, "b") {
			source = strings.Replace(source, " discard b\n", "", 1)
		}
		parsed := parser.New(lexer.NewWithFile(source, "q.sec")).Parse()
		analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: "amd64", Profile: "hosted", Allocation: layout.AssumedAllocation("hosted"), PointerWidthBits: 64})
		analyzer.Analyze(parsed.Program)
		found := false
		for _, finding := range analyzer.errors {
			found = found || finding.ID == "S1092"
			if finding.ID != "S1092" {
				t.Errorf("%s: %s", body, finding.Message)
			}
		}
		if found != fails {
			t.Errorf("%s: may panic = %v, want %v", body, found, fails)
		}
	}
}
