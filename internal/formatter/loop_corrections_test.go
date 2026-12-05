package formatter

import "testing"

// Foreign loop headers and expression `defer` become Sec forms when the Sec
// form is uniquely determined; valid Sec loops, C-style three-clause loops,
// Go range clauses and non-call deferred operations stay unchanged.
// Rules: rules/tooling/formatter.md — § 27(22), § 27(23), § 27(24), § 27(25), § 27(26), § 26(10), § 26(15).
func TestForeignLoopAndDeferCorrections(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "27(22) C-style infinite loop",
			input: "fn F() void {\n    for (;;) {\n        Poll()\n    }\n}\n",
			want:  "fn F() void {\n    for {\n        Poll()\n    }\n}\n"},
		{rule: "27(23) Rust-style infinite loop",
			input: "fn F() void {\n    loop {\n        Poll()\n    }\n}\n",
			want:  "fn F() void {\n    for {\n        Poll()\n    }\n}\n"},
		{rule: "27(24) Go-style condition loop",
			input: "fn F(running: bool, n: int) void {\n    for running {\n        Poll()\n    }\n    for Count(n) > 0 && running {\n        Poll()\n    }\n}\n",
			want:  "fn F(running: bool, n: int) void {\n    while running {\n        Poll()\n    }\n    while Count(n) > 0 && running {\n        Poll()\n    }\n}\n"},
		{rule: "27(24) 27(17) parenthesized condition loop",
			input: "fn F(running: bool) void {\n    for (running) {\n        Poll()\n    }\n}\n",
			want:  "fn F(running: bool) void {\n    while running {\n        Poll()\n    }\n}\n"},
		{rule: "27(26) expression defer",
			input: "fn F(file: File) void {\n    defer Close(file)\n    if true {\n        defer file.Flush(1, 2)\n    }\n}\n",
			want:  "fn F(file: File) void {\n    defer {\n        Close(file)\n    }\n    if true {\n        defer {\n            file.Flush(1, 2)\n        }\n    }\n}\n"},
		{rule: "27(26) 27(20) terminated expression defer",
			input: "fn F() void {\n    defer Close();\n}\n",
			want:  "fn F() void {\n    defer {\n        Close()\n    }\n}\n"},
		{rule: "valid Sec loops and block defer are unchanged",
			input: "fn F(values: Values, ready: bool) void {\n    for {\n        break\n    }\n    for item in values {\n        Use(item)\n    }\n    for index, item in values {\n        Use(index)\n    }\n    while ready {\n        Poll()\n    }\n    defer {\n        Close()\n    }\n}\n",
			want:  "fn F(values: Values, ready: bool) void {\n    for {\n        break\n    }\n    for item in values {\n        Use(item)\n    }\n    for index, item in values {\n        Use(index)\n    }\n    while ready {\n        Poll()\n    }\n    defer {\n        Close()\n    }\n}\n"},
	})
	// § 27(25) C-style three-clause loops, Go range and init clauses, a
	// deferred non-call, a deferred call with a trailing comment, and a
	// `loop` with a header are not translated.
	for _, input := range []string{
		"module main\n\nfn F() void {\n    for (let mut i := 0; i < 3; i += 1) {\n        Poll()\n    }\n}\n",
		"module main\n\nfn F() void {\n    for i := 0; i < 3; i += 1 {\n        Poll()\n    }\n}\n",
		"module main\n\nfn F(xs: Values) void {\n    for i, v := range xs {\n        Use(v)\n    }\n}\n",
		"module main\n\nfn F() void {\n    for x := Next(); x > 0 {\n        Poll()\n    }\n}\n",
		"module main\n\nfn F() void {\n    defer count\n}\n",
		"module main\n\nfn F() void {\n    defer Close() // last\n}\n",
		"module main\n\nfn F() void {\n    loop running {\n        Poll()\n    }\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); got.Text != input {
			t.Errorf("correction translated a loop or defer without a unique Sec form:\n%s", got.Text)
		}
	}
	input := "module main\n\nfn F() void {\n    loop {\n        Poll()\n    }\n    defer Close()\n}\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("ordinary formatting corrected a foreign loop or defer:\n%s", got.Text)
	}
}
