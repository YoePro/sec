package formatter

import "testing"

// Foreign local `var`/`const` declarations become Sec bindings; a plain `let`
// is never made mutable, and declarations without a unique Sec form stay.
// Rules: rules/tooling/formatter.md — § 27(6), § 27(7), § 27(8), § 26(5)–(6), § 26(15).
func TestForeignBindingKeywordCorrections(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "27(6) foreign var",
			input: "fn F() int {\n    var count = 3\n    count = 4\n    return count\n}\n",
			want:  "fn F() int {\n    let mut count := 3\n    count = 4\n    return count\n}\n"},
		{rule: "27(6) 27(7) typed var and const with := and =",
			input: "fn F() int {\n    var total: int := 1\n    const limit: int = 2\n    return total + limit\n}\n",
			want:  "fn F() int {\n    let mut total: int := 1\n    let limit:     int := 2\n    return total + limit\n}\n"},
		{rule: "27(7) foreign const",
			input: "fn F() int {\n    const limit = Size(1, 2)\n    return limit\n}\n",
			want:  "fn F() int {\n    let limit := Size(1, 2)\n    return limit\n}\n"},
		{rule: "27(8) a plain let stays immutable",
			input: "fn F() int {\n    let value := 3\n    return value\n}\n",
			want:  "fn F() int {\n    let value := 3\n    return value\n}\n"},
	})
	// A module-level const, a var without initializer, Go-style type
	// placement without a colon (§ 27(3)) and a plain `let x = 3` are not
	// guessed into a binding (§ 27(8)).
	for _, input := range []string{
		"module main\n\nconst Limit = 4\n",
		"module main\n\nfn F() void {\n    var count\n}\n",
		"module main\n\nfn F() void {\n    var count int = 3\n}\n",
		"module main\n\nfn F() int {\n    let value = 3\n    value = 4\n    return value\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); got.Text != input {
			t.Errorf("binding keyword correction guessed a form:\n%s", got.Text)
		}
	}
	input := "module main\n\nfn F() int {\n    var count = 3\n    return count\n}\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("ordinary formatting corrected a foreign binding:\n%s", got.Text)
	}
}

// `::` between components of a qualified name rooted at a name the file
// declares or imports becomes `.`; `c::`, undeclared foreign roots and
// turbofish forms stay.
// Rules: rules/tooling/formatter.md — § 27(12), § 27(13), § 27(13a), § 27(14), § 26(15).
func TestForeignQualifiedNameCorrections(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "27(12) declared enum root",
			input: "enum Status {\n    Ready,\n}\n\nfn F() Status {\n    return Status::Ready\n}\n",
			want:  "enum Status {\n    Ready,\n}\n\nfn F() Status {\n    return Status.Ready\n}\n"},
		{rule: "27(12) imported module root and nested chain",
			input: "import \"std/os/env\"\n\nfn F() bool {\n    return env::Env::Has(\"HOME\")\n}\n",
			want:  "import \"std/os/env\"\n\nfn F() bool {\n    return env.Env.Has(\"HOME\")\n}\n"},
		{rule: "27(13a) c:: is canonical Sec",
			input: "fn F() int {\n    return c::abs(1)\n}\n",
			want:  "fn F() int {\n    return c::abs(1)\n}\n"},
	})
	// § 27(13)–(14), § 27(13a): an undeclared foreign root and a `c::` chain
	// are not rewritten, even when a later component is a declared name.
	for _, input := range []string{
		"module main\n\nfn F() void {\n    let v := std::vector::New()\n}\n",
		"module main\n\ntype Parser struct {\n    x: int,\n}\n\nfn F() void {\n    let t := c::Parser::Parse(input)\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); got.Text != input {
			t.Errorf("qualified-name correction rewrote a foreign root:\n%s", got.Text)
		}
	}
	input := "module main\n\nenum Status {\n    Ready,\n}\n\nfn F() Status {\n    return Status::Ready\n}\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("ordinary formatting corrected a qualified name:\n%s", got.Text)
	}
}

// The historical consuming parameter `name: <- Type` becomes `->name: Type`;
// a move-only parameter type never gains `->`; F#-style `<>` in a comparison
// becomes `!=`.
// Rules: rules/tooling/formatter.md — § 27(27), § 27(28), § 27(29), § 26(15).
func TestOwnershipAndOperatorCorrections(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "27(27) historical consuming parameter",
			input: "fn Fire(buffer: <- Buffer) void {\n}\n\nfn Pair(first: int, second:<- Buffer) void {\n}\n",
			want:  "fn Fire(->buffer: Buffer) void {\n}\n\nfn Pair(first: int, ->second: Buffer) void {\n}\n"},
		{rule: "27(28) a move-only type gains no ->",
			input: "fn Fire(buffer: Buffer) void {\n}\n",
			want:  "fn Fire(buffer: Buffer) void {\n}\n"},
		{rule: "27(29) foreign inequality",
			input: "fn F(a: int, b: int) bool {\n    return a <> b && (a + 1) <> -b\n}\n",
			want:  "fn F(a: int, b: int) bool {\n    return a != b && (a + 1) != -b\n}\n"},
	})
	// A `<-` move outside a parameter list and `<>` without spaces around it
	// (an empty generic argument list) are not corrected.
	for _, input := range []string{
		"module main\n\nfn F(buffer: Buffer) void {\n    let other: Buffer := <-buffer\n}\n",
		"module main\n\nfn F() bool {\n    return a<>b\n}\n",
		"module main\n\nfn F() void {\n    let v := Make<>()\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); got.Text != input {
			t.Errorf("ownership/operator correction changed a different form:\n%s", got.Text)
		}
	}
	input := "module main\n\nfn Fire(buffer: <- Buffer) void {\n}\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("ordinary formatting corrected a consuming parameter:\n%s", got.Text)
	}
}
