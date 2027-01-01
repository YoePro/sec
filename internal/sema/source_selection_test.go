package sema

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// analyzeSelected parses each file separately, as the compiler does, merges
// the statements and analyzes them under a source selection.
func analyzeSelected(t *testing.T, sources map[string]string, selection SourceSelection) (*Analyzer, []Error) {
	t.Helper()
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	program := &ast.Program{}
	for _, name := range names {
		p := parser.New(lexer.NewWithFile(sources[name], name))
		parsed := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatalf("%s: %v", name, p.Errors())
		}
		program.Statements = append(program.Statements, parsed.Statements...)
	}
	analyzer := NewAnalyzer()
	analyzer.SetSourceSelection(selection)
	return analyzer, analyzer.Analyze(program)
}

func linuxAmd64(parameters map[string]CompileTimeParameter) SourceSelection {
	return SourceSelection{Target: map[string]string{"os": "linux", "arch": "amd64"}, Parameters: parameters}
}

// #target, @target and @when select the active source
// of a plan: a non-matching file and non-matching declarations stay parsed
// but are absent from Sema, so their names do not resolve, while matching
// variants of one symbol coexist in the source.
// Rules: rules/foundations/attributes.md — §§ 13, 15–17, 21, 26–28.
func TestSourceSelectionActivatesMatchingSource(t *testing.T) {
	sources := map[string]string{
		"main.sec": `module main

@target(os: "linux")
fn Open() int {
    return 1
}

@target(os: "windows")
fn Open() int {
    return 2
}

@when(config.audit)
fn Audit() int {
    return 3
}

@when(!config.audit && config.level == 2)
fn Quiet() int {
    return 4
}

@target(device: "controller-a")
let Port: int := 5

fn main() int {
    return Open() + Linux() + Quiet()
}
`,
		"linux.sec":   "#target(os: \"linux\", arch: \"amd64\")\n\nmodule main\n\nfn Linux() int {\n    return 10\n}\n",
		"windows.sec": "#target(os: \"windows\")\n\nmodule main\n\nfn Windows() int {\n    return 20\n}\n",
	}
	parameters := map[string]CompileTimeParameter{"audit": {Kind: "bool", Bool: false}, "level": {Kind: "integer", Text: "2"}}
	analyzer, errors := analyzeSelected(t, sources, linuxAmd64(parameters))
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	excluded := []string{}
	for _, statement := range analyzer.ExcludedDeclarations() {
		if name, _, ok := selectionIdentity(statement); ok {
			excluded = append(excluded, name)
		}
	}
	sort.Strings(excluded)
	if strings.Join(excluded, ",") != "Audit,Open,Port,Windows" {
		t.Errorf("excluded = %v", excluded)
	}
	for _, statement := range analyzer.ActiveProgram().Statements {
		if function, ok := statement.(*ast.FunctionDeclaration); ok && function.Name.Value == "Windows" {
			t.Error("an excluded file reached the active program")
		}
	}
	// The windows plan sees the other variant; the use of Linux(), defined
	// only in the linux file, is a target-aware no-active-variant error
	// (attributes.md § 24).
	_, errors = analyzeSelected(t, sources, SourceSelection{Target: map[string]string{"os": "windows", "arch": "amd64"}, Parameters: parameters})
	if len(errors) != 1 || errors[0].ID != diagnostics.NoActiveVariant ||
		errors[0].Message != "`Linux` is unavailable for this compilation plan (os = windows, arch = amd64); available variants: os = \"linux\", arch = \"amd64\"" {
		t.Errorf("windows plan errors = %v", errors)
	}
}

// Variants active together are rejected instead of resolved by specificity,
// mutually exclusive variants must keep one public shape, and an @when
// condition must name a declared, correctly typed parameter.
// Rules: rules/foundations/attributes.md — §§ 22, 23, 27, 28.
func TestSourceSelectionVariantDiagnostics(t *testing.T) {
	source := `module main

@target(os: "linux")
fn Open() int {
    return 1
}

@target(os: "linux", arch: "amd64")
fn Open() int {
    return 2
}

@target(os: "linux")
fn Read(n: int) int {
    return n
}

@target(os: "windows")
fn Read(n: uint) int {
    return 0
}

@when(config.telemetry)
fn Send() void {
}

@when(config.name)
fn Named() void {
}
`
	parameters := map[string]CompileTimeParameter{"name": {Kind: "string", Text: "shop"}}
	_, errors := analyzeSelected(t, map[string]string{"main.sec": source}, linuxAmd64(parameters))
	want := []struct{ id, text string }{
		{diagnostics.UnknownConfigParameter, "unknown compile-time parameter config.telemetry"},
		{diagnostics.UnknownConfigParameter, "@when condition config.name is string, not bool"},
		{diagnostics.OverlappingTargetVariants, "multiple active target variants define `Open` for this compilation plan (os = linux, arch = amd64)"},
		{diagnostics.IncompatibleVariantShape, "target variant of `Read` has public shape fn[0](uint) int, but the variant at 14:4 has fn[0](int) int"},
	}
	if len(errors) != len(want) {
		t.Fatalf("errors = %v", errors)
	}
	for index, expected := range want {
		if errors[index].ID != expected.id || !strings.Contains(errors[index].Message, expected.text) {
			t.Errorf("error %d = %s %q, want %s %q", index, errors[index].ID, errors[index].Message, expected.id, expected.text)
		}
	}
}

