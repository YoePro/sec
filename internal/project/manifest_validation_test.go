package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const validConfigurationManifest = `[project]
name = "demo"
uuid = "3d9bbf85-21e4-4a12-a133-db27271bac82"

[version]
major = 0

[parameters]
Limit = 4

[variant.linux]
os = "linux"
arch = "amd64"

[target.demo]
kind = "command"
source = "cmd/demo"
variants = ["linux"]
`

// Every problem of a manifest outside [version] has a registered identity, a
// line and the offending key, without a plan or a build.
// Rules: rules/projects/projects.md — §§ 5(2)–(3), 7, 15, 17–19, 22, 24, 26, 48.
func TestValidateManifestConfiguration(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"cmd/demo/main.sec", "cmd/tests/a_test.sec", "bin/demo.sec", "cmd/direct.sec", "notes.txt"} {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("module main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manifest := filepath.Join(root, ".sec", "sec.toml")
	if problems := ValidateManifestConfiguration(manifest, validConfigurationManifest); len(problems) != 0 {
		t.Fatalf("valid manifest: %v", problems)
	}
	replace := func(old, new string) string {
		if !strings.Contains(validConfigurationManifest, old) {
			t.Fatalf("fixture lacks %q", old)
		}
		return strings.Replace(validConfigurationManifest, old, new, 1)
	}
	for _, tc := range []struct {
		name, text, id, message string
		line                    int
	}{
		{"syntax", replace("[variant.linux]", "[variant.linux"), diagnostics.ProjectInvalidManifest, "invalid manifest TOML", 12},
		{"second table", validConfigurationManifest + "[project]\n", diagnostics.ProjectInvalidManifest, "already been defined", 19},
		{"unknown table", validConfigurationManifest + "[varient.x]\nos = 'linux'\n", diagnostics.ProjectInvalidManifest, `"varient" is not a table`, 19},
		{"unknown key", "colour = 'red'\n" + validConfigurationManifest, diagnostics.ProjectInvalidManifest, `"colour" is not a table`, 1},
		{"empty name", replace(`name = "demo"`, `name = ""`), diagnostics.ProjectInvalidManifest, "project.name must be a non-empty string", 2},
		{"uuid", replace("3d9bbf85-21e4-4a12-a133-db27271bac82", "00000000-0000-0000-0000-000000000000"), diagnostics.ProjectInvalidManifest, "non-nil RFC 9562 UUID", 3},
		{"undeclared variant", replace(`["linux"]`, `["windows"]`), diagnostics.ProjectInvalidTargetConfiguration, `undeclared Variant "windows"`, 18},
		{"missing source", replace("cmd/demo", "cmd/none"), diagnostics.ProjectInvalidTargetConfiguration, `"cmd/none" does not exist`, 17},
		{"escaping source", replace("cmd/demo", "../demo"), diagnostics.ProjectInvalidTargetConfiguration, "leaves the Project", 17},
		{"absolute source", replace("cmd/demo", "/demo"), diagnostics.ProjectInvalidTargetConfiguration, "relative to the Project root", 17},
		{"reserved source", replace("cmd/demo", "bin"), diagnostics.ProjectInvalidTargetConfiguration, "generated output storage", 17},
		{"organizational source", replace("cmd/demo", "cmd"), diagnostics.ProjectInvalidTargetConfiguration, "directly in cmd", 17},
		{"only tests", replace("cmd/demo", "cmd/tests"), diagnostics.ProjectInvalidTargetConfiguration, "has no source file", 17},
		{"not a module", replace("cmd/demo", "notes.txt"), diagnostics.ProjectInvalidTargetConfiguration, "is not a Module directory", 17},
		{"option", replace("[variant.linux]", "[build]\ncolour = 1\n[variant.linux]"), diagnostics.ConfigurationBuildOptionUnknown, "[build].colour is not a compiler option", 12},
		{"counter storage", replace("major = 0\n", "major = 0\nminor = 1\nrevision = 0\nbuild = 0\nformat = '[major].[minor].[revision].[build]'\n") + "[target.demo.build_counter]\nenabled = true\n", diagnostics.ProjectInvalidVersion, "target.demo.build_counter", 23},
		{"parameter value", replace("Limit = 4", "Limit = [4]"), diagnostics.ProjectInvalidManifest, "parameters.Limit must be", 9},
		{"override type", validConfigurationManifest + "[target.demo.parameters]\nLimit = 'x'\n", diagnostics.ProjectInvalidManifest, "must be a value of type integer", 20},
		{"undeclared override", validConfigurationManifest + "[target.demo.parameters]\nOther = 1\n", diagnostics.ProjectInvalidManifest, "is no declared parameter", 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			problems := ValidateManifestConfiguration(manifest, tc.text)
			if len(problems) != 1 || problems[0].ID != tc.id || problems[0].Line != tc.line || !strings.Contains(problems[0].Message, tc.message) {
				t.Fatalf("problems = %+v, want one %s at line %d: %s", problems, tc.id, tc.line, tc.message)
			}
		})
	}
	// A Target of kind test may hold only test files.
	tests := strings.Replace(replace("cmd/demo", "cmd/tests"), `"command"`, `"test"`, 1)
	if problems := ValidateManifestConfiguration(manifest, tests); len(problems) != 0 {
		t.Fatalf("test Target: %v", problems)
	}
}
