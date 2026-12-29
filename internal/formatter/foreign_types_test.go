package formatter

import "testing"

// Rules: rules/tooling/formatter.md — §§ 3, 6; rules/platform/ffi.md — §§ 15, 17, 19, 20, 22.
func TestFormatForeignStructs(t *testing.T) {
	source := "module main\n\n// A point.\nextern   \"C\"   type   Point   struct pack( 1 ) {\n  x : c::int,\n  y: c::int\n}\nextern  \"C\" type  Session   struct\nextern \"C\" fn Open() RawPtr[Session]\nextern  \"C\"   type  Color   enum {\n  Red=1,\n  Green   = 2,\n}\nextern \"C\" type Flags struct{\n  mode : c::uint   bit [ 3 ],\n  _:c::uint bit[ 1+1 ],\n rest:c::flex [ byte ]\n}\nextern \"C\"  type Value   union{\n whole:c::int,\n  part : c::short\n}\n"
	want := "module main\n\n// A point.\nextern \"C\" type Point struct pack(1) {\n    x: c::int,\n    y: c::int,\n}\n\nextern \"C\" type Session struct\nextern \"C\" fn Open() RawPtr[Session]\n\nextern \"C\" type Color enum {\n    Red   = 1,\n    Green = 2,\n}\n\nextern \"C\" type Flags struct {\n    mode: c::uint bit[3],\n    _:    c::uint bit[1 + 1],\n    rest: c::flex[byte],\n}\n\nextern \"C\" type Value union {\n    whole: c::int,\n    part:  c::short,\n}\n"
	result := Format(Source{Text: source}, Options{})
	if result.Text != want {
		t.Fatalf("formatted:\n%s\nwant:\n%s", result.Text, want)
	}
	if again := Format(Source{Text: result.Text}, Options{}).Text; again != result.Text {
		t.Fatalf("second pass changed:\n%s", again)
	}
}
