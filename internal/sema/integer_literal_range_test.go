package sema

import (
	"strings"
	"testing"
)

// TestIntegerLiteralsFitTheirFinalType checks literals in positions without a
// declared target: the type they end up with decides their range, and each
// one that does not fit is reported once, at the literal.
// Rules: rules/types/types.md — int and uint, § 17.1; rules/foundations/operators.md — §§ 17(2)-(4).
func TestIntegerLiteralsFitTheirFinalType(t *testing.T) {
	const prelude = `module main
type M int
fn Id[T](x: T) T { return x }
fn Two[T](x: T, y: T) T { discard y
    return x }
fn Length[T](x: T[2]) uint { return x.Len }
fn Pack[...T](xs: ...T) uint { return xs.Len }
fn Wide(x: uint64) uint64 { return x }
impl M { fn Same[T](x: T) T { return x } }
fn main() int {
    let mut x := 1
    let mut w: uint64 := 1
    x += 0
    w += 0
    discard w
    BODY
    return x
}
`
	rejected := map[string]string{
		"inferred argument":      "discard Id(N)",
		"negative argument":      "discard Id(-N)",
		"second argument":        "discard Two(1, N)",
		"array argument":         "discard Length([1, N])",
		"pack position":          "discard Pack(1, N)",
		"method argument":        "let m: M := 1\n    discard m.Same(N)",
		"discarded":              "discard N",
		"let":                    "let v := N\n    discard v",
		"assignment":             "x = N",
		"compound assignment":    "x += N",
		"operand":                "discard x + N",
		"comparison":             "if x == N { x = 2 }",
		"array element":          "discard [1, N]",
		"set element":            "let v := {1, N}\n    discard v.Len",
		"interpolation":          "let v := try $\"{N}\" { Err(_) => \"\" }\n    discard v.Len",
		"range bound":            "if x in 0..N { x = 2 }",
		"option payload":         "let v := Some(N)\n    discard v",
		"one above int":          "discard Id(9223372036854775808)",
		"one below int":          "discard Id(-9223372036854775809)",
		"cancelling operands":    "x = N - N",
		"constant operand":       "let v: int := 9223372036854775808 - 1\n    discard v",
		"assignment over uint64": "w = N",
		"element over uint64":    "let v: uint64[2] := [1, N]\n    discard v",
	}
	for name, body := range rejected {
		t.Run(name, func(t *testing.T) {
			body := strings.ReplaceAll(body, "N", "99999999999999999999999")
			errors := analyzeSourceRaw(t, strings.Replace(prelude, "BODY", body, 1))
			if len(errors) == 0 {
				t.Fatal("accepted")
			}
			seen := map[[2]int]bool{}
			for _, reported := range errors {
				at := [2]int{reported.Line, reported.Column}
				if !strings.Contains(reported.Message, " overflows ") || seen[at] {
					t.Fatalf("want one overflow per literal, got %v", errors)
				}
				seen[at] = true
			}
		})
	}
	accepted := map[string]string{
		"largest int":        "discard Id(9223372036854775807)",
		"smallest int":       "discard Id(-9223372036854775808)",
		"smallest assigned":  "x = -9223372036854775808",
		"uint suffix":        "discard Id(18446744073709551615u)",
		"declared uint64":    "let v: uint64 := 18446744073709551615\n    discard v",
		"assigned uint64":    "w = 18446744073709551615",
		"compared uint64":    "if w == 18446744073709551615 { x = 2 }",
		"added uint64":       "w = w / 18446744073709551615",
		"argument uint64":    "discard Wide(18446744073709551615)",
		"converted":          "discard Id(uint64(18446744073709551615))",
		"converted constant": "w = uint64(9223372036854775808 + 1)",
		"wide elements":      "let v: uint64[2] := [1, 18446744073709551615]\n    discard v",
		"wide integer":       "let v: int128 := 170141183460469231731687303715884105727\n    discard v",
		"decimal":            "let v: decimal128 := 99999999999999999999999\n    discard v",
		"wide range":         "if w in 0..18446744073709551615 { x = 2 }",
		"wide option":        "let v: Option[uint64] := Some(18446744073709551615)\n    discard v",
	}
	for name, body := range accepted {
		t.Run(name, func(t *testing.T) {
			for _, reported := range analyzeSourceRaw(t, strings.Replace(prelude, "BODY", body, 1)) {
				if strings.Contains(reported.Message, "overflow") {
					t.Fatal(reported)
				}
			}
		})
	}
}
