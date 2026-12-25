package secmlir

import (
	"math/big"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
)

// A register static is written as its stored bytes: the declared byte order
// decides, and the target's only when the register declares none.
//
// Rules:
//   - rules/memory/layout.md — § 17(6)-(8)
//   - rules/declarations/registers.md — § 8
//   - MD-110 — § 11(5)
func TestRegisterStaticBytes(t *testing.T) {
	const register semantic.TypeID = 7
	cases := []struct {
		width        uint16
		order        string
		bits         int64
		little, wide string
	}{
		{16, "big-endian", 0x1234, `["18", "52"]`, `["18", "52"]`},
		{16, "little-endian", 0x1234, `["52", "18"]`, `["52", "18"]`},
		{16, "", 0x1234, `["52", "18"]`, `["18", "52"]`},
		{12, "big-endian", 0xABC, `["10", "188"]`, `["10", "188"]`},
		{24, "little-endian", 1, `["1", "0", "0"]`, `["1", "0", "0"]`},
		{4, "", 9, `["9"]`, `["9"]`},
	}
	for _, test := range cases {
		module := &semantic.Module{Registers: []semantic.RegisterDefinition{{TypeID: register, Width: test.width, ByteOrder: test.order}}}
		initializer := semantic.StaticInitializer{Register: register, Integer: big.NewInt(test.bits)}
		for endianness, want := range map[layout.Endianness]string{layout.LittleEndian: test.little, layout.BigEndian: test.wide} {
			emit := &emitter{module: module, plan: layout.ResolvedScalarPlan{Endianness: endianness}}
			if got := emit.staticComponentsText(initializer); got != want {
				t.Errorf("register[%d] %q %#x on %s: got %s, want %s", test.width, test.order, test.bits, endianness, got, want)
			}
		}
	}
}
