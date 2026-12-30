package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const twoVariantProject = `[project]
name = "shop"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[version]
major = 1
minor = 0
revision = 0
build = 1
format = "[major].[minor].[revision]"

[build]
profile = "debug"
optimization = "none"
debug = "none"

[parameters]
native = true

[variant.first]
os = "linux"
arch = "amd64"

[variant.second]
os = "linux"
arch = "amd64"

[variant.second.parameters]
native = false

[target.shop]
kind = "command"
source = "cmd/shop"
variants = ["VARIANTS"]
`

const twoVariantSource = `module main

@when(config.native)
fn Value() int { return 0 }

@when(!config.native)
fn Value() int { return true }

fn main() int { return Value() }
`

// Two Variants of one Target are two plans, also on the same platform. The
// Variant that fails is named in text and in JSON, and the parameters of the
// other one do not reach it.
// Rules: rules/platform/platform_model.md — §§ 3.1–3.2, 4, 24; rules/tooling/diagnostics.md — § 14(3a).
func TestBuildDiagnosticsNameTheVariant(t *testing.T) {
	project := func(variants string) string {
		root := t.TempDir()
		for name, text := range map[string]string{".sec/sec.toml": strings.Replace(twoVariantProject, `"VARIANTS"`, variants, 1), "cmd/shop/main.sec": twoVariantSource} {
			path := filepath.Join(root, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return root
	}
	root := project(`"second"`)
	output, err := runBuildCLIInDirectory(t, root, "shop")
	if err == nil || strings.Count(output, "Target shop, Variant second (linux-amd64):\n") != 1 || strings.Contains(output, "Variant first") {
		t.Fatalf("%v\n%s", err, output)
	}
	output, err = runBuildCLIInDirectory(t, root, "shop", "--diagnostic-format=json")
	if err == nil {
		t.Fatal("the failing Variant was built")
	}
	var document occurrenceDocument
	if err := json.Unmarshal([]byte(output[strings.Index(output, "{"):]), &document); err != nil {
		t.Fatal(err, output)
	}
	if len(document.Occurrences) == 0 {
		t.Fatal(output)
	}
	for _, occurrence := range document.Occurrences {
		if occurrence.Plan == nil || *occurrence.Plan != (occurrencePlan{Target: "shop", Variant: "second", Platform: "linux-amd64"}) {
			t.Errorf("plan = %+v in %s", occurrence.Plan, occurrence.Message.Text)
		}
	}
	if os.Getenv("SEC_MLIR_BIN") == "" {
		return
	}
	output, err = runBuildCLIInDirectory(t, project(`"first", "second"`), "shop")
	if err == nil || !strings.Contains(output, "Variant second") || strings.Contains(output, "Variant first") {
		t.Fatalf("%v\n%s", err, output)
	}
	if output, err = runBuildCLIInDirectory(t, project(`"first"`), "shop"); err != nil || strings.Contains(output, "Variant") {
		t.Fatalf("%v\n%s", err, output)
	}
}
