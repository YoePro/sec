package project

import (
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// The manifest rejects invalid Target, Variant and build-profile
// declarations with located S1299 diagnostics naming the key, the value and
// the expected form; a complete declaration set is accepted.
// Rules: rules/projects/projects.md — §§ 17, 19, 22, 48.
func TestValidateTargetConfiguration(t *testing.T) {
	valid := `[build]
profile = "release"

[profile.release]
optimization = "speed"

[target.shop]
kind = "command"
source = "shop"
artifact = "shop"
variants = ["linux-amd64", "macos-arm64"]

[variant.linux-amd64]
os = "linux"
arch = "amd64"

[variant.macos-arm64]
os = "macos"
arch = "arm64"
`
	if problems := ValidateTargetConfiguration(valid); len(problems) != 0 {
		t.Fatalf("valid configuration: %v", problems)
	}
	invalid := `[build]
profile = "Fast"

[profile.release]
optimization = "speed"

[target.app]
kind = "gadget"
artifact = "bin/app"
variants = ["linux-amd64", "linux-amd64", "nowhere"]

[target.Bad]
kind = "library"
source = "lib"
variants = []

[variant.linux-amd64]
os = "darwin"
arch = "arm"

[variant.empty]
`
	problems := ValidateTargetConfiguration(invalid)
	want := []string{
		"[build].profile \"Fast\" is not a profile name (ProjectKey)",
		"target.app.kind \"gadget\" is not a Target kind",
		"target.app has no source",
		"target.app.artifact \"bin/app\" must be a plain file name",
		"target.app.variants lists \"linux-amd64\" twice",
		"target.app.variants references undeclared Variant \"nowhere\"",
		"Target name \"Bad\" is not a ProjectKey",
		"target.Bad needs a non-empty variants list",
		"variant.linux-amd64.os \"darwin\" is not canonical; write \"macos\"",
		"variant.linux-amd64.arch \"arm\" is not canonical; write \"arm32\"",
		"variant.empty has no os",
		"variant.empty has no arch",
	}
	joined := []string{}
	for _, problem := range problems {
		if problem.ID != diagnostics.ProjectInvalidTargetConfiguration || problem.Line == 0 {
			t.Errorf("problem without S1299 identity or location: %+v", problem)
		}
		joined = append(joined, problem.Message)
	}
	all := strings.Join(joined, "\n")
	for _, expected := range want {
		if !strings.Contains(all, expected) {
			t.Errorf("missing %q in:\n%s", expected, all)
		}
	}
	if len(problems) != len(want) {
		t.Errorf("got %d problems, want %d:\n%s", len(problems), len(want), all)
	}
	if manifest, errors := ParseManifest(filepath.Join(t.TempDir(), ".sec", "sec.toml"), manifestFixture(t)+"\n[target.extra]\nkind = 'command'\nsource = 'extra'\n"); manifest != nil || len(errors) != 1 || errors[0].ID != diagnostics.ProjectInvalidTargetConfiguration {
		t.Fatalf("ParseManifest accepted a Target without Variants: %v", errors)
	}
}
