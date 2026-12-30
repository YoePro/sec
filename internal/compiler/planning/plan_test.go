package planning

import (
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

const planManifest = `[project]
name = "demo"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[version]
major = 1
minor = 2
revision = 3
build = 4
format = "[major].[minor].[revision]"

[build]
profile = "debug"

[parameters]
native = false

[variant.desktop]
os = "linux"
arch = "amd64"

[variant.desktop.parameters]
native = true

[variant.board]
os = "linux"
arch = "armv7"

[target.demo]
kind = "library"
source = "."
variants = ["desktop", "board"]
`

const planSource = `module main

@when(config.native)
fn Chosen() int { return 1 }

@when(!config.native)
fn Chosen() int { return true }
`

// The request alone decides the plan: the only Variant of the platform gives
// its parameters, metadata and widths, and the owning Target its kind.
// Rules: rules/projects/projects.md — §§ 17, 19, 24, 25(2); rules/foundations/attributes.md — §§ 13, 27;
// rules/compiler/compiler_known_members.md — § 113B.
func TestRequestDecidesThePlan(t *testing.T) {
	source := filepath.Join(writeProject(t, map[string]string{".sec/sec.toml": planManifest, "main.sec": planSource}), "main.sec")
	for _, test := range []struct {
		arch, variant string
		width         uint16
		valid         bool
	}{{"amd64", "desktop", 64, true}, {"armv7", "board", 32, false}} {
		definition, found := platformtarget.Find(platformtarget.Target{OS: "linux", Arch: test.arch})
		if !found {
			t.Fatal("no target", test.arch)
		}
		request := ForSources([]string{source}, platformtarget.Target{OS: definition.OS, Arch: definition.Arch})
		plan, problems := request.ScalarPlan(definition)
		if len(problems) != 0 || plan.PointerWidthBits != test.width || request.SelectedVariant() != test.variant {
			t.Fatalf("%s: plan %+v, variant %q, %v", test.arch, plan, request.SelectedVariant(), problems)
		}
		program := parser.New(lexer.NewWithFile(planSource, source)).Parse().Program
		analyzer := sema.NewAnalyzerWithScalarPlan(plan)
		if problems := request.Configure(analyzer, program); len(problems) != 0 {
			t.Fatal(problems)
		}
		if errs := analyzer.Analyze(program); (len(errs) == 0) != test.valid {
			t.Errorf("%s: errors %v", test.arch, errs)
		}
		if snapshot, available := analyzer.BuildInfo(); !available || snapshot.VariantName != test.variant || snapshot.TargetName != "demo" {
			t.Errorf("%s: build info %+v", test.arch, snapshot)
		}
		if kind, owned := request.TargetKind(); !owned || kind != sema.ProgramTargetLibrary {
			t.Errorf("%s: kind %q", test.arch, kind)
		}
	}
}

// A rejected selection names the part of the plan it is in and never becomes a
// plan with defaults.
// Rules: rules/projects/projects.md — §§ 24, 48; rules/platform/target_profiles.md — § 41.
func TestRequestReportsProblemsByPart(t *testing.T) {
	definition, _ := platformtarget.Find(linux)
	request := Request{Platform: linux, Sources: []string{"main.sec"}, ManifestPath: "/demo/.sec/sec.toml", Manifest: planManifest + "\n[variant.desktop.allocation]\nmode = \"sometimes\"\n"}
	if plan, problems := request.ScalarPlan(definition); len(problems) != 1 || problems[0].Category != "manifest" || !strings.Contains(problems[0].Message, "sometimes") || plan.PointerWidthBits != 0 {
		t.Errorf("plan %+v, problems %v", plan, problems)
	}
	request.Manifest = strings.Replace(planManifest, "native = true", "native = 1.5", 1)
	if problems := request.Configure(sema.NewAnalyzer(), nil); len(problems) == 0 || problems[0].Category != "manifest" || !strings.Contains(problems[0].Message, "native") {
		t.Errorf("parameter problems %v", problems)
	}
	if problems := (Request{Platform: linux}).Configure(sema.NewAnalyzer(), nil); len(problems) != 0 {
		t.Errorf("no project: %v", problems)
	}
}