// Source selection is plan-time evaluation: @when never calls user code and
// @target selectors are string literals, so selecting the active source
// graph cannot depend on that graph (no phase cycle), while range bounds,
// defaults and static initializers in the same program are semantic CTE
// positions. Every required position is classified.
// Rules: rules/compiler/compile_time_evaluation.md — §§ 4, 5, 8; rules/foundations/attributes.md — §§ 13, 28.
func TestPlanTimeSelectionNeverExecutesUserCode(t *testing.T) {
	source := `module main

fn Enabled() bool {
    return true
}

fn Limit() int {
    return 10
}

@when(Enabled())
fn Hook() void {
}

@target(os: "linux")
type Level int range 0..Limit() default Limit()

let Base: int := Limit()

fn main() int {
    static let local: int := Limit()
    return Base + local
}
`
	analyzer, errors := analyzeSelected(t, map[string]string{"main.sec": source}, linuxAmd64(nil))
	if len(errors) != 1 || errors[0].ID != diagnostics.AttributeArgumentNotCompileTime ||
		!strings.Contains(errors[0].Message, "argument of @when must be known while the compilation is planned; a function call needs run-time execution") {
		t.Fatalf("errors = %v", errors)
	}
	program := analyzer.ActiveProgram()
	contexts := map[string]string{}
	for root, context := range analyzer.compileTimeContexts {
		contexts[root.String()+" @"+context.Construct] = string(context.Class)
	}
	for key, class := range map[string]string{
		"Enabled() @@when condition":     string(PlanTimeRequiredContext),
		"\"linux\" @@target os selector": string(PlanTimeRequiredContext),
		"Limit() @range upper bound":     string(SemanticCompileTimeRequiredContext),
		"0 @range lower bound":           string(SemanticCompileTimeRequiredContext),
		"Limit() @explicit type default": string(SemanticCompileTimeRequiredContext),
		"Limit() @static initializer":    string(SemanticCompileTimeRequiredContext),
	} {
		if contexts[key] != class {
			t.Errorf("context %q = %q, want %q (all: %v)", key, contexts[key], class, contexts)
		}
	}
	if program == nil {
		t.Fatal("no active program")
	}
}

// Mutually exclusive variants promise callers the same declared effects:
// a guarantee present on one variant only changes the public shape, while
// the same guarantees in another order keep it (attributes.md § 23(2),
// "compatible declared effects"; § 76 attribute order is not semantic).
// Rules: rules/foundations/attributes.md — §§ 23(2), 23(5), 76.
func TestSourceSelectionVariantShapeIncludesDeclaredEffects(t *testing.T) {
	source := `module main

@target(os: "linux")
@noPanic
fn Tick() int {
    return 1
}

@target(os: "windows")
fn Tick() int {
    return 2
}

@target(os: "linux")
@noAlloc
@noPanic
fn Quiet() int {
    return 3
}

@target(os: "windows")
@noPanic
@noAlloc
fn Quiet() int {
    return 4
}

fn main() void {
    discard Tick()
    discard Quiet()
}
`
	_, errors := analyzeSelected(t, map[string]string{"main.sec": source}, linuxAmd64(nil))
	if len(errors) != 1 || errors[0].ID != diagnostics.IncompatibleVariantShape ||
		!strings.Contains(errors[0].Message, "target variant of `Tick` has public shape fn[0]() int, but the variant at 5:4 has fn[0]() int @noPanic") {
		t.Fatalf("errors = %v, want one S1235 for Tick only", errors)
	}
}

