package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Excluded source stays visible to the editor with the reason it is not in
// the current plan: hover names the selection it requires and the plan facts
// it was compared with, including the compile-time parameters its @when
// condition reads; active source keeps its ordinary hover. Inside @when the
// manifest's typed parameters complete as config.<name>, booleans first.
// Rules: rules/foundations/attributes.md — §§ 27, 28, 31, 81, 82(3).
func TestExcludedSourceHoverAndWhenConfigCompletion(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".sec"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "[project]\nname = \"selection\"\n\n[parameters]\naudit = false\nlevel = 2\ntelemetry = true\n"
	if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `module main

@target(os: "plan9")
fn Plan9Only() void {
}

@when(config.audit)
fn Audit() void {
}

fn main() void {
}
`
	path := filepath.Join(root, "main.sec")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := "file://" + path

	hover, ok := hoverForSource(uri, source, offsetPosition(source, strings.Index(source, "Plan9Only")))
	if !ok || !strings.Contains(hover.Contents.Value, "Excluded from current plan") ||
		!strings.Contains(hover.Contents.Value, "`os = \"plan9\"`") || !strings.Contains(hover.Contents.Value, "Current:") ||
		!strings.Contains(hover.Contents.Value, "`os = ") {
		t.Fatalf("target-excluded hover = %q", hover.Contents.Value)
	}
	hover, ok = hoverForSource(uri, source, offsetPosition(source, strings.Index(source, "Audit()")))
	if !ok || !strings.Contains(hover.Contents.Value, "`when config.audit`") || !strings.Contains(hover.Contents.Value, "`config.audit = false`") {
		t.Fatalf("configuration-excluded hover = %q", hover.Contents.Value)
	}
	if hover, ok := hoverForSource(uri, source, offsetPosition(source, strings.Index(source, "main()"))); ok && strings.Contains(hover.Contents.Value, "Excluded") {
		t.Fatalf("active source reported excluded: %q", hover.Contents.Value)
	}

	hover, ok = hoverForSource(uri, source, offsetPosition(source, strings.Index(source, "audit)")))
	if !ok || !strings.Contains(hover.Contents.Value, "**config.audit**: bool") || !strings.Contains(hover.Contents.Value, "`false`") {
		t.Fatalf("config parameter hover in excluded source = %q", hover.Contents.Value)
	}
	active := strings.Replace(source, "@when(config.audit)", "@when(config.telemetry && !config.missing)", 1)
	hover, ok = hoverForSource(uri, active, offsetPosition(active, strings.Index(active, "telemetry &&")))
	if !ok || !strings.Contains(hover.Contents.Value, "**config.telemetry**: bool") || !strings.Contains(hover.Contents.Value, "`true`") {
		t.Fatalf("config parameter hover in active source = %q", hover.Contents.Value)
	}
	hover, ok = hoverForSource(uri, active, offsetPosition(active, strings.Index(active, "missing)")))
	if !ok || !strings.Contains(hover.Contents.Value, "not declared") {
		t.Fatalf("undeclared config parameter hover = %q", hover.Contents.Value)
	}

	edited := strings.Replace(source, "@when(config.audit)", "@when(con", 1)
	items := completeSource(uri, edited, strings.Index(edited, "@when(con")+len("@when(con"))
	labels := []string{}
	for _, item := range items {
		labels = append(labels, item.Label)
	}
	if strings.Join(labels, ",") != "config.audit,config.telemetry,config.level" {
		t.Fatalf("@when completion = %v", labels)
	}
	edited = strings.Replace(source, "@when(config.audit)", "@when(!config.te", 1)
	items = completeSource(uri, edited, strings.Index(edited, "@when(!config.te")+len("@when(!config.te"))
	if len(items) != 1 || items[0].Label != "telemetry" || !strings.Contains(items[0].Documentation, "true") {
		t.Fatalf("config member completion = %+v", items)
	}
}

// The editor's selected Target and Variant choose the parameter overrides:
// Variant, then Target, then Target-and-Variant (projects.md § 25(2)).
// Rules: rules/projects/projects.md — §§ 24(8)-(10), 25(2).
func TestLSPManifestParametersFollowSelectedPlan(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".sec"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "[project]\nname = \"selection\"\n\n[parameters]\nservice = \"plain\"\nnative = false\n\n[variant.windows-amd64.parameters]\nnative = true\n\n[target.shop.variant.windows-amd64.parameters]\nservice = \"both\"\n"
	if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "main.sec")
	base := lspManifestParameters(path, sourceOverlay{})
	if base["service"].Text != "plain" || base["native"].Bool {
		t.Fatalf("unselected plan parameters = %+v", base)
	}
	overlay := sourceOverlay{Targets: map[string]lspTargetSelection{normalizedSourcePath(root): {LogicalTarget: "shop", Variant: "windows-amd64"}}}
	selected := lspManifestParameters(path, overlay)
	if selected["service"].Text != "both" || !selected["native"].Bool {
		t.Fatalf("selected plan parameters = %+v", selected)
	}
}
