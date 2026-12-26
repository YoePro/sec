package main

import (
	"strings"
	"testing"
)

const operatorHoverSource = `module main

unit rpm physical

type Level int range 0..9

fn Run(i: int, u: uint8, f: float64, flag: bool, text: string, o: Option[int], m: int<rpm>, level: Level) void {
    let a := i + 1
    let b := -i
    let c := !flag
    let d := flag && i < 3
    let e := i in 1..3
    let g := o is not None
    let h := f / 2.0
    let j := m * m
    let k := text == "a"
    let l := i << 2
    let n := level + 1
    let mut total := i
    total += 2
    total++
    let mut wide := u
    wide <<= 1
    if o is Some(q) {
        discard q
    }
}
`

// Every operator family shows operation, types, evaluation, failure and
// precedence from the facts Sema recorded.
// Rules: rules/foundations/operators.md — § 110; rules/tooling/lsp.md — "Hover".
func TestOperatorHoverDescribesEveryFamily(t *testing.T) {
	const uri = "file:///operators.sec"
	program, analyzer, release := cachedLSPAnalysis(uri, operatorHoverSource, parseProgramForLSP(uri, operatorHoverSource), sourceOverlay{})
	defer release()
	tokens := sourceTokens(uri, operatorHoverSource)
	for _, test := range []struct {
		line, operator string
		want           []string
	}{
		{"let a :=", "+", []string{"`operator +`", "Signed integer addition.", "Left operand: `int`", "Result: `int`", "left operand, then right operand", "overflow); panics without `try`", "Precedence: additive, left"}},
		{"let b :=", "-", []string{"Signed integer negation.", "Operand: `int`", "Precedence: prefix, right"}},
		{"let c :=", "!", []string{"Logical negation.", "Failure: none"}},
		{"let d :=", "&&", []string{"Lazy logical and.", "the right operand only when the left is true", "short-circuits"}},
		{"let d :=", "<", []string{"Signed integer less than.", "Result: `bool`", "non chainable"}},
		{"let e :=", "in", []string{"Range membership.", "each once"}},
		{"let g :=", "is not", []string{"`operator is not`", "Negated state test."}},
		{"let g :=", "not", []string{"`operator is not`"}},
		{"let h :=", "/", []string{"Floating division.", "Failure: none"}},
		{"let j :=", "*", []string{"Signed integer multiplication.", "Result: `int<rpm*rpm>`"}},
		{"let k :=", "==", []string{"String equality by content."}},
		{"let l :=", "<<", []string{"Left shift.", "Precedence: shift, left"}},
		{"let n :=", "+", []string{"also checked against the contracts"}},
		{"if o", "is", []string{"State test that binds the value of Some"}},
		{"total +=", "+=", []string{"`operator +=`", "stored only after every check"}},
		{"total++", "++", []string{"`operator +=`", "`++` is the statement-only alias of `+= 1`."}},
		{"wide <<=", "<<=", []string{"`operator <<=`", "Left shift.", "Failure: none"}},
	} {
		line := strings.Index(operatorHoverSource, test.line)
		start := line
		if strings.HasSuffix(test.line, ":=") {
			start += len(test.line)
		}
		at := start + strings.Index(operatorHoverSource[start:], test.operator)
		if test.operator == "in" {
			at = start + strings.Index(operatorHoverSource[start:], " in ") + 1
		}
		token, _ := sourceTokenAtPosition(uri, operatorHoverSource, offsetPosition(operatorHoverSource, at))
		hover, ok := operatorHover(operatorHoverSource, program, analyzer, tokens, token)
		if !ok {
			t.Errorf("%s %s: no hover", test.line, test.operator)
			continue
		}
		for _, want := range test.want {
			if !strings.Contains(hover.Contents.Value, want) {
				t.Errorf("%s %s: hover lacks %q:\n%s", test.line, test.operator, want, hover.Contents.Value)
			}
		}
	}
}
