package parser

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// parseTargets parses source and returns its program and joined diagnostics.
func parseTargets(t *testing.T, source string) (*ast.Program, string) {
	t.Helper()
	p := New(lexer.NewWithFile(source, "main.sec"))
	program := p.ParseProgram()
	return program, strings.Join(p.Errors(), "\n")
}

// #target selects the file, and @target and @when attach to the next
// top-level statement of any kind, imports and impl blocks included, also on
// the first line of the file.
// Rules: rules/foundations/attributes.md — §§ 15, 16, 17, 26; MD-163 T01–T03.
func TestTargetForms(t *testing.T) {
	program, errors := parseTargets(t, "// leading comment\n#target(os: \"linux\", device: \"controller-a\")\n\nmodule main\n\n@target(os: \"linux\")\nimport \"fmt\"\n\ntype A struct {\n    v: int,\n}\n\n@when(config.audit)\nimpl A {\n    fn Get() int {\n        return self.v\n    }\n}\n")
	if errors != "" {
		t.Fatal(errors)
	}
	directives := program.FileTargetDirectives()
	if len(directives) != 1 || directives[0].Former || directives[0].OS != "linux" || len(directives[0].Selectors) != 2 || directives[0].Selectors[1].Name != "device" || directives[0].Selectors[1].Value != "controller-a" {
		t.Fatalf("file target = %+v", directives)
	}
	attached := map[string]string{}
	for _, statement := range program.Statements {
		for _, attribute := range ast.StatementAttributes(statement) {
			attached[fmt.Sprintf("%T", statement)] += attribute.Name.Value
		}
	}
	if len(attached) != 2 || attached["*ast.ImportStatement"] != "target" || attached["*ast.ImplStatement"] != "when" {
		t.Errorf("statement attributes = %v", attached)
	}

	// The first line is no file scope for @target, with or without a comment.
	program, errors = parseTargets(t, "// c\n@target(os: \"linux\")\n@noAlloc\nfn Run() void {\n}\n\nfn Other() void {\n}\n")
	if errors != "" || len(program.FileTargetDirectives()) != 0 {
		t.Fatalf("leading @target: %s, file targets %v", errors, program.FileTargetDirectives())
	}
	if run, other := program.Statements[0], program.Statements[1]; len(ast.StatementAttributes(run)) != 2 || len(ast.StatementAttributes(other)) != 0 {
		t.Fatalf("leading @target attached to %v and %v", ast.StatementAttributes(run), ast.StatementAttributes(other))
	}
}

// Both forms share one selector list and its checks; a misplaced, repeated or
// empty selection and a module declaration under @target are errors.
// Rules: rules/foundations/attributes.md — §§ 15(5), 16(4), 17(7), 17(8), 20(3), 74; MD-163 T01–T04.
func TestTargetFormRejections(t *testing.T) {
	for source, want := range map[string]string{
		"#target(cpu: \"cortex-m4\")\nmodule main\n":                                                        "",
		"#target(os: \"linux\", arch: \"any\",)\nmodule main\n\n@target(arch: \"arm64\")\nfn F() void {}\n": "",
		"#target(arch: \"arm64\")\nmodule main\n\n@target(arch: \"any\")\nfn F() void {}\n":                 "",
		"#target(os: \"darwin\")\nmodule main\n\n@target(os: \"macos\")\nfn F() void {}\n":                  "",
		"#target()\nmodule main\n":                                                                       "#target requires at least one selector",
		"module main\n@target()\nfn F() void {}\n":                                                       "@target requires at least one selector",
		"#target(os: \"linux\", os: \"linux\")\nmodule main\n":                                           "duplicate argument os in #target",
		"#target(vendor: \"x\")\nmodule main\n":                                                          "#target has no argument named vendor",
		"#target(\"linux\")\nmodule main\n":                                                              "#target takes only named arguments",
		"#target(os: 1)\nmodule main\n":                                                                  "#target selector values must be string literals",
		"module main\n#target(os: \"linux\")\n":                                                          "#target directive must appear before any code",
		"#target(os: \"linux\")\n#target(os: \"linux\")\nmodule main\n":                                  "#target directive must appear before any code",
		"@target(os: \"linux\")\n#target(os: \"linux\")\nmodule main\n":                                  "does not attach to the file directive #target",
		"@target(os: \"linux\")\nmodule main\n":                                                          "write #target to select the whole file",
		"fn F() void {}\n@target(os: \"linux\")\nmodule main\n":                                          "does not attach to a module declaration",
		"#target(os: \"linux\")\nmodule main\n\n@target(os: \"windows\")\nfn F() void {}\n":              "contradicts the file's #target",
		"module main\n\n@target(os: \"linux\") {\n    @target(os: \"windows\")\n    fn F() void {}\n}\n": "contradicts the enclosing group's @target",
	} {
		_, errors := parseTargets(t, source)
		if want == "" && errors != "" || want != "" && (!strings.Contains(errors, want) || strings.Contains(errors, "\n")) {
			t.Errorf("%q: errors %q, want %q", source, errors, want)
		}
	}
}

