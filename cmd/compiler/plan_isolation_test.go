package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// TestCompilerPlanIsolationCache alternates real target plans through one shared
// cache, including same-width LP64/LLP64 and a 32-bit target. Cold answers and
// independent size/ABI oracles prevent a mutually consistent polluted cache from
// passing. Only a repeated exact plan may hit. Physical facts come from the
// selected registry plan, never the Go host's word size or C ABI.
// Rules: rules/compiler/compiler_testing.md §49; rules/memory/layout.md §§26,43;
// rules/platform/abi.md §19; rules/platform/target_profiles.md §40.
func TestCompilerPlanIsolationCache(t *testing.T) {
	cache := layout.NewLayoutCache()
	seen := map[string]bool{}
	for _, c := range []struct {
		target        string
		pointer, long uint16
	}{
		{"linux-amd64", 64, 64}, {"windows-amd64", 64, 32}, {"linux-arm64", 64, 64}, {"linux-armv7", 32, 32},
		{"windows-amd64", 64, 32}, {"linux-amd64", 64, 64},
	} {
		target, ok := parseCompilerTarget(c.target)
		if !ok {
			t.Fatal(c.target)
		}
		definition, ok := findTargetDefinition(target)
		if !ok {
			t.Fatal(c.target)
		}
		plan, err := definition.scalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		if plan.PointerWidthBits != c.pointer || plan.CABI.LongBits != c.long || plan.TargetOS != target.OS || plan.Profile != "hosted" {
			t.Fatalf("host/ABI leaked into %s: %+v", c.target, plan)
		}
		before := cache.Hits()
		shared, err := layout.NewResolverWithCache(plan, plan.Alignments, cache)
		if err != nil {
			t.Fatal(err)
		}
		cold, err := layout.NewResolver(plan, plan.Alignments)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range []struct {
			requirement layout.LayoutRequirement
			size        int64
		}{
			{layout.LayoutRequirement{TypeIdentity: "main::Word", Kind: layout.LayoutScalar, Scalar: layout.ScalarSigned, TargetSized: true}, int64(c.pointer / 8)},
			{layout.LayoutRequirement{TypeIdentity: "main::CLong", Kind: layout.LayoutScalar, Scalar: layout.ScalarSigned, WidthBits: plan.CABI.LongBits}, int64(c.long / 8)},
		} {
			got, want := shared.Resolve(r.requirement), cold.Resolve(r.requirement)
			if !got.Complete() || got.SizeBytes.Int64() != r.size || !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: cache/host pollution: %+v versus %+v", c.target, got, want)
			}
		}
		hit := cache.Hits() > before
		if hit != seen[c.target] {
			t.Fatalf("%s incompatible reuse or missing warm hit: %v", c.target, hit)
		}
		seen[c.target] = true
	}
}

// TestCompilerPlanIsolationDiagnostics reanalyzes identical source in one process
// under different C ABIs. The same source location must fail only on LLP64 and
// produce the same diagnostic again after a successful LP64 analysis.
// Rules: rules/compiler/compiler_testing.md §§19,49;
// rules/platform/ffi.md §§5,8; rules/platform/abi.md §19.
func TestCompilerPlanIsolationDiagnostics(t *testing.T) {
	file := "../../testdata/compiler_testing/plan_isolation/abi/wide.sec"
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var previous []sema.Error
	for _, name := range []string{"linux-amd64", "windows-amd64", "linux-arm64", "linux-amd64", "windows-amd64"} {
		target, ok := parseCompilerTarget(name)
		if !ok {
			t.Fatal(name)
		}
		definition, _ := findTargetDefinition(target)
		plan, err := definition.scalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(string(source), file))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := sema.NewAnalyzerWithScalarPlan(plan)
		diagnostics := a.Analyze(program)
		if name != "windows-amd64" {
			if len(diagnostics) != 0 {
				t.Fatal(name, diagnostics)
			}
			continue
		}
		if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Message, "overflows c::long") || diagnostics[0].Line != 4 {
			t.Fatalf("lost ABI diagnostic: %+v", diagnostics)
		}
		if previous != nil && !reflect.DeepEqual(previous, diagnostics) {
			t.Fatal("another plan contaminated diagnostics")
		}
		previous = diagnostics
	}
}

