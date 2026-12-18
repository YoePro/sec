package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Except for the grammar's explicit layout choices, replacing whitespace by
// LF, CRLF or CR must preserve the parsed program, including optional suffixes
// and expressions whose first token can also begin a statement.
// Rules: rules/foundations/lexical_structure.md §§2–4;
// rules/foundations/grammar.md §§17,19,25,32,44,53,64,76,101–103;
// rules/errors/panic.md §17.
func TestGrammarLayoutWhitespaceContinuations(t *testing.T) {
	cases := map[string]string{
		"match initializer":                   `fn F() int { let x :=|match v { _ => 1 } return x }`,
		"regex argument":                      `type Email string regex|"abc"`,
		"scale head":                          `type Money decimal|scale 2`,
		"scale argument":                      `type Money decimal scale|2`,
		"reference base":                      `type Borrow|ref int`,
		"function base":                       `type Callback|fn(int) int`,
		"mutable function base":               `type Callback|mut fn(int) int`,
		"returned function type":              `fn F()|fn(int) int { return callback }`,
		"returned mutable function type":      `fn F()|mut fn(int) int { return callback }`,
		"generic function declaration":        `fn F|[T](value: T) T { return value }`,
		"generic type declaration":            `type Box|[T] struct { value: T }`,
		"generic interface declaration":       `interface Box|[T] { fn Read() T }`,
		"generic enum declaration":            `enum Status|[T] error { Bad }`,
		"unit annotation":                     `type Speed float64<|m/s>`,
		"unit closing annotation":             `type Speed float64<m/s|>`,
		"unit only type":                      `type Speed <|m/s>`,
		"unit conversion":                     `fn F() void { let speed := <|m/s>(1) }`,
		"field layout modifier":               `type Box struct { value: int|minAlign(8) }`,
		"panic message":                       `fn F() void { panic|"failed" }`,
		"return reference":                    `fn F() ref int { return|ref value }`,
		"return lambda":                       `fn F() fn() int { return|fn() int { return 1 } }`,
		"mutation alias":                      `fn F() void { value|++ }`,
		"unsafe block expression":             `fn F() void { let value := unsafe|{ return 1 } }`,
		"empty thread configuration":          `fn F() void { let worker := spawn thread {}|Work() }`,
		"unreachable identifier continuation": `fn F() void { unreachable|+ 1 }`,
	}
	for name, template := range cases {
		t.Run(name, func(t *testing.T) {
			var baseline string
			for _, whitespace := range []string{" ", "\n", "\r\n", "\r"} {
				source := "module main\n" + strings.ReplaceAll(template, "|", whitespace) + "\n"
				result := New(lexer.New(source)).Parse()
				if result.HasErrors || result.Fatal {
					t.Fatalf("separator %q: %+v", whitespace, result.Diagnostics)
				}
				shape := result.Program.String()
				if whitespace == " " {
					baseline = shape
				} else if shape != baseline {
					t.Fatalf("separator %q changed shape:\n%s\nwant:\n%s", whitespace, shape, baseline)
				}
			}
		})
	}
}

// A newline separator follows the complete preceding field, not the first
// line of a multiline argument or raw string. Declared fields and arrays still
// require commas; the special literal rule never leaks into those productions.
// Rules: rules/foundations/grammar.md §§19,21(2)–(3),71,72A;
// rules/compiler/parser_recovery.md §§20,37.
func TestGrammarLayoutSeparatorsFollowCompleteItems(t *testing.T) {
	for _, test := range []struct {
		source string
		valid  bool
	}{
		{"fn F() void { let v := Box { first: Call(\n 1) second: 2 } }", false},
		{"fn F() void { let v := Box { first: Call(\n 1)\n second: 2 } }", true},
		{"fn F() void { let v := Box { first: `a\nb` second: 2 } }", false},
		{"fn F() void { let v := Box { first: `a\nb`\n second: 2 } }", true},
		{"type Box struct { first: int\n second: int }", false},
		{"fn F() void { let v := [1\n 2] }", false},
		{"fn F() void { let v := {1\n 2} }", false},
		{"fn F(v: Point) int { return match v { Point { X: x\n Y: y } => 0 } }", false},
	} {
		result := New(lexer.New("module main\n" + test.source)).Parse()
		if result.HasErrors == test.valid {
			t.Fatalf("valid=%t source=%s diagnostics=%+v", test.valid, test.source, result.Diagnostics)
		}
	}
}

