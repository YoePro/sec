package formatter

import "testing"

// Call argument lists use the list layout of parameter lists: a call that
// fits stays single-line, a deliberate or half-packed multiline call becomes
// one argument per line with a trailing comma and `)` on its own line, and a
// call that ends a too-wide line breaks when that resolves the width. A call
// inside an infix expression is never split for width, and a lambda argument
// keeps its layout.
// Rules: rules/tooling/formatter.md — § 3(7), § 10(2), § 10(4), § 10(10), § 11(2)–(3), § 17(1)–(5).
func TestCallArgumentLayout(t *testing.T) {
	for _, c := range []struct {
		name, input, want string
		width             uint64
	}{
		{"width break", "fn F() void {\n    Configure(firstArgumentName, secondArgumentName, thirdArgumentName, fourthArgumentName, fifth)\n}\n", "fn F() void {\n    Configure(\n        firstArgumentName,\n        secondArgumentName,\n        thirdArgumentName,\n        fourthArgumentName,\n        fifth,\n    )\n}\n", 80},
		{"half-broken hugging call fits", "fn F() void {\n    Configure(first,\n        second, third)\n}\n", "fn F() void {\n    Configure(first, second, third)\n}\n", 0},
		{"half-packed", "fn F() void {\n    Configure(\n        first, second,\n        third,\n    )\n}\n", "fn F() void {\n    Configure(\n        first,\n        second,\n        third,\n    )\n}\n", 0},
		{"closing delimiter", "fn F() void {\n    Call(\n        a,\n        b)\n}\n", "fn F() void {\n    Call(\n        a,\n        b,\n    )\n}\n", 0},
		{"inner call fits", "fn F() void {\n    return Err(PercentError.Allocation(CollectionError.AllocationFailedWithAVeryLongName), more)\n}\n", "fn F() void {\n    return Err(\n        PercentError.Allocation(CollectionError.AllocationFailedWithAVeryLongName),\n        more,\n    )\n}\n", 90},
		{"infix not split", "fn F(a: int, b: int) int {\n    return uint64(a) * 3600000000000 + uint64(b) * 60000000000 + uint64(a) * 1000000000 + uint64(b)\n}\n", "fn F(a: int, b: int) int {\n    return uint64(a) * 3600000000000 + uint64(b) * 60000000000 + uint64(a) * 1000000000 + uint64(b)\n}\n", 80},
		{"lambda argument", "fn F() void {\n    Run(fn() void {\n        A()\n    })\n}\n", "fn F() void {\n    Run(fn() void {\n        A()\n    })\n}\n", 0},
	} {
		options := Options{LineWidth: c.width}
		got := Format(Source{Text: c.input}, options)
		if got.Malformed || got.Text != c.want {
			t.Errorf("%s (malformed=%v):\n%s\nwant:\n%s", c.name, got.Malformed, got.Text, c.want)
			continue
		}
		if again := Format(Source{Text: got.Text}, options).Text; again != got.Text {
			t.Errorf("%s is not idempotent:\n%s", c.name, again)
		}
	}
}

// Opening body braces join their header, `else` joins the closing brace, and
// line comments lose trailing whitespace.
// Rules: rules/tooling/formatter.md — § 6(8), § 8(1), § 8(3).
func TestBraceLinesAndCommentWhitespace(t *testing.T) {
	for _, c := range []struct{ name, input, want string }{
		{"struct", "type P struct\n{\n    x: int,\n}\n", "type P struct {\n    x: int,\n}\n"},
		{"impl", "type P struct {\n    x: int,\n}\n\nimpl P\n{\n    fn F() void {\n    }\n}\n", "type P struct {\n    x: int,\n}\n\nimpl P {\n    fn F() void {\n    }\n}\n"},
		{"function after multiline header", "fn F(\n    a: int,\n    b: int,\n) void\n{\n    A()\n}\n", "fn F(\n    a: int,\n    b: int,\n) void {\n    A()\n}\n"},
		{"while", "fn F(c: bool) void {\n    while c\n    {\n        A()\n    }\n}\n", "fn F(c: bool) void {\n    while c {\n        A()\n    }\n}\n"},
		{"match", "fn F(v: Option[int]) void {\n    match v\n    {\n        Some(x) => A(x)\n        None => B()\n    }\n}\n", "fn F(v: Option[int]) void {\n    match v {\n        Some(x) => A(x)\n        None    => B()\n    }\n}\n"},
		{"else", "fn F(c: bool, d: bool) void {\n    if c {\n        A()\n    }\n    else if d {\n        B()\n    }\n    else\n    {\n        C()\n    }\n}\n", "fn F(c: bool, d: bool) void {\n    if c {\n        A()\n    } else if d {\n        B()\n    } else {\n        C()\n    }\n}\n"},
		{"brace after comment stays", "fn F() void // note\n{\n    A()\n}\n", "fn F() void // note\n{\n    A()\n}\n"},
		{"comment whitespace", "fn F() void {\n    // note   \n    Use() // tail  \n    //   \n}\n", "fn F() void {\n    // note\n    Use() // tail\n    //\n}\n"},
	} {
		got := Format(Source{Text: c.input}, Options{})
		if got.Malformed || got.Text != c.want {
			t.Errorf("%s (malformed=%v):\n%s\nwant:\n%s", c.name, got.Malformed, got.Text, c.want)
			continue
		}
		if again := Format(Source{Text: got.Text}, Options{}).Text; again != got.Text {
			t.Errorf("%s is not idempotent:\n%s", c.name, again)
		}
	}
}
