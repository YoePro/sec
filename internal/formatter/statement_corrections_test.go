package formatter

import "testing"

// Statement-form corrections: a statement `++`/`--` becomes `+= 1`/`-= 1`
// (an ordinary token rewrite that --fix keeps), an embedded one is never
// rewritten, and a trailing foreign statement semicolon is removed while a
// semicolon-separated multi-statement line stays untouched.
// Rules: rules/tooling/formatter.md — § 27(15), § 27(16), § 27(20), § 27(21), § 26(10), § 26(15).
func TestStatementFormCorrections(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "27(15) statement increment and decrement",
			input: "fn F() int {\n    let mut i: int := 0\n    i++\n    i--\n    return i\n}\n",
			want:  "fn F() int {\n    let mut i: int := 0\n    i += 1\n    i -= 1\n    return i\n}\n"},
		{rule: "27(20) trailing statement semicolons",
			input: "fn F() int {\n    let x := 1;\n    A();\n    A(x) ; // done\n    return x;\n}\n",
			want:  "fn F() int {\n    let x := 1\n    A()\n    A(x) // done\n    return x\n}\n"},
		{rule: "27(20) 27(15) composed with the increment alias",
			input: "fn F() int {\n    let mut i: int := 0\n    i++;\n    return i\n}\n",
			want:  "fn F() int {\n    let mut i: int := 0\n    i += 1\n    return i\n}\n"},
	})
	// § 27(16) embedded increments and § 27(21) multi-statement lines are not
	// corrected; the file stays malformed and byte-identical.
	for _, input := range []string{
		"module main\n\nfn F() int {\n    let mut i: int := 0\n    let y := Next(i++)\n    return y\n}\n",
		"module main\n\nfn F() void {\n    A(); B()\n}\n",
		"module main\n\nfn F() void {\n    A(); B();\n}\n",
		"module main\n\nfn F() void {\n    ;\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); !got.Malformed || got.Text != input {
			t.Errorf("correction changed an unsupported statement form:\n%s", got.Text)
		}
	}
	// § 26(15): ordinary formatting never removes a semicolon.
	input := "module main\n\nfn F() void {\n    A();\n}\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("ordinary formatting removed a semicolon:\n%s", got.Text)
	}
}