// A group marks the statements between its braces, nested groups included,
// and leaves them ordinary statements of the file with their own attributes
// and documentation.
// Rules: rules/foundations/attributes.md — § 16.1; MD-163 T05, T06.
func TestTargetGroup(t *testing.T) {
	source := `module main

// before
@target(os: "linux") {
    /** Opens it. */
    @noAlloc
    fn Open() void {
    }

    @target(arch: "amd64") {
        type Handle struct {
            value: int,
        }

        impl Handle {
            fn Get() int {
                return self.value
            }
        }
        // last in the inner group
    }

    interface Closer {
        fn Close() void
    }

    import "fmt"
}

fn After() void {
}
`
	program, errors := parseTargets(t, source)
	if errors != "" {
		t.Fatal(errors)
	}
	members := map[string]int{}
	for _, statement := range program.Statements {
		name, token := "", lexer.Token{}
		switch statement := statement.(type) {
		case *ast.FunctionDeclaration:
			name, token = statement.Name.Value, statement.Token
		case *ast.TypeDeclStatement:
			name, token = statement.Name.Value, statement.Token
		case *ast.ImplStatement:
			name, token = "impl", statement.Token
		case *ast.InterfaceDeclaration:
			name, token = statement.Name.Value, statement.Token
		case *ast.ImportStatement:
			name, token = "import", statement.Token
		default:
			continue
		}
		members[name] = 0
		for _, other := range program.Statements {
			if group, ok := other.(*ast.TargetGroup); ok && group.Contains(token) {
				members[name]++
			}
		}
	}
	want := map[string]int{"Open": 1, "Handle": 2, "impl": 2, "Closer": 1, "import": 1, "After": 0}
	if !reflect.DeepEqual(members, want) {
		t.Errorf("group membership = %v, want %v", members, want)
	}
	if len(program.Documentation) != 1 {
		t.Errorf("documentation = %v", program.Documentation)
	}

	for source, want := range map[string]string{
		"@target(os: \"linux\") {\n    module main\n}\n":                           "module declaration cannot appear inside a declaration group",
		"module main\n@target(os: \"linux\") {\n    #target(os: \"linux\")\n}\n":   "#target directive must appear before any code",
		"module main\n@noAlloc\n@target(os: \"linux\") {\n    fn F() void {}\n}\n": "@noAlloc cannot annotate a declaration group",
		"module main\n@target(os: \"linux\") {\n    fn F() void {}\n":              "declaration group is missing '}'",
		"module main\nfn F() void {\n    @target(os: \"linux\") {\n    }\n}\n":     "unexpected token",
		"module main\n@when(true) {\n    fn F() void {}\n}\n":                      "",
	} {
		_, errors := parseTargets(t, source)
		if errors == "" || !strings.Contains(errors, want) {
			t.Errorf("%q: errors %q, want %q", source, errors, want)
		}
	}

	// An error in one member leaves the other members and the file intact.
	program, errors = parseTargets(t, "module main\n\n@target(os: \"linux\") {\n    fn A( void {\n    }\n\n    fn B() void {\n    }\n}\n\nfn C() void {\n}\n")
	names := []string{}
	for _, statement := range program.Statements {
		if function, ok := statement.(*ast.FunctionDeclaration); ok {
			names = append(names, function.Name.Value)
		}
	}
	if errors == "" || !slices.Contains(names, "B") || !slices.Contains(names, "C") {
		t.Errorf("recovery kept %v: %s", names, errors)
	}
}
