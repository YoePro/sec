package semantic

import (
	"strings"
	"testing"
)

// Bitfields that share bytes are fields of one storage register; the others
// keep their field identity without bytes of their own.
// Rules: rules/platform/ffi.md — §§ 20, 50; rules/compiler/semantic_ir.md — § 23.
func TestForeignBitfieldDefinitions(t *testing.T) {
	module := callABIModuleOf(t, `module main
extern "C" type Flags struct { on: c::uint bit[1], mode: c::uint bit[3], _: c::uint bit[4], level: c::int bit[5], tail: c::uchar, }
fn Use(flags: ref mut Flags) c::int {
    flags.mode = 5
    return flags.level
}
`, "amd64")
	var flags *StructDefinition
	for index := range module.Structs {
		if module.Structs[index].Name == "Flags" {
			flags = &module.Structs[index]
		}
	}
	if flags == nil || len(flags.Fields) != 4 || len(flags.Bitfields) != 3 {
		t.Fatalf("Flags = %+v", flags)
	}
	for index, want := range []BitfieldDefinition{{Field: 0, FirstBit: 0, Width: 1}, {Field: 1, FirstBit: 1, Width: 3}, {Field: 2, Storage: 2, FirstBit: 0, Width: 5}} {
		got := flags.Bitfields[index]
		if got.Field != want.Field || got.Storage != want.Storage || got.FirstBit != want.FirstBit || got.Width != want.Width {
			t.Errorf("bitfield %d = %+v, want %+v", index, got, want)
		}
	}
	text := Format(module)
	for _, want := range []string{"register.value.extract", "register.value.update", "register.value.to-bits"} {
		if !strings.Contains(text, want) {
			t.Errorf("printed module lacks %q:\n%s", want, text)
		}
	}
	saved := flags.Bitfields[1]
	for message, breakIt := range map[string]func(*BitfieldDefinition){
		"overlaps another":   func(field *BitfieldDefinition) { field.FirstBit = 0 },
		"has no valid field": func(field *BitfieldDefinition) { field.Width = 0 },
		"lies outside":       func(field *BitfieldDefinition) { field.FirstBit = 200 },
	} {
		breakIt(&flags.Bitfields[1])
		if err := verifyBitfieldDefinitions(module); err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("verifier says %v, want %q", err, message)
		}
		flags.Bitfields[1] = saved
	}
	flags.ForeignABI = ""
	if err := verifyBitfieldDefinitions(module); err == nil || !strings.Contains(err.Error(), "without a C ABI") {
		t.Errorf("bitfields outside C verify: %v", err)
	}
}

// Rules: rules/platform/ffi.md — §§ 22, 50.
func TestForeignFlexibleArrayDefinition(t *testing.T) {
	module := callABIModuleOf(t, `module main
extern "C" type Packet struct { length: c::int, data: c::flex[byte], }
fn First(packet: ref Packet) byte { unsafe { return packet.data.Ptr.Read() } }
`, "amd64")
	for index := range module.Structs {
		packet := &module.Structs[index]
		if packet.Name != "Packet" {
			continue
		}
		if len(packet.Fields) != 2 || packet.Fields[0].Flexible || !packet.Fields[1].Flexible {
			t.Fatalf("Packet = %+v", packet)
		}
		if text := Format(module); !strings.Contains(text, " flexible ") || !strings.Contains(text, "raw-pointer.element") {
			t.Errorf("printed module lacks the flexible member or its address:\n%s", text)
		}
		packet.Overlapping = true
		if err := verifyStructDefinitions(module); err == nil || !strings.Contains(err.Error(), "not a valid C flexible-array member") {
			t.Errorf("a flexible member of a union verifies: %v", err)
		}
		return
	}
	t.Fatal("Packet has no definition")
}
