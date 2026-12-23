package sema

import "testing"

// TestSizeOfTypeFormOfEnumsAndUnions keeps `T.SizeOf` available on an enum or
// union type, where the member position otherwise names a case, while an
// unknown case is still rejected.
// Rules: rules/compiler/compiler_known_members.md — §§ 45, 46.2.
func TestSizeOfTypeFormOfEnumsAndUnions(t *testing.T) {
	const declarations = "module main\ntype Mode enum: uint16 {\n    Off = 0\n}\ntype Figure union {\n    Empty\n    Circle(float64)\n}\n"
	if errors := analyzeSourceRaw(t, declarations+"fn F() uint { return Mode.SizeOf + Figure.SizeOf }\n"); len(errors) != 0 {
		t.Fatalf("type-form SizeOf rejected: %v", errors)
	}
	for _, name := range []string{"Mode", "Figure"} {
		if errors := analyzeSourceRaw(t, declarations+"fn F() void { discard "+name+".Missing }\n"); len(errors) == 0 {
			t.Fatalf("%s.Missing was accepted", name)
		}
	}
}
