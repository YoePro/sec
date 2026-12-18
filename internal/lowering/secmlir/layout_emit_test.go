package secmlir

import "testing"

// The #sec.layout ref joins an existing attribute dictionary or opens one
// before the type signature, never splitting a quoted property or the
// properties dictionary.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 2.
func TestWithOperationAttribute(t *testing.T) {
	const attribute = `sec.layout = #sec.layout<id = 1, plan = "P0">`
	for _, test := range []struct{ in, want string }{
		{`    %v1 = "sec.x"(%v0) <{text = "a : b"}> : (i1) -> i1 loc("f":1:1)` + "\n",
			`    %v1 = "sec.x"(%v0) <{text = "a : b"}> {` + attribute + `} : (i1) -> i1 loc("f":1:1)` + "\n"},
		{`    %v1 = "sec.x"(%v0) {sec.match_id = 1 : i32} : (i1) -> i1` + "\n",
			`    %v1 = "sec.x"(%v0) {sec.match_id = 1 : i32, ` + attribute + `} : (i1) -> i1` + "\n"},
		{`    %v1 = "sec.x"(%v0) : (!sec.t<"x -> y">) -> i1` + "\n",
			`    %v1 = "sec.x"(%v0) {` + attribute + `} : (!sec.t<"x -> y">) -> i1` + "\n"},
	} {
		got, ok := withOperationAttribute(test.in, attribute)
		if !ok || got != test.want {
			t.Fatalf("withOperationAttribute(%q) = %q, %v; want %q", test.in, got, ok, test.want)
		}
	}
	if _, ok := withOperationAttribute("    %v1 = \"sec.x\"() ({\n    }) : () -> i1\n", attribute); ok {
		t.Fatal("a multi-line operation was annotated")
	}
}
