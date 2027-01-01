package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

const fourVariants = `[project]
name = "sample"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[version]
major = 1
minor = 0
revision = 0
build = 0
format = "[major].[minor]"

[target.app]
kind = "command"
source = "app"
variants = ["linux-amd64", "linux-arm64", "linux-armv7", "windows-amd64"]

[variant.linux-amd64]
os = "linux"
arch = "amd64"

[variant.linux-arm64]
os = "linux"
arch = "arm64"

[variant.linux-armv7]
os = "linux"
arch = "armv7"

[variant.windows-amd64]
os = "windows"
arch = "amd64"
`

const fourVariantsSource = `module main

@target(os: "linux")
fn System() string { return "linux" }

@target(os: "windows")
fn System() string { return "windows" }

@target(arch: "armv7")
fn Narrow() int { return 1 }

fn main() int {
    let value: int := 3000000000
    discard System()
    return value % 2
}
`

// One Target built for four Variants has four plans. Each keeps its own widths,
// ABI, active source and diagnostics, whatever was analyzed before it.
// Rules: rules/platform/platform_model.md — §§ 3, 21–23, 26; rules/projects/projects.md — §§ 17–19.
func TestFourVariantsHaveFourPlans(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "app", "main.sec")
	for path, text := range map[string]string{filepath.Join(root, ".sec", "sec.toml"): fourVariants, source: fourVariantsSource} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		plan, abi, errors, functions string
		width                        uint16
	}
	analyze := func(os, arch string) result {
		t.Helper()
		target := CompilerTarget{OS: os, Arch: arch}
		definition, found := findTargetDefinition(target)
		if !found {
			t.Fatal("no target", target)
		}
		program := parser.New(lexer.NewWithFile(fourVariantsSource, source)).Parse().Program
		analyzer, problems := newPlanAnalyzer(program, target, definition, []string{source}, sema.AnalysisStandard)
		if len(problems) != 0 {
			t.Fatal(target, problems)
		}
		got := result{width: analyzer.ScalarPlanWidthBits(), plan: analyzer.PlanFingerprints().Plan, abi: analyzer.PlanFingerprints().ABI}
		for _, err := range analyzer.Analyze(program) {
			got.errors += err.Message + "\n"
		}
		for _, statement := range analyzer.ActiveProgram().Statements {
			got.functions += functionName(statement)
		}
		return got
	}
	variants := [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"linux", "armv7"}, {"windows", "amd64"}}
	first, plans := map[string]result{}, map[string]string{}
	for _, variant := range variants {
		name := variant[0] + "-" + variant[1]
		got := analyze(variant[0], variant[1])
		first[name] = got
		if other, taken := plans[got.plan]; taken || got.plan == "" {
			t.Errorf("%s has the plan of %q", name, other)
		}
		plans[got.plan] = name
		narrow := variant[1] == "armv7"
		if want := map[bool]uint16{true: 32, false: 64}[narrow]; got.width != want {
			t.Errorf("%s width = %d, want %d", name, got.width, want)
		}
		if strings.Contains(got.errors, "overflows int") != narrow || !narrow && got.errors != "" {
			t.Errorf("%s errors = %q", name, got.errors)
		}
		if strings.Contains(got.functions, "Narrow") != narrow || strings.Count(got.functions, "System") != 1 {
			t.Errorf("%s active source = %s", name, got.functions)
		}
	}
	if first["linux-amd64"].abi == first["windows-amd64"].abi {
		t.Error("Linux and Windows share one ABI")
	}
	for index := len(variants) - 1; index >= 0; index-- {
		name := variants[index][0] + "-" + variants[index][1]
		if again := analyze(variants[index][0], variants[index][1]); again != first[name] {
			t.Errorf("%s depends on what was analyzed before: %+v, then %+v", name, first[name], again)
		}
	}
}

// functionName is the name of a function declaration followed by a space, and
// empty for every other statement.
func functionName(statement ast.Statement) string {
	if function, ok := statement.(*ast.FunctionDeclaration); ok && function.Name != nil {
		return function.Name.Value + " "
	}
	return ""
}