// A declaration group adds its condition to each member, nested groups and
// the file's #target included, without a scope: members are names of the
// module, variants of one name are judged by their whole condition, and a
// member says in full why it is excluded.
// Rules: rules/foundations/attributes.md — §§ 16.1, 21–24, 31; MD-163 T05, T07.
func TestSourceSelectionGroups(t *testing.T) {
	source := `#target(os: "linux", arch: "any")

module main

@target(arch: "amd64") {
    fn Width() int {
        return 64
    }

    @target(cpu: "one") {
        fn Cpu() int {
            return 1
        }
    }

    @when(config.audit)
    fn Audit() int {
        return 3
    }
}

@target(arch: "arm64") {
    fn Width() int {
        return 65
    }

    @target(cpu: "one")
    fn Cpu() int {
        return Missing()
    }
}

fn main() int {
    return Width() + Cpu()
}
`
	parameters := map[string]CompileTimeParameter{"audit": {Kind: "bool"}}
	plan := SourceSelection{Target: map[string]string{"os": "linux", "arch": "amd64", "cpu": "one"}, Parameters: parameters}
	analyzer, errors := analyzeSelected(t, map[string]string{"main.sec": source}, plan)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, statement := range analyzer.ActiveProgram().Statements {
		if _, group := statement.(*ast.TargetGroup); group {
			t.Error("a group marker reached the active program")
		}
	}
	excluded := []string{}
	for _, statement := range analyzer.ExcludedDeclarations() {
		name, _, _ := selectionIdentity(statement)
		excluded = append(excluded, name+": "+analyzer.variantCondition(statement))
	}
	want := []string{
		`Audit: os = "linux", arch = "amd64", when config.audit`,
		`Width: os = "linux", arch = "arm64"`,
		`Cpu: os = "linux", arch = "arm64", cpu = "one"`,
	}
	if !reflect.DeepEqual(excluded, want) {
		t.Errorf("excluded = %q, want %q", excluded, want)
	}
	warnings := analyzer.Warnings()
	if len(warnings) != 1 || warnings[0].ID != diagnostics.DeprecatedTargetSelector || warnings[0].Line != 1 {
		t.Errorf("warnings = %v", warnings)
	}

	plan.Target = map[string]string{"os": "linux", "arch": "amd64", "cpu": "two"}
	_, errors = analyzeSelected(t, map[string]string{"main.sec": source}, plan)
	if len(errors) != 1 || errors[0].ID != diagnostics.NoActiveVariant || !strings.Contains(errors[0].Message, `available variants: os = "linux", arch = "amd64", cpu = "one"; os = "linux", arch = "arm64", cpu = "one"`) {
		t.Errorf("other CPU: %v", errors)
	}

	// Two active members of different groups overlap; exclusive groups with
	// different public shapes do not form one API.
	for body, id := range map[string]string{
		"@target(os: \"linux\") {\n    fn F() int { return 1 }\n}\n\n@target(arch: \"amd64\") {\n    fn F() int { return 2 }\n}\n":     diagnostics.OverlappingTargetVariants,
		"@target(os: \"linux\") {\n    fn F() int { return 1 }\n}\n\n@target(os: \"windows\") {\n    fn F() bool { return true }\n}\n": diagnostics.IncompatibleVariantShape,
	} {
		_, errors := analyzeSelected(t, map[string]string{"main.sec": "module main\n\n" + body}, linuxAmd64(nil))
		if len(errors) != 1 || errors[0].ID != id {
			t.Errorf("%q: %v, want %s", body, errors, id)
		}
	}
}

// Loaders and the analysis take activity from one place, which reads the
// file, the groups and the statement alike. A file the loader leaves out
// still explains a missing declaration.
// Rules: rules/foundations/attributes.md — §§ 13, 24, 31, 79; MD-163 T07, T10.
func TestSourceSelectionActivityIsShared(t *testing.T) {
	parse := func(source, name string) *ast.Program {
		return parser.New(lexer.NewWithFile(source, name)).Parse().Program
	}
	selection := linuxAmd64(map[string]CompileTimeParameter{"audit": {Kind: "bool"}})
	program := parse("module main\n\nimport \"a\"\n\n@target(os: \"windows\") {\n    import \"b\"\n}\n\n@when(config.audit)\nimport \"c\"\n\n@target(arch: \"any\")\nimport \"d\"\n", "main.sec")
	active, imports := selection.Active(program), []string{}
	for _, statement := range program.Statements {
		if imported, ok := statement.(*ast.ImportStatement); ok && active(statement) {
			imports = append(imports, imported.Path)
		}
	}
	if !reflect.DeepEqual(imports, []string{"a", "d"}) {
		t.Errorf("active imports = %v", imports)
	}
	windows := parse("#target(os: \"windows\")\nmodule main\n\nfn Native() int { return 1 }\n", "windows.sec")
	if selection.FileActive(windows) || !selection.FileActive(program) {
		t.Error("file activity")
	}
	main := parse("module main\n\nfn main() int { return Native() }\n", "main.sec")
	main.ExcludedSources = windows.Statements
	analyzer := NewAnalyzer()
	analyzer.SetSourceSelection(selection)
	errors := analyzer.Analyze(main)
	if len(errors) != 1 || errors[0].ID != diagnostics.NoActiveVariant || !strings.Contains(errors[0].Message, `os = "windows"`) {
		t.Errorf("errors = %v", errors)
	}
}
