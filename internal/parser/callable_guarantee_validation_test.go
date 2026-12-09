package parser

import (
	"testing"

	"sec/internal/lexer"
)

// TestCallableGuaranteeInvalidArgumentsAndPlacement enforces MD-045 T04,T06,
// T08,T11,T12 through the canonical attribute shape/attachment registry.
// Value evaluation and duplicate evaluated measurement levels belong to Sema.
// Rules: rules/foundations/attributes.md — §§68(9),72(6),96(3),97(1).
func TestCallableGuaranteeInvalidArgumentsAndPlacement(t *testing.T) {
	for _, source := range []string{
		"@stackBound() fn F() void {}",
		"@stackBound(64) fn F() void {}",
		"@stackBound(measurement: \"machine\") fn F() void {}",
		"@stackBound(bytes: 1, bytes: 2) fn F() void {}",
		"@stackBound(bytes: 1, extra: 2) fn F() void {}",
		"@noReentry(1) fn F() void {}",
		"@noReentry @noReentry fn F() void {}",
		"@stackBound(bytes: 1) interface I { fn F() void }",
		"type S struct {}\n@noReentry impl S {}",
		"@stackBound(bytes: 1) let Value := 1",
		"type S struct { @noReentry value: int }",
		"type S struct { @stackBound(bytes: 1) property Value: int { get { return 1 } } }",
		"fn F[@noReentry T]() void {}",
		"fn F(value: @stackBound(bytes: 1) fn() void) void {}",
		"fn F() void { @noReentry let callback := fn() void {} }",
	} {
		t.Run(source, func(t *testing.T) {
			p := New(lexer.New("module main\n" + source + "\n"))
			p.ParseProgram()
			if len(p.Diagnostics()) == 0 {
				t.Fatal("accepted invalid callable guarantee")
			}
		})
	}
}
