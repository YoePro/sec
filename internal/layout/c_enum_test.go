package layout

import (
	"math/big"
	"testing"
)

// The expected carriers are those clang gives the same C enums.
// Rules: rules/platform/abi.md — § 20; rules/platform/ffi.md — § 19.
func TestCEnumCarrier(t *testing.T) {
	wide := int64(5000000000)
	for _, test := range []struct {
		model            CABIModel
		minimum, maximum int64
		signed           bool
		bits             uint16
		ok               bool
	}{
		{CModelSysVX8664, 0, 200, false, 32, true},
		{CModelSysVX8664, -1, 1, true, 32, true},
		{CModelSysVX8664, 0, 4294967295, false, 32, true},
		{CModelSysVX8664, -1, 3000000000, true, 64, true},
		{CModelSysVX8664, 0, wide, false, 64, true},
		{CModelAAPCSLinuxHF, 0, wide, false, 64, true},
		{CModelWindowsX64, 0, 200, true, 32, true},
		{CModelWindowsX64, 0, wide, true, 0, false},
		{CModelAAPCSBareMetal, 0, 1, false, 0, false},
	} {
		signed, bits, ok := test.model.EnumCarrier(big.NewInt(test.minimum), big.NewInt(test.maximum))
		if ok != test.ok || ok && (signed != test.signed || bits != test.bits) {
			t.Errorf("%s %d..%d = signed %v, %d bits, %v", test.model.Name, test.minimum, test.maximum, signed, bits, ok)
		}
	}
	if CModelAAPCSBareMetal.EnumRule.Known() || !CModelSysVX8664.EnumRule.Known() {
		t.Error("only bare-metal Arm leaves the enum representation open")
	}
}
