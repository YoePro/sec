package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Definition, rename and completion resolve an imported name through the same
// linked program as the compiler: two modules named `order` stay apart, one
// of them reached through an alias.
// Rules: rules/projects/modules.md — §§ 9–12, 17; rules/tooling/lsp.md — §§ 11, 15.
func TestNavigationFollowsModuleIdentity(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, "app", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := os.MkdirAll(filepath.Join(dir, "sec", "stdlib"), 0o755); err != nil {
		t.Fatal(err)
	}
	const module = "module order\n\nlet Rate := 3\nlet _hidden := 4\n\nenum Kind {\n    Small,\n    Large,\n}\n\nfn _secret() int {\n    return _hidden\n}\n\nfn Named() string {\n    return \"n\"\n}\n\ntype Line[T] struct {\n    Item: T,\n}\n\nimpl Line[T] {\n    static let mut Made: int := 0\n\n    static fn Make(item: T) Line[T] {\n        Line[T].Made += 1\n        return Line[T] { Item: item }\n    }\n}\n\nfn Price(n: int) int {\n    return n\n}\n"
	sales := write("sales/order/order.sec", module+"\nfn OnlySales() int {\n    return 1\n}\n")
	customer := write("customer/order/order.sec", module+"\nfn OnlyCustomer() int {\n    return 1\n}\n")
	text := "module main\n\nimport (\n    \"sales/order\"\n    co \"customer/order\"\n)\n\nfn Use() int {\n    let line := co.Line[int].Make(1)\n    return order.Price(1) + co.Price(2) + line.Item + co.Line[int].Made\n}\n"
	source := write("main.sec", text)
	uri := uriFromPath(source)
	if reported := analyze(uri, text); len(reported) != 0 {
		t.Fatalf("program reports %+v", reported)
	}
	at := func(needle string) position {
		index := strings.Index(text, needle)
		if index < 0 {
			t.Fatalf("no %q", needle)
		}
		return offsetPosition(text, index+strings.LastIndex(needle, ".")+1)
	}
	for needle, want := range map[string]string{"order.Price": sales, "co.Price": customer, "co.Line[int].Made": customer, "co.Line[int].Make": customer} {
		found := definitionsForSource(uri, text, at(needle))
		if len(found) != 1 || normalizedSourcePath(pathFromURI(found[0].URI)) != normalizedSourcePath(want) {
			t.Errorf("definition of %s = %+v, want %s", needle, found, want)
		}
	}
	edit, err := renameForSource(uri, text, at("co.Price"), "Cost", sourceOverlay{})
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if len(edit.Changes[uri]) != 1 || len(edit.Changes[uriFromPath(customer)]) != 1 || len(edit.Changes) != 2 {
		t.Errorf("rename edits = %+v, want one use and the declaration in customer/order", edit.Changes)
	}
	complete := func(old, new string) map[string]bool {
		typed := strings.Replace(text, old, new, 1)
		if typed == text {
			t.Fatalf("no %q", old)
		}
		labels := map[string]bool{}
		for _, item := range completeSource(uri, typed, strings.LastIndex(text, old)+len(new)) {
			labels[item.Label] = true
		}
		return labels
	}
	for _, test := range []struct {
		old, new     string
		want, reject string
	}{
		{"co.Line[int].Made", "order.", "OnlySales Price Line Kind Rate Named", "OnlyCustomer _secret _hidden Made"},
		{"co.Line[int].Made", "co.", "OnlyCustomer Price Line Kind Rate Named", "OnlySales _secret _hidden"},
		{"co.Line[int].Made", "co.On", "OnlyCustomer", "Price Line"},
		{"co.Line[int].Made", "co.Line[int].", "Made Make", "Price Item"},
		{"co.Line[int].Made", "co.Kind.", "Small Large", "Price"},
		{"order.Price(1) + co.Price(2) + line.Item + co.Line[int].Made", "co.", "OnlyCustomer Rate Line", "Named"},
	} {
		labels := complete(test.old, test.new)
		for _, name := range strings.Fields(test.want) {
			if !labels[name] {
				t.Errorf("completion after %s = %v, want %s", test.new, labels, name)
			}
		}
		for _, name := range strings.Fields(test.reject) {
			if labels[name] {
				t.Errorf("completion after %s offers %s", test.new, name)
			}
		}
	}
}
