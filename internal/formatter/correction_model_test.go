package formatter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixCases runs canonical cases with Language Corrections enabled.
func fixCases(t *testing.T, cases []canonicalCase) {
	t.Helper()
	for index := range cases {
		cases[index].options.Fix = true
	}
	checkCanonicalCases(t, cases)
}

// The correction model: corrections are local, grammar-context-sensitive
// rewrites that never guess intent, compose to a fixed point in one run,
// leave unsafe or unknown constructs unchanged, and never translate foreign
// library spellings.
// Rules: rules/tooling/formatter.md — § 26(4)–(12), § 27(1), § 27(17), § 27(33)–(34).
func TestCorrectionModel(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "26(4) 26(7) 26(8) only the declaration position is corrected",
			input: "func F() void {\n    let s := \"func G() void {}\"\n    // func H() void {}\n    let func := 1\n}\n",
			want:  "fn F() void {\n    let s := \"func G() void {}\"\n    // func H() void {}\n    let func := 1\n}\n"},
		{rule: "26(5) 26(6) no inferred mutability",
			input: "fn F() void {\n    let x := 1\n    x = 2\n}\n",
			want:  "fn F() void {\n    let x := 1\n    x = 2\n}\n"},
		{rule: "26(9) individually safe corrections compose in one run",
			input: "func F(a: bool) void {\n    if (a) {\n        A()\n    }\n}\ntype Meters = int\n",
			want:  "fn F(a: bool) void {\n    if a {\n        A()\n    }\n}\ntype Meters int\n"},
	})
	// § 26(6), § 27(34): no guessed enum or union for a compact variant
	// form; § 26(11)–(12): foreign library spellings are not translated.
	// Both stay malformed and unchanged.
	for _, input := range []string{
		"module main\n\ntype Kind = First Second\n",
		"module main\n\nfn F() void {\n    let v := std::vector<int>()\n    let p := nullptr\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); got.Text != input {
			t.Errorf("correction translated an unknown form:\n%s", got.Text)
		}
	}
	// § 26(10): an unsafe context leaves everything unchanged, including a
	// correctable form beside it.
	unsafe := "module main\n\nfunc F() void {\n}\n\nfn Broken() void {\n    Call(a,   b\n}\n"
	if got := Format(Source{Text: unsafe}, Options{Fix: true}); got.Text != unsafe {
		t.Errorf("§ 26(10) unsafe source changed:\n%s", got.Text)
	}
}

// Corrected output is canonical and stable: for every golden, the corrected
// result is a fixed point of both ordinary formatting and the catalogue, so a
// correction added later fits the same model; with Language Corrections
// disabled the catalogue changes nothing.
// Rules: rules/tooling/formatter.md — § 26(3), § 26(13), § 26(14), § 26(15), § 29.
func TestCorrectionCatalogueOutputIsCanonical(t *testing.T) {
	var goldens []string
	if err := filepath.Walk("../../testdata/formatter", func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(path, ".expected.sec") {
			goldens = append(goldens, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range goldens {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		corrected := Format(Source{Text: string(data)}, Options{Fix: true})
		if corrected.Malformed {
			continue
		}
		for _, options := range []Options{{}, {Fix: true}} {
			if again := Format(Source{Text: corrected.Text}, options); again.Malformed || again.Text != corrected.Text {
				t.Errorf("%s: corrected output changes under %+v:\n%s", path, options, again.Text)
			}
		}
	}
	input := "module main\n\nfunc F(a: bool) void {\n    if (a) {\n        A()\n    }\n}\ntype Meters = int\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("§ 26(15) ordinary formatting applied a correction:\n%s", got.Text)
	}
}
