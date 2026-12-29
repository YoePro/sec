package sema

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// moduleNames holds one module-scope declaration of the name Item for each
// category that shares the module's declaration namespace.
var moduleNames = []struct{ kind, source string }{
	{"type", "type Item struct { X: int }\n"},
	{"enum", "enum Item { A, B }\n"},
	{"union", "type Item union { A(int) B }\n"},
	{"interface", "interface Item { fn Get() int }\n"},
	{"function", "fn Item() int { return 1 }\n"},
	{"constant", "let Item := 3\n"},
	{"variable", "let mut Item := 3\n"},
	{"named type", "type Item int\n"},
}

// Two declarations of one name in a module conflict, whatever their
// categories are and whichever comes first.
// Rules: rules/foundations/names_scopes_visibility.md — §§ 2-4.
func TestModuleNamesShareOneNamespace(t *testing.T) {
	var cases []conformanceCase
	for _, first := range moduleNames {
		for _, second := range moduleNames {
			source := first.source + second.source
			if first.kind == second.kind && first.kind == "function" {
				cases = append(cases, conformanceCase{"overloads", "fn Item() int { return 1 }\nfn Item(x: int) int { return x }\n", ""})
			}
			cases = append(cases, conformanceCase{first.kind + " and " + second.kind, source, "Item"})
		}
	}
	checkNameConflicts(t, cases)
}

// checkNameConflicts runs the cases and requires the message to say that two
// declarations of the name collide, not merely to mention the name.
func checkNameConflicts(t *testing.T, cases []conformanceCase) {
	t.Helper()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			result := parser.New(lexer.New("module main\n" + test.source)).Parse()
			if result.HasErrors {
				t.Fatal("the case does not parse")
			}
			var messages []string
			for _, err := range NewAnalyzer().Analyze(result.Program) {
				if strings.Contains(err.Message, test.want) && (strings.Contains(err.Message, "conflicts with") ||
					strings.Contains(err.Message, "duplicate") || strings.Contains(err.Message, "already declared")) {
					if test.want == "" {
						t.Fatal(err.Message)
					}
					return
				}
				messages = append(messages, err.Message)
			}
			if test.want != "" {
				t.Fatalf("no conflict reported: %v", messages)
			}
		})
	}
}

// ownerMembers holds one member named Item for each member category.
var ownerMembers = []struct{ kind, field, member string }{
	{"field", "Item: int", ""},
	{"property", "", "property Item: int { get { return 1 } }"},
	{"method", "", "fn Item() int { return self.n }"},
	{"static method", "", "static fn Item() int { return 1 }"},
	{"static constant", "", "static let Item := 3"},
	{"event", "", "event Item using store"},
	{"nested type", "", "type Item struct { x: int }"},
	{"nested enum", "", "enum Item { A, B }"},
	{"nested union", "", "type Item union { A(int) B }"},
}

// One name denotes one member of a type, across the type, its impl and its
// extensions.
// Rules: rules/foundations/names_scopes_visibility.md — § 5.
func TestMemberNamesShareOneNamespace(t *testing.T) {
	var cases []conformanceCase
	for _, first := range ownerMembers {
		for _, second := range ownerMembers {
			fields := strings.Trim(first.field+", "+second.field, ", ")
			source := "type Holder struct { n: int, store: EventStorage[int, 4], " + fields + " }\n"
			source = strings.Replace(source, ",  }", " }", 1)
			cases = append(cases,
				conformanceCase{first.kind + " and " + second.kind, source + "impl Holder {\n" + first.member + "\n" + second.member + "\n}\n", "Item"},
				conformanceCase{first.kind + " and " + second.kind + " in an extension", source + "impl Holder {\n" + first.member + "\n}\nimpl extends Holder {\n" + second.member + "\n}\n", "Item"})
		}
	}
	checkNameConflicts(t, cases)
}

// scopePrelude declares the module names that the shadowing cases hide.
const scopePrelude = `
type Packet struct { X: int }
enum Color { Red, Green }
interface Figure { fn Area() int }
type Cell union { Full(int) Bare }
fn helper() int { return 1 }
let limit := 9
`

