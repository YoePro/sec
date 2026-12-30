package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// The JSON output says what kind of platform problem stopped a command. Source
// that the target lacks is found by the analysis, before any tool runs.
// Rules: rules/platform/platform_model.md — §§ 15, 22, 24; rules/tooling/diagnostics.md — § 14(3b).
func TestPlatformCausesInOutput(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"plain.sec":         "module main\n\nfn main() int { return 0 }\n",
		"variant.sec":       "module main\n\n@target(os: \"linux\")\nfn Path() int { return 1 }\n\nfn main() int { return Path() }\n",
		"import.sec":        "module main\n\nimport \"store\"\n\nfn main() int { return store.Path() }\n",
		"store/store.sec":   "@target(os: \"linux\")\nmodule store\n\nfn Path() int { return 1 }\n",
		"impossible.sec":    "module main\n\n@target(os: \"plan9\")\nfn Path() int { return 1 }\n\nfn main() int { return 0 }\n",
		"contradiction.sec": "module main\n\n@target(arch: \"arm64\", cpu: \"raptorlake\")\nfn Path() int { return 1 }\n\nfn main() int { return 0 }\n",
		"clock.sec":         "module main\n\nfn main() int {\n    let now := datetime.Now\n    discard now\n    return 0\n}\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	missingTools := filepath.Join(root, "no-tools")
	for _, test := range []struct {
		name, file, command string
		options             []string
		cause               diagnostics.PlatformCause
		class               diagnostics.DiagnosticClass
	}{
		{"unknown target", "plain", "check", []string{"--target", "plan9-mips"}, diagnostics.UnknownDefinition, ""},
		{"unregistered pair", "plain", "check", []string{"--target", "macos-armv7"}, diagnostics.UnsupportedCombination, ""},
		{"unknown CPU", "plain", "check", []string{"--target", "linux-amd64", "--cpu", "z80"}, diagnostics.UnknownDefinition, ""},
		{"CPU of another target", "plain", "check", []string{"--target", "linux-amd64", "--cpu", "cortex-m4"}, diagnostics.UnsupportedCombination, ""},
		{"no variant", "variant", "check", []string{"--target", "windows-amd64"}, diagnostics.MissingPlatformImplementation, ""},
		{"no source", "import", "check", []string{"--target", "windows-amd64"}, diagnostics.MissingPlatformImplementation, ""},
		{"no source to build", "import", "emit-llvm", []string{"--target", "macos-arm64", "-o", "-", "--mlir-bin", missingTools}, diagnostics.MissingPlatformImplementation, ""},
		{"unknown selector", "impossible", "check", []string{"--target", "linux-amd64"}, diagnostics.UnknownDefinition, ""},
		{"contradicting selectors", "contradiction", "check", []string{"--target", "linux-amd64"}, diagnostics.UnsupportedCombination, ""},
		{"no clock", "clock", "check", []string{"--target", "baremetal-cortex-m4"}, diagnostics.MissingRequiredCapability, diagnostics.ClassTarget},
		{"no emitter", "plain", "emit-llvm", []string{"--target", "windows-amd64", "-o", "-"}, diagnostics.MissingCompilerSupport, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := append([]string{test.command, filepath.Join(root, test.file+".sec")}, test.options...)
			_, stderr, code := runCLIForDiagnostics(t, append(args, "--diagnostic-format", "json")...)
			if code == 0 || !strings.HasPrefix(stderr, "{") {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			for _, occurrence := range decodeOccurrenceDocument(t, stderr).Occurrences {
				if occurrence.Arguments[diagnostics.PlatformCauseArgument] == string(test.cause) && (test.class == "" || occurrence.Class == test.class) {
					return
				}
			}
			t.Errorf("no diagnostic has cause %s:\n%s", test.cause, stderr)
		})
	}
}
