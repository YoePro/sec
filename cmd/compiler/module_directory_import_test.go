package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// moduleDirectorySources is a directory module whose sibling files refer to
// each other through every position the import qualification must reach:
// a same-named file (util/util.sec) next to its siblings, init bodies,
// `new T()`, collection literal element types, a private helper called inside
// a switch case and enum members.
var moduleDirectorySources = map[string]string{
	"util/util.sec": "module util\n\nenum Color {\n    Red,\n    Blue,\n}\n\nfn isSmall(value: int) bool {\n    return value < 10\n}\n",
	"util/item.sec": "module util\n\ntype Item struct {\n    Value: int,\n}\n",
	"util/bag.sec": "module util\n\ntype Bag struct {\n    _items: list[Item],\n    _color: Color,\n}\n\n" +
		"impl Bag {\n    init() {\n        self._items = list[Item] {}\n        self._color = Color.Red\n    }\n\n" +
		"    fn Classify(value: int) int {\n        switch value {\n            case 1:\n                if isSmall(value) {\n                    return 1\n                }\n            default:\n                return 0\n        }\n        return 2\n    }\n}\n\n" +
		"fn MakeBag() Bag {\n    return new Bag()\n}\n",
	"main.sec": "module main\n\nimport \"util\"\n\nfn main() int {\n    let bag := util.MakeBag()\n    return bag.Classify(1)\n}\n",
}

// TestCLIImportsWholeModuleDirectory pins that importing a directory module
// loads every production sibling even when one file shares the module name,
// and that sibling declarations resolve in their declaring module from init
// bodies, new expressions, collection literals and switch cases.
// Rules: rules/projects/modules.md — §§3,8–9.
func TestCLIImportsWholeModuleDirectory(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{".sec/sec.toml": projectMoveManifest}
	for path, text := range moduleDirectorySources {
		files[path] = text
	}
	for path, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, stderr, code := runCLIForDiagnostics(t, "check", filepath.Join(dir, "main.sec"))
	if code != 0 || !strings.Contains(stderr, "summary: 0 errors") {
		t.Fatalf("check = %d\n%s", code, stderr)
	}
}
