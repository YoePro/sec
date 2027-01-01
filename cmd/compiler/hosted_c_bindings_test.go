package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/compiler/planning"
	"sec/internal/platform/cbindingplan"
	"sec/internal/platform/cbindings"
	"sec/internal/sema"
)

// hostedCEnvironments reads the package sec.hosted-c the compiler ships.
func hostedCEnvironments(t *testing.T) *cbindings.Package {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(cbindingplan.DistributedDirectory), "sec.hosted-c", "1.0.0", cbindingplan.PackageFile))
	if err != nil {
		t.Fatal(err)
	}
	pkg, problems := cbindings.Parse(string(data))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	return pkg
}

// hostedCAliases resolves one environment the way a build of a Variant does
// and returns the C scalar each alias stands for.
func hostedCAliases(t *testing.T, environment cbindings.Environment) map[string]string {
	t.Helper()
	root := t.TempDir()
	version := ""
	if environment.CRuntimeVersions != "" {
		version = "c_runtime_version = \"" + strings.TrimPrefix(environment.CRuntimeVersions, ">=") + "\"\n"
	}
	manifest := fmt.Sprintf("[project]\nname = \"demo\"\nuuid = '550e8400-e29b-41d4-a716-446655440000'\n\n[variant.it]\nos = %q\narch = %q\nabi = %q\nc_runtime = %q\n%sc_bindings = { id = \"sec.hosted-c\" }\n",
		environment.OS, environment.Arch, environment.ABI, environment.CRuntime, version)
	if err := os.MkdirAll(filepath.Join(root, ".sec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	target, ok := parseCompilerTarget(environment.OS + "-" + environment.Arch)
	definition, known := findTargetDefinition(target)
	if !ok || !known {
		t.Fatalf("%s names no target of the compiler", environment.Name)
	}
	if definition.ABI != environment.ABI {
		t.Errorf("abi %q, but the target's is %q", environment.ABI, definition.ABI)
	}
	plan, problems := cbindingplan.Resolve(root, "it", target)
	if plan == nil || len(problems) != 0 {
		t.Fatalf("no plan: %v", problems)
	}
	if plan.Resolution.Environment != environment.Name || plan.Resolution.Origin != "compiler" {
		t.Errorf("selected %s from %s", plan.Resolution.Environment, plan.Resolution.Origin)
	}
	program := &ast.Program{}
	for _, file := range plan.Files {
		source, _ := parseSourceFileWithDiagnostics(file.Path)
		if source.Program == nil || len(source.Errors) != 0 {
			t.Fatalf("%s: %v", file.Path, source.Errors)
		}
		program.Statements = append(program.Statements, source.Program.Statements...)
	}
	scalars, err := definition.scalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyzer := sema.NewAnalyzerWithScalarPlan(scalars)
	analyzer.SetCBindingSurface(planning.BindingSurface(plan))
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatalf("the package does not analyze: %v", errs)
	}
	aliases := map[string]string{}
	for _, fact := range analyzer.CAliasFacts() {
		aliases[fact.Name] = fact.Target.Name
	}
	return aliases
}

// cSpelling is the C spelling of a fundamental c:: scalar.
var cSpelling = map[string]string{
	"c::schar": "signed char", "c::uchar": "unsigned char", "c::short": "short", "c::ushort": "unsigned short", "c::int": "int", "c::uint": "unsigned int",
	"c::long": "long", "c::ulong": "unsigned long", "c::long_long": "long long", "c::ulong_long": "unsigned long long",
}

// Every environment of sec.hosted-c resolves and analyzes for its target, and
// the types C fixes per platform are the ones clang uses for that platform.
// Rules: rules/platform/ffi.md — §§ 6, 56(9); MD-021 correction §§ 8.2(1), 9(2).
func TestHostedCBindingsMatchTheCCompiler(t *testing.T) {
	clang, clangErr := exec.LookPath("clang")
	predefined := map[string]string{
		"c::stddef::size_t": "__SIZE_TYPE__", "c::stddef::ptrdiff_t": "__PTRDIFF_TYPE__", "c::wchar::wchar_t": "__WCHAR_TYPE__", "c::wchar::wint_t": "__WINT_TYPE__",
		"c::stdint::int64_t": "__INT64_TYPE__", "c::stdint::uint64_t": "__UINT64_TYPE__", "c::stdint::intmax_t": "__INTMAX_TYPE__", "c::stdint::uintmax_t": "__UINTMAX_TYPE__",
		"c::stdint::intptr_t": "__INTPTR_TYPE__", "c::stdint::uintptr_t": "__UINTPTR_TYPE__", "c::stdint::int8_t": "__INT8_TYPE__", "c::stdint::uint8_t": "__UINT8_TYPE__",
		"c::stdint::int16_t": "__INT16_TYPE__", "c::stdint::uint16_t": "__UINT16_TYPE__", "c::stdint::int32_t": "__INT32_TYPE__", "c::stdint::uint32_t": "__UINT32_TYPE__",
	}
	pkg := hostedCEnvironments(t)
	if len(pkg.Environments) == 0 {
		t.Fatal("the package has no environment")
	}
	for _, name := range pkg.EnvironmentNames() {
		environment := pkg.Environments[name]
		t.Run(name, func(t *testing.T) {
			aliases := hostedCAliases(t, environment)
			names := []string{"c::time::time_t", "c::time::clock_t", "c::signal::sig_atomic_t"}
			if environment.OS != "windows" {
				for _, posix := range []string{"ssize_t", "off_t", "pid_t", "uid_t", "gid_t", "id_t", "mode_t", "dev_t", "ino_t", "nlink_t", "blksize_t", "blkcnt_t", "socklen_t", "sa_family_t", "nfds_t"} {
					names = append(names, "c::posix::"+posix)
				}
			}
			for alias := range predefined {
				names = append(names, alias)
			}
			for _, alias := range names {
				if aliases[alias] == "" {
					t.Errorf("no %s", alias)
				}
			}
			if clangErr != nil {
				t.Skip("clang unavailable")
			}
			target, _ := parseCompilerTarget(environment.OS + "-" + environment.Arch)
			definition, _ := findTargetDefinition(target)
			var source strings.Builder
			for alias, macro := range predefined {
				fmt.Fprintf(&source, "_Static_assert(__builtin_types_compatible_p(%s, %s), \"%s\");\n", macro, cSpelling[aliases[alias]], alias)
			}
			checkCSource(t, clang, source.String(), "--target="+definition.LLVMTriple)
		})
	}
}

// The environment of this computer agrees with its own C headers, every alias
// included.
// Rules: rules/platform/ffi.md — §§ 6, 56(9).
func TestHostedCBindingsMatchTheHostHeaders(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil || runtime.GOOS != "linux" {
		t.Skip("needs clang and the headers of glibc")
	}
	environment, ok := hostedCEnvironments(t).Environments["linux-"+runtime.GOARCH+"-glibc"]
	if !ok {
		t.Skip("no environment for this computer")
	}
	source := "#include <features.h>\n#ifndef __GLIBC__\n#error not glibc\n#endif\n"
	if exec.Command(clang, "-fsyntax-only", "-x", "c", "-include", "features.h", "/dev/null").Run() != nil {
		t.Skip("no C headers")
	}
	for _, header := range []string{"stddef", "stdint", "signal", "wchar", "time", "sys/types", "sys/socket", "sys/time", "unistd", "poll", "netinet/in"} {
		source += "#include <" + header + ".h>\n"
	}
	var lines []string
	for alias, target := range hostedCAliases(t, environment) {
		name := alias[strings.LastIndex(alias, ":")+1:]
		lines = append(lines, fmt.Sprintf("_Static_assert(__builtin_types_compatible_p(%s, %s), \"%s\");\n", name, cSpelling[target], alias))
	}
	sort.Strings(lines)
	checkCSource(t, clang, source+strings.Join(lines, ""))
}

// checkCSource lets the C compiler judge the static assertions of source.
func checkCSource(t *testing.T, clang, source string, arguments ...string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "check.c")
	if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(clang, append(arguments, "-std=gnu11", "-fsyntax-only", file)...).CombinedOutput(); err != nil {
		t.Errorf("the C compiler disagrees: %v\n%s", err, output)
	}
}
