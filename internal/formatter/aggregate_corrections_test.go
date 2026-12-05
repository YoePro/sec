package formatter

import "testing"

// Foreign aggregate declaration keywords (`struct`, planned Sec 0.2 syntax,
// and standalone `union`) become Sec type declarations when the header is
// uniquely determined; a standalone `enum` is valid Sec (grammar.md § 22); decorated headers and constructs whose
// Sec meaning is not unique stay unchanged.
// Rules: rules/tooling/formatter.md — § 27(30), § 27(31), § 27(32), § 26(10), § 26(15).
func TestForeignAggregateCorrections(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "27(30) foreign struct keyword",
			input: "struct Point {\n    x: int,\n    y: int,\n}\n",
			want:  "type Point struct {\n    x: int,\n    y: int,\n}\n"},
		{rule: "27(31) foreign union keyword; a standalone enum is valid Sec",
			input: "enum Color {\n    Red\n    Green\n}\n\nunion Shape {\n    Empty,\n    Value(int),\n}\n",
			want:  "enum Color {\n    Red\n    Green\n}\n\ntype Shape union {\n    Empty,\n    Value(int),\n}\n"},
		{rule: "27(30) 27(20) a C-style terminated struct",
			input: "struct Point {\n    x: int,\n};\n",
			want:  "type Point struct {\n    x: int,\n}\n"},
	})
	// A generic header, a missing body on the header line, and § 27(32)
	// foreign constructs (null/nil/nullptr, foreign new, Rust `?`, foreign
	// exception handling, C pointer syntax) are not translated.
	for _, input := range []string{
		"module main\n\nstruct Box<T> {\n    value: T,\n}\n",
		"module main\n\nstruct Point\n{\n    x: int,\n}\n",
		"module main\n\nfn F() void {\n    let p := null\n    let q := nil\n}\n",
		"module main\n\nfn F() void {\n    let p := new Point()\n}\n",
		"module main\n\nfn F() int {\n    let v := Read()?\n    return v\n}\n",
		"module main\n\nfn F() void {\n    try {\n        A()\n    } catch (e) {\n        B()\n    }\n}\n",
		"module main\n\nfn F(p: int*) void {\n    let q := &p\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); got.Text != input {
			t.Errorf("correction translated a form without a unique Sec meaning:\n%s", got.Text)
		}
	}
	input := "module main\n\nstruct Point {\n    x: int,\n}\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("ordinary formatting corrected a foreign aggregate:\n%s", got.Text)
	}
}
