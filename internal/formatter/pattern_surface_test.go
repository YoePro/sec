package formatter

import "testing"

// Match patterns: compact payloads without interior padding, field patterns
// with the ordinary comma-list layout, multiline patterns that complete
// before their arm separator (and do not join `=>` alignment), the atomic
// wildcard, preserved ownership markers, and arms that are never dropped.
// Nested patterns and `let` struct destructuring (§ 20(1) `Ok(Some(value))`,
// § 20(7)–(8)) are not Sec 0.1.1 syntax; the parser rejects them.
// Rules: rules/tooling/formatter.md — § 20(1)–(6), § 20(9), § 20(10), § 20(12).
func TestPatternSurface(t *testing.T) {
	checkCanonicalCases(t, []canonicalCase{
		{rule: "20(1) 20(2) compact payload patterns", input: "fn F(value: Option[int]) int {\n    return match value {\n        Some( v ) => v\n        None => 0\n    }\n}\n", want: "fn F(value: Option[int]) int {\n    return match value {\n        Some(v) => v\n        None    => 0\n    }\n}\n"},
		{rule: "20(3) 20(4) half-broken field pattern joins", input: "fn F(message: Message) int {\n    return match message {\n        Message.Move { x: a,\n            y: b } => a\n        Message.Quit => 0\n    }\n}\n", want: "fn F(message: Message) int {\n    return match message {\n        Message.Move { x: a, y: b } => a\n        Message.Quit                => 0\n    }\n}\n"},
		{rule: "20(5) 20(6) multiline field pattern", input: "fn F(message: Message) int {\n    return match message {\n        Message.Move {\n            x: a,\n            y: b\n        } => a\n        Message.Quit => 0\n        Message.Text(_) => 1\n    }\n}\n", want: "fn F(message: Message) int {\n    return match message {\n        Message.Move {\n            x: a,\n            y: b,\n        } => a\n        Message.Quit    => 0\n        Message.Text(_) => 1\n    }\n}\n"},
		{rule: "20(9) wildcard", input: "fn F(value: Option[int]) int {\n    return match value {\n        Some( _ ) => 1\n        _ => 0\n    }\n}\n", want: "fn F(value: Option[int]) int {\n    return match value {\n        Some(_) => 1\n        _       => 0\n    }\n}\n"},
		{rule: "20(10) ownership markers in patterns", input: "fn F(value: Shape) int {\n    return match value {\n        Shape.Circle(ref mut   circle) => 1\n        Shape.Box(ref  box) => 2\n    }\n}\n", want: "fn F(value: Shape) int {\n    return match value {\n        Shape.Circle(ref mut circle) => 1\n        Shape.Box(ref box)           => 2\n    }\n}\n"},
		{rule: "20(12) an inactive arm is kept", input: "fn F(value: Option[int]) int {\n    return match value {\n        Some(v) => v\n        None => 0\n        _ => 2\n    }\n}\n", want: "fn F(value: Option[int]) int {\n    return match value {\n        Some(v) => v\n        None    => 0\n        _       => 2\n    }\n}\n"},
	})
}
