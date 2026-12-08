package formatter

import (
	"strings"
	"testing"
)

// Register declarations, software registers included (a register layout not
// bound to a hardware address, such as a file header, is Sec 0.1): they are
// structural blocks, keep their comma-free field separation, and their
// fields, reserved `_` fields included, are clients of the ordinary local
// alignment engine. Address attributes follow ordinary attribute formatting
// and keep their symbolic or numeric address.
// Rules: rules/tooling/formatter.md — § 22(1)–(6), § 9(8)–(10), § 12(5).
func TestRegisterSurface(t *testing.T) {
	checkCanonicalCases(t, []canonicalCase{
		{rule: "22(1) 22(3) 22(4) register block, reserved field aligned", input: "module m\n\ntype MotorProtocol register[8] {\nSpeed: bit[4]<rpm>\n  Enabled:bit\n_: bit[3]\n}\n", want: "module m\n\ntype MotorProtocol register[8] {\n    Speed:   bit[4]<rpm>\n    Enabled: bit\n    _:       bit[3]\n}\n"},
		{rule: "22(4a) trailing comment keeps the group and takes the comment column", input: "module m\n\ntype Status register[16] {\n    Ready: bit\n    ErrorCode: bit[4] // error code\n    _: bit[11]\n}\n", want: "module m\n\ntype Status register[16] {\n    Ready:     bit\n    ErrorCode: bit[4]  // error code\n    _:         bit[11]\n}\n"},
		{rule: "22(4a) blank line and standalone comment end the group", input: "module m\n\ntype Status register[16] {\n    On: bit\n    Ready: bit\n\n    Code: bit[4]\n    Mode: bit[2]\n    // reserved\n    _: bit[4]\n    Parity: bit[4]\n}\n", want: "module m\n\ntype Status register[16] {\n    On:    bit\n    Ready: bit\n\n    Code: bit[4]\n    Mode: bit[2]\n    // reserved\n    _:      bit[4]\n    Parity: bit[4]\n}\n"},
		{rule: "22(4a) software register: file header layout", input: "module m\n\ntype FileHeader register[32] {\n  Magic : bit[16]\n  Version: bit[8]\n  Flags:bit[8]\n}\n", want: "module m\n\ntype FileHeader register[32] {\n    Magic:   bit[16]\n    Version: bit[8]\n    Flags:   bit[8]\n}\n"},
		{rule: "22(4a) 9(10) the padding limit applies to register groups", input: "module m\n\ntype Status register[16] {\n    Ready: bit\n    ErrorCode: bit[4]\n    _: bit[11]\n}\n", want: "module m\n\ntype Status register[16] {\n  Ready: bit\n  ErrorCode: bit[4]\n  _: bit[11]\n}\n", options: Options{IndentationWidth: 2}},
		{rule: "22(5) 22(6) address attributes", input: "module m\n\ntype USBControl register[8] {\n    On: bit\n    _: bit[7]\n}\n\n@address( ports.USB3 )\nlet mut usbControl: USBControl\n\n@address(0x4000_1000)\nlet mut other: USBControl\n", want: "module m\n\ntype USBControl register[8] {\n    On: bit\n    _:  bit[7]\n}\n\n@address(ports.USB3)\nlet mut usbControl: USBControl\n\n@address(0x4000_1000)\nlet mut other: USBControl\n"},
	})
}

// Neither ordinary formatting nor Language Corrections invent commas between
// register fields, and no configuration replaces a symbolic address with a
// numeric one or the reverse.
// Rules: rules/tooling/formatter.md — § 22(2), § 22(6), § 26(5)–(6).
func TestRegisterFieldsGetNoCommasAndAddressesStay(t *testing.T) {
	input := "module m\n\ntype FileHeader register[32] {\n    Magic: bit[16]\n    Version: bit[8] // format\n    _: bit[8]\n}\n\n@address(ports.USB3)\nlet mut usb: FileHeader\n\n@address(0x4000_1000)\nlet mut raw: FileHeader\n"
	for _, options := range []Options{{}, {Fix: true}, {VerticalStyle: VerticalCompact, IndentationWidth: 2}, {IndentationWidth: 6, LineWidth: 40}} {
		result := Format(Source{Text: input}, options)
		if result.Malformed {
			t.Fatalf("options %+v: malformed", options)
		}
		body := result.Text[strings.Index(result.Text, "{"):strings.Index(result.Text, "}")]
		if strings.Contains(body, ",") {
			t.Errorf("options %+v: a comma was invented between register fields:\n%s", options, result.Text)
		}
		for _, address := range []string{"@address(ports.USB3)\n", "@address(0x4000_1000)\n"} {
			if !strings.Contains(result.Text, address) {
				t.Errorf("options %+v: address %q changed:\n%s", options, address, result.Text)
			}
		}
	}
}
