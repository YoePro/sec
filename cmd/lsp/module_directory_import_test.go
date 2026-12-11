package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLSPImportsWholeModuleDirectory guards the shared project import
// resolver in the editor: a directory module with a same-named file resolves
// to all production siblings without duplicate declarations or root-module
// errors. LSP diagnostics are scoped to the open document, so qualification
// inside the imported module is pinned by
// internal/sourceimports TestQualifyRemainingLocalReferences.
// Rules: rules/projects/modules.md — §§3,8–9.
func TestLSPImportsWholeModuleDirectory(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		".sec/sec.toml": "[project]\nname='demo'\nuuid='550e8400-e29b-41d4-a716-446655440000'\n[version]\nmajor=1\nminor=0\nrevision=0\nbuild=0\nformat='[major].[minor].[revision]'\n",
		"util/util.sec": "module util\n\nenum Color {\n    Red,\n    Blue,\n}\n\nfn isSmall(value: int) bool {\n    return value < 10\n}\n",
		"util/item.sec": "module util\n\ntype Item struct {\n    Value: int,\n}\n",
		"util/bag.sec": "module util\n\ntype Bag struct {\n    _items: list[Item],\n    _color: Color,\n}\n\n" +
			"impl Bag {\n    init() {\n        self._items = list[Item] {}\n        self._color = Color.Red\n    }\n\n" +
			"    fn Classify(value: int) int {\n        switch value {\n            case 1:\n                if isSmall(value) {\n                    return 1\n                }\n            default:\n                return 0\n        }\n        return 2\n    }\n}\n\n" +
			"fn MakeBag() Bag {\n    return new Bag()\n}\n",
		"main.sec": "module demo\n\nimport \"util\"\n\nfn main() int {\n    let bag := util.MakeBag()\n    return bag.Classify(1)\n}\n",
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
	entry := filepath.Join(root, "main.sec")
	for _, item := range analyze(uriFromPath(entry), files["main.sec"]) {
		if item.Severity == 1 {
			t.Fatalf("unexpected error diagnostic: %+v", item)
		}
	}
}