// A declaration never hides a visible one, in any lexical scope.
// Rules: rules/foundations/names_scopes_visibility.md — §§ 7-8.
func TestShadowingConformance(t *testing.T) {
	cases := []conformanceCase{
		{"sibling scopes reuse a name", "fn G(on: bool) int { if on { let a := helper()\n return a } else { let a := 2\n return a } }\n", ""},
		{"loop after a scope reuses its name", "fn G() int { let mut n := 0\nfor i in 0..<3 { n += i }\nfor i in 0..<3 { n += i }\nreturn n }\n", ""},
		{"own initializer", fnBody("", "let v := v + 1\nreturn v"), "undefined variable v"},
		{"use before the declaration", fnBody("", "let a := b\nlet b := 1\nreturn a + b"), "undefined variable b"},
		{"block local hides a local", fnBody("on: bool", "let count := 1\nif on { let count := 2\n return count }\nreturn count"), "count"},
		{"block local hides a parameter", fnBody("on: bool, count: int", "if on { let count := 2\n return count }\nreturn count"), "count"},
		{"loop binding hides a parameter", fnBody("value: int, values: int[3]", "for value in values { helper() }\nreturn value"), "value"},
		{"loop binding hides a type", fnBody("values: int[3]", "for Packet in values { helper() }"), "Packet"},
		{"pattern binding hides a local", fnBody("c: Cell", "let n := 1\nmatch c { Cell.Full(n) => { return n } Cell.Bare => { return n } }"), "n"},
		{"pattern binding hides a function", fnBody("c: Cell", "match c { Cell.Full(helper) => { return helper } Cell.Bare => { return 0 } }"), "helper"},
		{"closure parameter hides a local", fnBody("", "let n := 1\nlet f := fn(n: int) int { return n }\nreturn f(n)"), "n"},
		{"closure parameter hides a function", fnBody("", "let f := fn(helper: int) int { return helper }\nreturn f(1)"), "helper"},
		{"closure local hides a parameter", fnBody("n: int", "let f := fn() int { let n := 2\n return n }\nreturn f() + n"), "n"},
		{"while body local hides a local", fnBody("", "let mut n := 1\nwhile n < 3 { let n := 2\n helper()\n return n }"), "n"},
		{"switch case local hides a local", fnBody("k: int", "let n := 1\nswitch k { case 1: let n := 2\n return n\n default: return n }"), "n"},
		{"unsafe block local hides a local", fnBody("", "let n := 1\nunsafe { let n := 2\n return n }"), "n"},
		{"defer local hides a local", fnBody("", "let mut n := 1\ndefer { let n := 2\n helper() }\nn = 2\nreturn n"), "n"},
		{"block expression local hides a local", fnBody("", "let n := 1\nlet m := { let n := 2\n n }\nreturn m + n"), "n"},
		{"err handler binding hides a local", "fn R() Result[int, IndexError] { return Ok(1) }\n" + fnBody("", "let e := 1\nlet x := try R() { Err(e) => 0 }\nreturn x + e"), "e"},
		{"local hides a type", fnBody("", "let Packet := 1\nreturn Packet"), "Packet"},
		{"local hides an enum", fnBody("", "let Color := 1\nreturn Color"), "Color"},
		{"local hides an interface", fnBody("", "let Figure := 1\nreturn Figure"), "Figure"},
		{"local hides a function", fnBody("", "let helper := 1\nreturn helper"), "helper"},
		{"local hides a module constant", fnBody("", "let limit := 1\nreturn limit"), "limit"},
		{"parameter hides a type", "fn G(Packet: int) int { return Packet }\n", "Packet"},
		{"parameter hides a module constant", "fn G(limit: int) int { return limit }\n", "limit"},
		{"parameter hides a function", "fn G(helper: int) int { return helper }\n", "helper"},
		{"generic parameter hides a type", "fn G[Packet](x: Packet) Packet { return x }\n", "Packet"},
		{"parameter hides a generic parameter", "fn G[T](T: int) int { return T }\n", "T"},
		{"local hides a generic parameter", "fn G[T](x: T) int { let T := 1\n return T }\n", "T"},
		{"setter value hides a function", "type W struct { n: int }\nimpl W { property P: int { get { return self.n } set helper { self.n = helper } } }\n", "helper"},
		{"setter local hides the value", "type W struct { n: int }\nimpl W { property P: int { get { return self.n } set v { let v := 1\n self.n = v } } }\n", "v"},
		{"local names have the name of a member", "type W struct { n: int }\nimpl W { fn M(values: int[3]) int { let n := self.n\nfor M in values { discard M }\nreturn n } }\n", ""},
		{"pattern binding has the name of a member", "type W struct { n: int }\nimpl W { fn M(c: Cell) int { match c { Cell.Full(n) => { return n + self.n } Cell.Bare => { return 0 } } } }\n", ""},
		{"method parameter hides a type", "type W struct { n: int }\nimpl W { fn M(Packet: int) int { return Packet + self.n } }\n", "Packet"},
		{"nested type hides a module type", "type W struct { n: int }\nimpl W { type Packet struct { Y: int } }\n", "Packet"},
		{"nested enum hides a module enum", "type W struct { n: int }\nimpl W { enum Color { Blue } }\n", "Color"},
		{"nested type hides a module function type", "type W struct { n: int }\nimpl W { enum Figure { Blue } }\n", "Figure"},
		{"nested type of a generic owner hides its parameter", "type W[T] struct { n: T }\nimpl W[T] { type T struct { Y: int } }\n", "T"},
		{"self is reserved", fnBody("", "let self := 1\nreturn self"), "self"},
	}
	checkConformance(t, scopePrelude, cases)
}
