package formatter

import (
	"os"
	"testing"
)

// The sections of an asm have one layout, the template keeps its text, and an
// incomplete asm stays as it was written.
// Rules: rules/tooling/formatter.md — §§ 25, 29, 34.
func TestFormatAsmSections(t *testing.T) {
	format := func(name, want string) {
		t.Helper()
		source, err := os.ReadFile("../../testdata/formatter/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" {
			want = string(source)
		}
		for pass, text := 0, string(source); pass < 2; pass++ {
			if text = Format(Source{Text: text}, Options{}).Text; text != want {
				t.Fatalf("%s, pass %d:\n%s", name, pass, text)
			}
		}
	}
	want, err := os.ReadFile("../../testdata/formatter/asm_sections.golden.sec")
	if err != nil {
		t.Fatal(err)
	}
	format("asm_sections.sec", string(want))
	format("asm_sections_incomplete.sec", "")
}