// TestCompilerPlanIsolationArtifacts builds interacting project Variants with
// real lowering/linking, then emits cross-target LLVM between native rebuilds.
// Independent exits, separate artifact identities, exact target triples and
// byte-preservation prove the selected plan reaches the artifact and cannot
// overwrite its siblings. Cross-target artifacts are emitted, never run on the host.
// Rules: rules/compiler/compiler_testing.md §§24–25,47,49;
// rules/projects/projects.md §§29–34; rules/platform/platform_model.md §15.
func TestCompilerPlanIsolationArtifacts(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native variant execution requires linux-amd64")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	root, manifest, _ := buildCLIProject(t)
	source, err := os.ReadFile("../../testdata/compiler_testing/plan_isolation/variant.sec")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "worker", "main.sec"), source, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestLexerCLIProcess$", "--"}, args...)...)
		command.Dir = root
		command.Env = append(os.Environ(), "SEC_LEXER_CLI_TEST_PROCESS=1")
		if data, err := command.CombinedOutput(); err != nil {
			t.Fatalf("plan invocation %v: %v context=%v\n%s", args, err, ctx.Err(), data)
		}
	}
	retained := map[string][]byte{}
	identity := regexp.MustCompile(`artifact ([0-9a-f]{64})`)
	build := func(number int) {
		t.Helper()
		run("build", "worker", "--keep-llvm")
		ids := map[string]bool{}
		for _, variant := range []string{"first", "second"} {
			base := filepath.Join(root, "bin", "worker", variant, "debug", "worker")
			data, err := os.ReadFile(base + ".ll")
			if err != nil {
				t.Fatal(err)
			}
			match := identity.FindSubmatch(data)
			if len(match) != 2 || ids[string(match[1])] {
				t.Fatal("Variant artifact identities collided", variant)
			}
			ids[string(match[1])] = true
			if number == 12 && reflect.DeepEqual(retained[base+".ll"], data) {
				t.Fatal("old invocation artifact reused")
			}
			retained[base+".ll"] = data
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = exec.CommandContext(ctx, base).Run()
			cancel()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != number {
				t.Fatalf("%s selected wrong plan/version: %v", variant, err)
			}
		}
	}
	build(11)
	portable, err := filepath.Abs("../../testdata/compiler_testing/plan_isolation/portable/main.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ target, triple string }{{"linux-arm64", "aarch64-unknown-linux-gnu"}, {"linux-amd64", "x86_64-pc-linux-gnu"}, {"linux-arm64", "aarch64-unknown-linux-gnu"}} {
		artifact := filepath.Join(root, c.target+".ll")
		run("emit-llvm", portable, "--target", c.target, "-o", artifact)
		data, err := os.ReadFile(artifact)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `target triple = "`+c.triple+`"`) {
			t.Fatalf("host triple leaked into %s:\n%s", c.target, data)
		}
		for path, want := range retained {
			got, err := os.ReadFile(path)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal("cross emission overwrote Variant artifact", path, err)
			}
		}
	}
	// Cross emission support must not silently authorize host linking/execution.
	blocked := filepath.Join(root, "must-not-link-arm64")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLexerCLIProcess$", "--", "build", portable, "--target", "linux-arm64", "-o", blocked)
	command.Dir = root
	command.Env = append(os.Environ(), "SEC_LEXER_CLI_TEST_PROCESS=1")
	data, failure := command.CombinedOutput()
	deadlineFailure := ctx.Err()
	cancel()
	var rejected *exec.ExitError
	if deadlineFailure != nil || !errors.As(failure, &rejected) || rejected.ExitCode() <= 0 || !strings.Contains(string(data), "linux-arm64") || !strings.Contains(string(data), "link") {
		t.Fatalf("unsupported cross linking did not fail for its capability: %v %s", failure, data)
	}
	if _, err := os.Stat(blocked); !os.IsNotExist(err) {
		t.Fatal("cross linking published a host/fallback artifact", err)
	}
	for path, want := range retained {
		got, err := os.ReadFile(path)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("failed cross linking damaged a Variant artifact", err)
		}
	}
	build(12)
	if data, err := os.ReadFile(manifest); err != nil || !strings.Contains(string(data), "build=12") {
		t.Fatal("cross emission changed invocation/version scope", err)
	}
}
