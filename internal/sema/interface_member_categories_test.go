package sema

import "testing"

// An interface body holds method, property and event requirements only: no
// declaration rulebook permits another declaration category inside it, so each
// one is rejected at the member.
// Rules: rules/foundations/grammar.md — § 27 InterfaceMember;
// rules/declarations/interfaces.md — §§ 3, 10.
func TestInterfaceMemberCategories(t *testing.T) {
	const rejected = "interface block may only contain method, property and event requirements"
	body := func(member string) string {
		return "interface Shape2 {\n    " + member + "\n    fn Area() int\n}\n"
	}
	checkConformance(t, "", []conformanceCase{
		{"method", body("fn Sides() int"), ""},
		{"mutable method", body("mut fn Grow() void"), ""},
		{"consuming method", body("-> fn Close() void"), "interface methods cannot consume the complete receiver"},
		{"static method", body("static fn Make() Self"), ""},
		{"property", body("property Name: string { get }"), ""},
		{"struct", body("type Point struct { x: int }"), rejected},
		{"alias", body("type Count int"), rejected},
		{"union", body("type Kind union { A, B }"), rejected},
		{"enum", body("enum Kind { A, B }"), rejected},
		{"error enum", body("type Failure enum error { Bad }"), rejected},
		{"interface", body("interface Inner {\n        fn X() int\n    }"), rejected},
		{"register", body("register R uint8 {\n        a: 0\n    }"), rejected},
		{"unit", body("unit metre physical"), rejected},
		{"binding", body("let x: int := 1"), rejected},
		{"static binding", body("static let x: int := 1"), "static inside interface must modify fn or property"},
		{"stored field", body("x: int"), "interfaces cannot require stored field"},
		{"impl", body("impl Other {\n    }"), rejected},
		{"init", body("init(x: int) { }"), rejected},
		{"free", body("free { }"), rejected},
	})
}
