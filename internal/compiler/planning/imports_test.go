package planning

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

// writeProject creates files below a new project root.
// Rules: rules/projects/projects.md — § 4.
func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

var linux = platformtarget.Target{OS: "linux", Arch: "amd64"}

const importProject = "[project]\nname = \"demo\"\n"

// loadImports loads the imports of app/app.sec, with texts replacing files.
// Rules: rules/projects/modules.md — §§ 8–14.
func loadImports(root string, texts map[string]string, configure func(*Imports)) (*ast.Program, []sema.Error) {
	entry := filepath.Join(root, "app", "app.sec")
	read := func(path string) ([]byte, error) {
		if text, ok := texts[path]; ok {
			return []byte(text), nil
		}
		return os.ReadFile(path)
	}
	parse := func(path string) (*ast.Program, bool) {
		text, err := read(path)
		return parser.New(lexer.NewWithFile(string(text), path)).Parse().Program, err == nil
	}
	imports := Imports{Target: linux, Sources: []string{entry}, Read: read, Parse: parse,
		Layout: func(*ast.Program, []string) []sema.Error { return nil },
		Mode:   func(string) sema.CompilationMode { return sema.CompilationProduction }}
	configure(&imports)
	program, _ := parse(entry)
	return program, imports.Load(program)
}

// functions are the names of a program's functions, sorted.
// Rules: rules/projects/modules.md — § 12.
func functions(program *ast.Program) string {
	var names []string
	for _, statement := range program.Statements {
		if function, ok := statement.(*ast.FunctionDeclaration); ok {
			names = append(names, function.Name.Value)
		}
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

// A command and an editor load the same module graph: nested imports, only the
// target's files and never a test file. Unsaved text and unsaved files of a
// module replace and add to what is on disk.
// Rules: rules/projects/modules.md — §§ 3, 8–12; rules/platform/platform_model.md — § 22;
// rules/tooling/testing.md — § 25; rules/tooling/lsp.md — "Snapshots".
func TestImportsLoadOneModuleGraph(t *testing.T) {
	root := writeProject(t, map[string]string{
		".sec/sec.toml":           importProject,
		"app/app.sec":             "module app\n\nimport \"orders\"\n\nfn Main() int { return orders.Total() }\n",
		"orders/orders.sec":       "module orders\n\nimport \"rates\"\n\nfn Total() int { return rates.Rate() }\n",
		"orders/orders_test.sec":  "module orders\n\nfn Helper() int { return 1 }\n",
		"orders/windows_only.sec": "#target(os: \"windows\")\nmodule orders\n\nfn Total() int { return 2 }\n",
		"rates/rates.sec":         "module rates\n\nfn Rate() int { return 3 }\n",
	})
	command, issues := loadImports(root, nil, func(imports *Imports) { imports.StopAtFirst = true })
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	if got := functions(command); got != "Main orders.Total rates.Rate" {
		t.Errorf("command functions = %s", got)
	}
	document := func(imports *Imports) { imports.Document = imports.Sources[0] }
	editor, issues := loadImports(root, nil, document)
	if len(issues) != 0 || functions(editor) != functions(command) {
		t.Errorf("editor functions = %s, %v", functions(editor), issues)
	}
	added := filepath.Join(root, "orders", "added.sec")
	editor, issues = loadImports(root, map[string]string{
		filepath.Join(root, "rates", "rates.sec"): "module rates\n\nfn Rate() int { return 3 }\nfn Newer() int { return 4 }\n",
		added: "module orders\n\nfn Added() int { return 5 }\n",
	}, func(imports *Imports) {
		document(imports)
		imports.Unsaved = func(files []string) []string {
			if filepath.Dir(files[0]) == filepath.Dir(added) {
				return []string{added}
			}
			return nil
		}
	})
	if got := functions(editor); len(issues) != 0 || got != "Main orders.Added orders.Total rates.Newer rates.Rate" {
		t.Errorf("unsaved functions = %s, %v", got, issues)
	}
}

// A command stops at the first unusable import; an editor reports every one
// and still loads the rest. Each diagnostic names the import and the plan.
// Rules: rules/projects/modules.md — § 21; rules/tooling/lsp.md — "Diagnostics".
func TestImportsReportProblems(t *testing.T) {
	root := writeProject(t, map[string]string{
		".sec/sec.toml":     importProject,
		"app/app.sec":       "module app\n\nimport \"missing\"\nimport \"windows\"\nimport \"tests/tools\"\nimport \"rates\"\n",
		"windows/win.sec":   "#target(os: \"windows\")\nmodule windows\n",
		"tests/tools/a.sec": "module tools\n",
		"rates/rates.sec":   "module rates\n\nfn Rate() int { return 3 }\n",
	})
	if _, issues := loadImports(root, nil, func(imports *Imports) { imports.StopAtFirst = true }); len(issues) != 1 || !strings.Contains(issues[0].Message, `"missing"`) {
		t.Errorf("command issues = %+v", issues)
	}
	program, issues := loadImports(root, nil, func(imports *Imports) { imports.Document = imports.Sources[0] })
	if len(issues) != 3 || issues[0].ID != diagnostics.UnresolvedImport || !strings.Contains(issues[1].Message, "no source file for target linux-amd64") || issues[2].ID != diagnostics.ProductionDependsOnTest {
		t.Fatalf("editor issues = %+v", issues)
	}
	for index, issue := range issues {
		if issue.Line != index+3 || issue.Arguments["compilation_plan"] != "linux-amd64" {
			t.Errorf("issue %d = %+v", index, issue)
		}
	}
	if got := functions(program); got != "rates.Rate" {
		t.Errorf("functions = %s", got)
	}
}
