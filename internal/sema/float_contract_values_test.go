package sema

import (
	"testing"

	"sec/internal/diagnostics"
)

// A compile-time-known float that violates a contract is S1068 at every typed
// boundary, also under try; an accepted boundary value and a run-time value
// are not.
//
// Rules:
//   - rules/types/contracts.md — §§ 12(1), 13(3)
func TestFloatConstantContracts(t *testing.T) {
	const prelude = `module main

type Ratio float range 0.0..1.0
type Open float range 0.0..<1.0
type Tenth float32 range 0.0..0.1
type Pick float in [0.5, 1.0]
type Real float finite

fn Take(value: Ratio) void {
    discard value
}

fn Use(input: float) void {
    if input == 0.25 { return }
`
	for _, test := range []struct {
		name, statement string
		rejected        bool
	}{
		{"conversion", "let v := Ratio(1.5)\n discard v", true},
		{"negative", "let v := Ratio(-0.5)\n discard v", true},
		{"initializer", "let v: Ratio := 1.5\n discard v", true},
		{"integer literal", "let v := Ratio(2)\n discard v", true},
		{"expression", "let v := Ratio(1.0 + 0.5)\n discard v", true},
		{"immutable binding", "let n: float := 1.5\n let v := Ratio(n)\n discard v", true},
		{"argument", "Take(Ratio(1.5))", true},
		{"assignment", "let mut v: Ratio := 0.5\n v = Ratio(1.5)\n discard v", true},
		{"try", "let v := try Ratio(-1.5) {\n Err(_) => { return }\n }\n discard v", true},
		{"exclusive maximum", "let v := Open(1.0)\n discard v", true},
		{"membership", "let v := Pick(0.7)\n discard v", true},
		{"infinity", "let v := Real(float.Infinity)\n discard v", true},
		{"inclusive maximum", "let v := Ratio(1.0)\n discard v", false},
		{"maximum rounded to float32", "let v := Tenth(0.1)\n discard v", false},
		{"member", "let v := Pick(0.5)\n discard v", false},
		{"run-time value", "let v := Ratio(input)\n discard v", false},
		{"mutable binding", "let mut n: float := 1.5\n n = input\n let v := Ratio(n)\n discard v", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			violations := 0
			for _, err := range analyzeSource(t, prelude+test.statement+"\n}\n") {
				if err.ID == diagnostics.ValueViolatesContract {
					violations++
				} else {
					t.Errorf("unexpected diagnostic: %s %s", err.ID, err.Message)
				}
			}
			if want := map[bool]int{true: 1}[test.rejected]; violations != want {
				t.Errorf("got %d contract violations, want %d", violations, want)
			}
		})
	}
}
