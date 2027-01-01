package formatter

import (
	"strings"
	"testing"

	"sec/internal/cst"
)

// Target corrections require locally unambiguous old file intent, never just
// first-line position, and preserve selectors, comments and written scope.
// Rules: rules/tooling/formatter.md — §§26(13–14),27(38);
// rules/corrections/applied/MD-163-target-selection-scope-correction-20270101-20270101.md — §5.
func TestTargetCorrectionScope(t *testing.T) {
	for _, test := range []struct {
		name, source string
		migrate      bool
	}{
		{"former file", "@target(os: \"linux\", arch: \"amd64\")\nmodule main\n", true},
		{"wildcard preserved", "@target(os: \"freebsd\", arch: \"any\")\nmodule main\n", true},
		{"comments", "// header\n@target(arch: \"amd64\", /* keep */ os: \"linux\") // selection\n// module\nmodule main\n", true},
		{"multiline", "@target(\n    os: \"linux\",\n    arch: \"amd64\",\n)\nmodule main\n", true},
		{"canonical file", "#target(os: \"linux\", arch: \"amd64\")\nmodule main\n", false},
		{"first declaration", "@target(os: \"linux\", arch: \"amd64\")\nfn F() void {}\nfn G() void {}\n", false},
		{"declaration after module", "module main\n@target(os: \"linux\", arch: \"amd64\")\nfn F() void {}\n", false},
		{"group", "@target(os: \"linux\") {\nfn F() void {}\n}\n", false},
		{"another attribute", "@target(os: \"linux\", arch: \"amd64\")\n@deprecated(\"old\")\nmodule main\n", false},
		{"other file selector", "@target(os: \"linux\", arch: \"amd64\")\n#target(os: \"linux\", arch: \"amd64\")\nmodule main\n", false},
		{"duplicate", "@target(os: \"linux\", os: \"freebsd\", arch: \"amd64\")\nmodule main\n", false},
		{"malformed", "@target(os: \"linux\", arch: \"amd64\"\nmodule main\n", false},
		{"unknown selector", "@target(vendor: \"x\")\nmodule main\n", false},
		{"no selector", "@target()\nmodule main\n", false},
		{"other syntax error", "@target(os: \"linux\")\nmodule main\n\nfn F( void {}\n", false},
		{"one selector", "@target(os: \"linux\")\nmodule main\n", true},
		{"only the wildcard", "@target(arch: \"any\")\nmodule main\n", true},
		{"every selector", "@target(os: \"linux\", arch: \"arm64\", cpu: \"cortex-a72\", device: \"d\", board: \"b\")\nmodule main\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			want := test.source
			if test.migrate {
				want = strings.Replace(want, "@target", "#target", 1)
			}
			if got := fixFormerFileTarget(test.source); got != want {
				t.Fatalf("correction = %q, want %q", got, want)
			}
			if got := fixFormerFileTarget(want); got != want {
				t.Fatalf("correction not idempotent: %q", got)
			}
			if test.migrate {
				if parsed := cst.Parse(want, "target.sec"); parsed.Parse.HasErrors {
					t.Fatalf("correction introduced parser errors: %v", parsed.Parse.Diagnostics)
				}
			}
			for _, options := range []Options{{}, {Fix: true}} {
				formatted := Format(Source{Text: test.source}, options).Text
				marker := "@target"
				if strings.Contains(test.source, "#target") || options.Fix && test.migrate {
					marker = "#target"
				}
				if !strings.Contains(formatted, marker) {
					t.Fatalf("format (%+v) changed selection form: %q", options, formatted)
				}
				if again := Format(Source{Text: formatted}, options).Text; again != formatted {
					t.Fatalf("format (%+v) not idempotent: %q then %q", options, formatted, again)
				}
			}
		})
	}
}
