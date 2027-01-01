package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/compiler/planning"
	"sec/internal/platform/cbindingplan"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

func writeCBindingProject(t *testing.T, variants string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		".sec/sec.toml": "[project]\nname = \"demo\"\nuuid = '550e8400-e29b-41d4-a716-446655440000'\n\n" + variants,
		".sec/platform/c-bindings.toml": `schema_version = 1

[bindings]
id = "demo.hosted-c"
version = "1.0.0"
source_root = "sec/platform"

[modules]
common = ["c/common"]

[environments.linux-amd64-glibc]
os = "linux"
arch = "amd64"
abi = "gnu"
c_runtime = "glibc"
modules = ["c/linux/amd64"]
`,
		"sec/platform/c/common/common.sec":      "module common\n\n@cAlias(name: \"c::stddef::size_t\", target: c::uint)\n",
		"sec/platform/c/common/common_test.sec": "module common\n",
		"sec/platform/c/linux/amd64/amd64.sec":  "module amd64\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n",
		"app/app.sec":                           "module app\n",
	}
	for name, text := range files {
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

const glibcVariant = "[variant.linux-amd64]\nos = \"linux\"\narch = \"amd64\"\nabi = \"gnu\"\nc_runtime = \"glibc\"\n"

// MD-021 §§ 8.3, 8.5-8.7: the Variant's binding environment is resolved
// before Sema, its module sources are loaded with their layers, an explicit
// but incompatible selector fails closed and an unselected one stays empty.
func TestResolveCLICBindingPlan(t *testing.T) {
	linux, _ := parseCompilerTarget("linux-amd64")
	root := writeCBindingProject(t, glibcVariant+"c_bindings = { id = \"demo.hosted-c\", version = \"=1.0.0\" }\n")
	app := filepath.Join(root, "app", "app.sec")
	plan, problems := cliPlanRequest([]string{app}, linux).Bindings()
	if len(problems) != 0 || plan == nil || plan.Plan.Resolution.Environment != "linux-amd64-glibc" || len(plan.Programs) != 2 {
		t.Fatalf("plan = %+v, problems %v", plan, problems)
	}
	layers := map[string]sema.CBindingLayer{}
	for file, layer := range plan.Surface.Files {
		layers[filepath.Base(file)] = layer
	}
	if len(layers) != 2 || layers["common.sec"] != sema.CBindingCommon || layers["amd64.sec"] != sema.CBindingEnvironment {
		t.Fatalf("layers = %v", layers)
	}
	if plan.Surface.Identity != "demo.hosted-c@1.0.0/linux-amd64-glibc" {
		t.Fatalf("identity = %q", plan.Surface.Identity)
	}

	musl := writeCBindingProject(t, strings.Replace(glibcVariant, "glibc", "musl", 1)+"c_bindings = { id = \"demo.hosted-c\" }\n")
	if plan, problems := cliPlanRequest([]string{filepath.Join(musl, "app", "app.sec")}, linux).Bindings(); plan != nil || len(problems) != 1 || !strings.Contains(problems[0], "c-bindings.no-candidate") {
		t.Fatalf("incompatible selected = %+v %v", plan, problems)
	}
	unselected := writeCBindingProject(t, strings.Replace(glibcVariant, "glibc", "other-libc", 1))
	if plan, problems := cliPlanRequest([]string{filepath.Join(unselected, "app", "app.sec")}, linux).Bindings(); plan == nil || plan.Plan != nil || !strings.Contains(plan.Surface.Unresolved, "no compatible") || len(problems) != 0 {
		t.Fatalf("incompatible unselected = %+v %v", plan, problems)
	}
	implicit := writeCBindingProject(t, glibcVariant)
	if plan, problems := cliPlanRequest([]string{filepath.Join(implicit, "app", "app.sec")}, linux).Bindings(); plan == nil || plan.Plan != nil || !strings.Contains(plan.Surface.Unresolved, "demo.hosted-c@1.0.0/linux-amd64-glibc sec.hosted-c@1.0.0/linux-amd64-glibc") || len(problems) != 0 {
		t.Fatalf("two packages fit and none is selected = %+v %v", plan, problems)
	}
	windows, _ := parseCompilerTarget("windows-amd64")
	if plan, problems := cliPlanRequest([]string{app}, windows).Bindings(); plan != nil || len(problems) != 0 {
		t.Fatalf("no Variant for the target = %+v %v", plan, problems)
	}
	if err := os.RemoveAll(filepath.Join(root, "sec", "platform", "c", "linux")); err != nil {
		t.Fatal(err)
	}
	if plan, problems := cliPlanRequest([]string{app}, linux).Bindings(); plan != nil || len(problems) != 1 || !strings.Contains(problems[0], "c-bindings.missing-module") {
		t.Fatalf("missing module = %+v %v", plan, problems)
	}
}

// projects.md §§ 19-21: without a named Variant, only a unique os/arch
// match supplies the binding environment.
func TestUniqueVariantForTarget(t *testing.T) {
	linux, _ := parseCompilerTarget("linux-amd64")
	two := glibcVariant + "\n[variant.linux-amd64-musl]\nos = \"linux\"\narch = \"amd64\"\n"
	if name := cbindingplan.UniqueVariant(glibcVariant, linux); name != "linux-amd64" {
		t.Fatalf("unique = %q", name)
	}
	if name := cbindingplan.UniqueVariant(two, linux); name != "" {
		t.Fatalf("ambiguous = %q", name)
	}
}

// MD-139 §§ 2-5: a Variant's profile/allocation selection is validated
// before analysis; a valid baseline and an absent selection pass, a
// reclassifying profile and an unknown mode are reported.
func TestValidateCLIPlanSelection(t *testing.T) {
	linux, _ := parseCompilerTarget("linux-amd64")
	definition, _ := findTargetDefinition(linux)
	for _, test := range []struct {
		extra string
		want  string
	}{
		{"", ""},
		{"profile = \"hosted\"\n", ""},
		{"profile = \"baremetal\"\n", "would reclassify"},
		{"\n[variant.linux-amd64.allocation]\nmode = \"sometimes\"\n", "sometimes"},
	} {
		root := writeCBindingProject(t, glibcVariant+test.extra)
		_, rejected := cliScalarPlan(cliPlanRequest([]string{filepath.Join(root, "app", "app.sec")}, linux), definition)
		problems := problemTexts(rejected)
		if test.want == "" && len(problems) != 0 || test.want != "" && (len(problems) == 0 || !strings.Contains(strings.Join(problems, "\n"), test.want)) {
			t.Fatalf("%q: problems %v, want %q", test.extra, problems, test.want)
		}
	}
}

// MD-152 §2(4), §3(2): a strict manifest policy reaches Semantic IR and
// admits native emission when the closed program has proven zero demand.
func TestBoundedMemoryCLI(t *testing.T) {
	root := writeCBindingProject(t, `[version]
major = 0
minor = 1
revision = 0
build = 0
format = "[major].[minor].[revision].[build]"
`+glibcVariant+"\n[variant.linux-amd64.allocation]\nbounded_memory = \"strict\"\n")
	source := filepath.Join(root, "app", "app.sec")
	if err := os.WriteFile(source, []byte("module app\nfn Value(input: int) int { return input }\nfn main() int { return Value(42) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := runCLIForDiagnostics(t, "emit-ir", source, "--target", "linux-amd64", "-o", "-")
	if code != 0 || !strings.Contains(out, `bounded_memory "strict" provenance="variant.linux-amd64.allocation"`) {
		t.Fatalf("emit-ir exit %d: %s %s", code, out, stderr)
	}
	testsupport.RequireSecMLIROptPath(t)
	out, stderr, code = runCLIForDiagnostics(t, "emit-mlir", source, "--target", "linux-amd64", "-o", "-")
	if code != 0 || !strings.Contains(out, "llvm.call") {
		t.Fatalf("emit-mlir exit %d: %s %s", code, out, stderr)
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return
	}
	if _, err := exec.LookPath("clang"); err != nil {
		return
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, source); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("strict binary exit = %v, want 42", err)
	}
}

// problemTexts are the messages of plan problems.
// Rules: rules/tooling/diagnostics.md — § 18.
func problemTexts(problems []planning.Problem) []string {
	var messages []string
	for _, problem := range problems {
		messages = append(messages, problem.Message)
	}
	return messages
}