// Explicit generic calls require attachment. Whitespace-separated brackets
// remain an index expression whose value can itself be called.
// Rules: rules/foundations/grammar.md §76(2)–(3).
func TestGrammarLayoutGenericCallsRequireAttachment(t *testing.T) {
	for _, gap := range []string{"", " ", "\n", "\r\n"} {
		result := New(lexer.New("module main\nfn F() void { let x := source" + gap + "[Index]() }")).Parse()
		if result.HasErrors {
			t.Fatal(gap, result.Diagnostics)
		}
		fn := result.Program.Statements[1].(*ast.FunctionDeclaration)
		call := fn.Body.Statements[0].(*ast.LetStatement).Value.(*ast.CallExpression)
		if gap == "" {
			if len(call.GenericArguments) != 1 {
				t.Fatal("attached generic call lost", call)
			}
		} else {
			if len(call.GenericArguments) != 0 {
				t.Fatal("whitespace selected generic call", call)
			}
			if _, ok := call.Callee.(*ast.IndexExpression); !ok {
				t.Fatalf("callee=%T", call.Callee)
			}
		}
	}
}

// Layout exceptions remain grammatical distinctions, not incidental source
// coordinates spread across parse functions. In particular a bare unit ends
// at its declaration line and an open range never steals a next-line bound.
// Rules: rules/foundations/grammar.md §§17(3),25,46(3),61A(2),69.1,78(1),91(2).
func TestGrammarLayoutExplicitExceptions(t *testing.T) {
	for _, gap := range []string{" ", "\n", "\r\n", "\r"} {
		p := New(lexer.New("module main\nfn F() void { join" + gap + "worker }"))
		result := p.Parse()
		if result.HasErrors {
			t.Fatal(result.Diagnostics)
		}
		fn := result.Program.Statements[1].(*ast.FunctionDeclaration)
		_, join := fn.Body.Statements[0].(*ast.JoinStatement)
		if join != (gap == " ") {
			t.Fatalf("join at %q: %+v", gap, fn.Body.Statements)
		}

		result = New(lexer.New("module main\nfn F() void { unsafe" + gap + "Call() }")).Parse()
		if result.HasErrors != (gap != " ") {
			t.Fatalf("unsafe at %q: %+v", gap, result.Diagnostics)
		}

		result = New(lexer.New("module main\nunit Measure" + gap + "float64\n")).Parse()
		if result.HasErrors {
			t.Fatal(result.Diagnostics)
		}
		unit := result.Program.Statements[1].(*ast.UnitDeclStatement)
		want := "decimal"
		if gap == " " {
			want = "float64"
		}
		if unit.BaseType.Name != want {
			t.Fatalf("unit at %q: %+v", gap, unit)
		}

		result = New(lexer.New("module main\ntype Bounded int range 1.." + gap + "2\n")).Parse()
		if gap == " " && result.HasErrors {
			t.Fatal(result.Diagnostics)
		}
		decl := result.Program.Statements[1].(*ast.TypeDeclStatement)
		contract := decl.Contract.(*ast.RangeContract)
		if (contract.Max != nil) != (gap == " ") {
			t.Fatalf("range at %q: %+v", gap, contract)
		}
	}
	for _, source := range []string{
		"module main\nfn F() void { let quantity := 5<m> }",
		"module main\nfn F() void { let comparison := 5 < m }",
		"module main\nfn F() void { let comparison := 5<m\n> 2 }",
	} {
		result := New(lexer.New(source)).Parse()
		if result.HasErrors {
			t.Fatal(source, result.Diagnostics)
		}
		quantities := 0
		ast.Visit(result.Program, func(node any) bool {
			if _, ok := node.(*ast.QuantityLiteral); ok {
				quantities++
			}
			return true
		})
		want := 0
		if strings.Contains(source, "5<m>") {
			want = 1
		}
		if quantities != want {
			t.Fatalf("quantities=%d want=%d: %s", quantities, want, source)
		}
	}
}

// A later-line field name still wins over an identically spelled optional
// modifier when the following colon proves a new field. Across whitespace a
// real modifier remains part of its preceding field.
// Rules: rules/foundations/grammar.md §46(3); rules/declarations/registers.md §11.5.
func TestGrammarLayoutRegisterModifierDoesNotSwallowField(t *testing.T) {
	for _, suffix := range []string{"shadow", "noshadow"} {
		for _, field := range []bool{false, true} {
			tail := suffix
			if field {
				tail += ": bit"
			}
			result := New(lexer.New("type R register[8] { first: bit\n" + tail + "\n}")).Parse()
			if result.HasErrors {
				t.Fatal(tail, result.Diagnostics)
			}
			register := result.Program.Statements[0].(*ast.TypeDeclStatement).RegisterType
			if field {
				if len(register.Fields) != 2 || register.Fields[1].Name.Value != suffix || register.Fields[0].Shadow != "" {
					t.Fatal(register.Fields)
				}
			} else if len(register.Fields) != 1 || register.Fields[0].Shadow != suffix {
				t.Fatal(register.Fields)
			}
		}
	}
}
