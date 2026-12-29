package semantic

import (
	"fmt"
	"strings"
	"testing"
)

// A `c::long_double` constant has the target's C format: x87's 80 bits on
// x86-64, binary128 on arm64 and binary64 on 32-bit Arm.
// Rules: rules/platform/ffi.md — § 5; rules/compiler/semantic_ir.md — § 58(8).
func TestLongDoubleConstantsFollowTheTarget(t *testing.T) {
	for arch, want := range map[string]FloatConstant{
		"amd64": {High: 0x3FFB, Bits: 0xCCCCCCCCCCCCCCCD, Format: 80, Canonical: true},
		"arm64": {High: 0x3FFB999999999999, Bits: 0x999999999999999A, Format: 128, Canonical: true},
		"armv7": {Bits: 0x3FB999999999999A, Format: 64, Canonical: true},
	} {
		module := callABIModuleOf(t, "module main\n\nfn Tenth() c::long_double { return 0.1 }\n", arch)
		var constant *FloatConstant
		for _, function := range module.Functions {
			for _, block := range function.Blocks {
				for index := range block.Operations {
					if op := &block.Operations[index]; op.Kind == OpConstFloat {
						constant = op.Float
					}
				}
			}
		}
		if constant == nil || *constant != want {
			t.Errorf("%s: %+v, want %+v", arch, constant, want)
			continue
		}
		if text := fmt.Sprintf("bits=0x%s format=binary%d", constant.Hex(), constant.Format); !strings.Contains(Format(module), text) {
			t.Errorf("%s: the module lacks %s", arch, text)
		}
		if want.Format == 80 {
			constant.High |= 1 << 16
			if err := Verify(module); err == nil {
				t.Error("a pattern above 80 bits verifies")
			}
		}
	}
}
