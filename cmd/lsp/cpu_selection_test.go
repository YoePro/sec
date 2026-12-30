package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// The editor reports a CPU that the Variant's platform does not have, and
// accepts one it has.
// Rules: rules/platform/platform_model.md — §§ 6, 24, 25; rules/projects/projects.md — § 19(7).
func TestManifestCPUDiagnostics(t *testing.T) {
	const manifest = "[project]\nname = \"demo\"\n\n[variant.linux-amd64]\nos = \"linux\"\narch = \"amd64\"\ncpu = \"CPU\"\n"
	found := planSelectionDiagnostics("", strings.Replace(manifest, "CPU", "cortex-m4", 1))
	if len(found) != 1 || found[0].Range.Start.Line != 3 || !strings.Contains(found[0].Message, "is not a CPU of target linux-amd64") ||
		found[0].Data == nil || found[0].Data.Arguments[diagnostics.PlatformCauseArgument] != string(diagnostics.UnsupportedCombination) {
		t.Errorf("diagnostics = %+v", found)
	}
	if found := planSelectionDiagnostics("", strings.Replace(manifest, "CPU", "raptorlake", 1)); len(found) != 0 {
		t.Errorf("diagnostics = %+v", found)
	}
}
