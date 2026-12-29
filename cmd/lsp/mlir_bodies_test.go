package main

import (
	"strings"
	"testing"
)

// Rules: rules/tooling/lsp.md — § 37; rules/memory/unsafe.md — § 56.2
func TestMLIRBodyTooling(t *testing.T) {
	uri := "file:///mlir.sec"
	text := "module main\n\nmlir import \"vendor/accelerator\"\n\nunsafe fn Add(left: int32, right: int32) int32 mlir {\n    // left\n    %r = arith.addi %left, %right : i32\n    func.return %r : i32\n}\n\nfn main() void {\n    let mlir := unsafe Add(1, 2)\n    discard mlir\n}\n"
	if diagnostics := analyze(uri, text); len(diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", diagnostics)
	}
	edit, err := renameAt(t, uri, text, "Add", 0, "Sum", sourceOverlay{})
	if err != nil {
		t.Fatalf("function rename: %v", err)
	}
	if renamed := applyTextEdits(text, edit.Changes[uri]); renamed != strings.ReplaceAll(text, "Add", "Sum") {
		t.Errorf("function rename:\n%s", renamed)
	}
	if edit, err := renameAt(t, uri, text, "mlir :=", 0, "value", sourceOverlay{}); err != nil || len(edit.Changes[uri]) != 2 {
		t.Errorf("a variable named mlir: %v %+v", err, edit)
	}
	// Nothing in the MLIR text is read as Sec.
	inside := offsetPosition(text, strings.Index(text, "arith.addi"))
	if locations := definitionsForSource(uri, text, inside); len(locations) != 0 {
		t.Errorf("definition inside the MLIR text: %+v", locations)
	}
}

// Rules: rules/tooling/lsp.md — § 37
func TestMLIRParameterReferences(t *testing.T) {
	uri := "file:///mlir.sec"
	text := "module main\n\nunsafe fn Add(höjd: int32, right: int32) int32 mlir {\n    // %right\n    %s = foo.bar %right {name = \"%right\"} : i32\n    %r = arith.addi %h$F6$jd, %right : i32\n    func.return %r : i32\n}\n"
	if diagnostics := analyze(uri, text); len(diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", diagnostics)
	}
	uses := []int{strings.Index(text, "right: "), strings.Index(text, "right {"), strings.Index(text, "right : i32")}
	for _, offset := range append(uses, uses[1]-1) {
		pos := offsetPosition(text, offset)
		references := referencesForSource(uri, text, pos, true)
		highlights := documentHighlightsForSource(uri, text, pos)
		if len(references) != 3 || len(highlights) != 3 {
			t.Fatalf("offset %d: %d references, %d highlights", offset, len(references), len(highlights))
		}
		for i, use := range uses {
			want := lspRange{Start: offsetPosition(text, use), End: offsetPosition(text, use+len("right"))}
			if references[i].Range != want || highlights[i].Range != want {
				t.Errorf("offset %d use %d: %+v %+v, want %+v", offset, i, references[i].Range, highlights[i].Range, want)
			}
		}
		if definitions := definitionsForSource(uri, text, pos); len(definitions) != 1 || definitions[0].Range != references[0].Range {
			t.Errorf("offset %d: definition %+v", offset, definitions)
		}
	}
	if references := referencesForSource(uri, text, offsetPosition(text, uses[1]), false); len(references) != 2 {
		t.Errorf("references without the declaration: %+v", references)
	}

	prepared, err := prepareRenameForSource(uri, text, offsetPosition(text, strings.Index(text, "h$F6")), sourceOverlay{})
	if err != nil || prepared.Placeholder != "höjd" || prepared.Range.End.Character-prepared.Range.Start.Character != len("h$F6$jd") {
		t.Errorf("prepare rename: %+v %v", prepared, err)
	}
	for _, test := range []struct{ marker, name, want string }{
		{"right {", "bredd", strings.NewReplacer("right: int32", "bredd: int32", "bar %right", "bar %bredd", "%right : i32", "%bredd : i32").Replace(text)},
		{"right: ", "längd", strings.NewReplacer("right: int32", "längd: int32", "bar %right", "bar %l$E4$ngd", "%right : i32", "%l$E4$ngd : i32").Replace(text)},
		{"h$F6", "height", strings.NewReplacer("höjd", "height", "h$F6$jd", "height").Replace(text)},
	} {
		edit, err := renameAt(t, uri, text, test.marker, 0, test.name, sourceOverlay{})
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		if renamed := applyTextEdits(text, edit.Changes[uri]); renamed != test.want {
			t.Errorf("%s:\n%s", test.name, renamed)
		}
	}
	if _, err := renameAt(t, uri, text, "right: ", 0, "r", sourceOverlay{}); err == nil || !strings.Contains(err.Error(), "already uses %r") {
		t.Errorf("rename onto a value of the body: %v", err)
	}
}

// Rules: rules/tooling/lsp.md — § 37
func TestMLIRParameterRenameDeclined(t *testing.T) {
	uri := "file:///mlir.sec"
	for _, test := range []struct{ body, want string }{
		{"^bb1(%left: i32):\n    foo.bar %left : i32", "also bound"},
		{"gpu.launch blocks(%left) in (%x = %y) {}", "may bind it again"},
	} {
		text := "module main\n\nunsafe fn Run(left: int32) void mlir {\n    " + test.body + "\n}\n"
		if _, err := renameAt(t, uri, text, "left: int32", 0, "first", sourceOverlay{}); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", test.body, err)
		}
		inside := offsetPosition(text, strings.LastIndex(text, "left"))
		if locations := definitionsForSource(uri, text, inside); len(locations) != 0 {
			t.Errorf("%s: definition %+v", test.body, locations)
		}
		if locations := referencesForSource(uri, text, offsetPosition(text, strings.Index(text, "left")), true); len(locations) != 1 {
			t.Errorf("%s: references %+v", test.body, locations)
		}
	}
}
