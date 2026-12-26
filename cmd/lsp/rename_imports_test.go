package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const importRenameSource = `module main

import (
    "sales/order"
    customer "customer/order"
)

type Line struct {
    order: int,
}

fn Take(line: Line, first: order.Item) int {
    return line.order + first.Count + customer.Count() + order.Count()
}

fn main() int {
    let text := try $"{order.Count()}" {
        Err(_) => ""
    }
    discard text
    return order.Count() + customer.Count()
}
`

// writeImportProject writes a project with two modules named order.
func writeImportProject(t *testing.T, source string) (string, string) {
	t.Helper()
	root := t.TempDir()
	module := "module order\n\ntype Item struct {\n    Count: int,\n}\n\nfn Count() int {\n    return 1\n}\n"
	files := map[string]string{
		".sec/sec.toml": "[project]\nname = \"renames\"\nuuid = \"e3856637-43bf-4166-bf83-07edd6e03c5e\"\n\n[version]\nmajor = 0\nminor = 1\nrevision = 0\nbuild = 0\nformat = \"[major].[minor]\"\n" +
			"\n[build]\nbackend = \"mlir\"\nprofile = \"server\"\n\n[profile.server]\noptimization = \"none\"\n\n[variant.linux-amd64]\nos = \"linux\"\narch = \"amd64\"\n" +
			"\n[target.app]\nkind = \"command\"\nsource = \"cmd/app\"\nvariants = [\"linux-amd64\"]\n",
		"sales/order/order.sec":    module,
		"customer/order/order.sec": module,
		"sales/order/tax/tax.sec":  "module tax\n\nfn Rate() int {\n    return 25\n}\n",
		"cmd/app/main.sec":         source,
	}
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, filepath.Join(root, "cmd", "app", "main.sec")
}

// TestRenameImportBinding changes the local binding only: every qualifier use,
// also in types and interpolated strings, while an equal field name, the other
// import and the module itself stay.
// Rules: rules/projects/modules.md — §§ 11, 23; rules/tooling/lsp.md — § 15.
func TestRenameImportBinding(t *testing.T) {
	_, path := writeImportProject(t, importRenameSource)
	uri := uriFromPath(path)
	if errors := errorDiagnosticMessages(analyze(uri, importRenameSource, sourceOverlay{})); len(errors) != 0 {
		t.Fatalf("fixture has errors: %v", errors)
	}
	for _, test := range []struct {
		name, needle, newName string
		replace               []string
	}{
		{"default qualifier in a type", "order.Item", "sales", []string{
			`"sales/order"`, `sales "sales/order"`, "first: order.Item", "first: sales.Item", "+ order.Count()", "+ sales.Count()",
			"{order.Count()}", "{sales.Count()}", "return order.Count()", "return sales.Count()"}},
		{"alias", `customer "customer`, "buyer", []string{`customer "customer/order"`, `buyer "customer/order"`, "customer.Count()", "buyer.Count()"}},
		{"alias use", "customer.Count", "buyer", []string{`customer "customer/order"`, `buyer "customer/order"`, "customer.Count()", "buyer.Count()"}},
	} {
		edit, err := renameAt(t, uri, importRenameSource, test.needle, 0, test.newName, sourceOverlay{})
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		want := strings.NewReplacer(test.replace...).Replace(importRenameSource)
		if got := applyTextEdits(importRenameSource, edit.Changes[uri]); len(edit.Changes) != 1 || got != want {
			t.Errorf("%s: %d changed files\n%s", test.name, len(edit.Changes), got)
		}
	}
	for _, newName := range []string{"customer", "Line", "fn", "_order"} {
		if _, err := renameAt(t, uri, importRenameSource, "order.Item", 0, newName, sourceOverlay{}); err == nil {
			t.Errorf("renaming order to %s is accepted", newName)
		}
	}
	prepared, err := prepareRenameForSource(uri, importRenameSource, offsetPosition(importRenameSource, strings.Index(importRenameSource, "order.Item")), sourceOverlay{})
	if err != nil || prepared.Placeholder != "order" {
		t.Errorf("prepare = %+v, %v", prepared, err)
	}
	if edit, err := renameAt(t, uri, importRenameSource, "order: int", 0, "row", sourceOverlay{}); err != nil || len(edit.Changes[uri]) != 2 {
		t.Errorf("renaming the field changed %+v, %v", edit.Changes, err)
	}
}

// TestRenameModuleDirectory moves a module directory. Its declaration, the
// import paths to it and to the module below it follow, the old qualifier stays
// valid, and the moved project analyzes without errors.
// Rules: rules/tooling/lsp.md — § 6.6; rules/projects/modules.md — §§ 3–4, 9–11.
func TestRenameModuleDirectory(t *testing.T) {
	source := strings.Replace(importRenameSource, `    "sales/order"`, "    \"sales/order\"\n    \"sales/order/tax\"", 1)
	source = strings.Replace(source, "return order.Count()", "return tax.Rate() + order.Count()", 1)
	for _, test := range []struct{ name, target, imported, tax, module string }{
		{"renamed", "sales/purchase", `order "sales/purchase"`, `"sales/purchase/tax"`, "module purchase"},
		{"moved", "trade/order", `"trade/order"`, `"trade/order/tax"`, "module order"},
	} {
		root, path := writeImportProject(t, source)
		oldDirectory, newDirectory := filepath.Join(root, "sales", "order"), filepath.Join(root, filepath.FromSlash(test.target))
		edit := moduleDirectoryRenameEdit([]string{root}, []fileRename{{OldURI: uriFromPath(oldDirectory), NewURI: uriFromPath(newDirectory)}}, sourceOverlay{})
		for uri, edits := range edit.Changes {
			file := pathFromURI(uri)
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(applyTextEdits(string(data), edits)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(filepath.Dir(newDirectory), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(oldDirectory, newDirectory); err != nil {
			t.Fatal(err)
		}
		moved, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		declared, err := os.ReadFile(filepath.Join(newDirectory, "order.sec"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(moved), "    "+test.imported+"\n") || !strings.Contains(string(moved), test.tax) ||
			!strings.Contains(string(moved), `customer "customer/order"`) || !strings.HasPrefix(string(declared), test.module+"\n") {
			t.Errorf("%s:\n%s\n%s", test.name, moved, declared)
		}
		if errors := errorDiagnosticMessages(analyze(uriFromPath(path), string(moved), sourceOverlay{})); len(errors) != 0 {
			t.Errorf("%s: the moved project has errors: %v", test.name, errors)
		}
	}
}
