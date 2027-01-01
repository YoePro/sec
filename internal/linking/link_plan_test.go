package linking

import (
	"context"
	"debug/elf"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const hostTriple = "x86_64-pc-linux-gnu"
const armTriple = "aarch64-unknown-linux-gnu"

// planFixture is a small program made of C objects, described to the plan the
// way the compiler describes its Sec objects.
type planFixture struct {
	triple    string
	directory string
}

func newPlanFixture(t *testing.T, triple string) planFixture {
	t.Helper()
	if _, err := exec.LookPath("clang"); err != nil || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("needs clang on linux-amd64")
	}
	return planFixture{triple, t.TempDir()}
}

func (f planFixture) compile(t *testing.T, name, source string, flags ...string) string {
	t.Helper()
	input, output := filepath.Join(f.directory, name+".c"), filepath.Join(f.directory, name+".o")
	if err := os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	arguments := append([]string{"--no-default-config", "-target", f.triple, "-fPIC", "-ffreestanding", "-c", input, "-o", output}, flags...)
	if text, err := exec.Command("clang", arguments...).CombinedOutput(); err != nil {
		t.Fatal(string(text))
	}
	return output
}

func (f planFixture) environment(t *testing.T) LinkEnvironment {
	t.Helper()
	environment, err := ResolveLinkEnvironment(f.triple)
	if err != nil {
		t.Fatal(err)
	}
	return environment
}

// program has an entry object that calls a helper of a second object.
func (f planFixture) program(t *testing.T) LinkPlanRequest {
	t.Helper()
	environment := f.environment(t)
	toolchain, err := ResolveLinkToolchain(context.Background(), environment, ToolchainRequest{Driver: "clang", Origin: "test"})
	if err != nil {
		t.Fatal(err)
	}
	entry, helper, private := archiveTestSymbol(t, "entry").Native, archiveTestSymbol(t, "helper").Native, archiveTestSymbol(t, "private").Native
	return LinkPlanRequest{Environment: environment, Toolchain: toolchain, PlanID: "plan-1", Output: filepath.Join(f.directory, "program"), Objects: []SecObject{
		{Path: f.compile(t, "main", "extern int helper_symbol(int); extern void *malloc(unsigned long);\nstatic __attribute__((noinline)) int private_symbol(int x) { return helper_symbol(x) + (malloc(1) == 0); }\nint main(void) { return private_symbol(6); }"),
			Unit: "module:main", PlanID: "plan-1", Origin: "Sec module main",
			Symbols: []ObjectSymbol{{Name: "main", Symbol: entry, Linkage: LinkageGeneratedEntry, Description: "the program entry"},
				{Name: "private_symbol", Symbol: private, Linkage: LinkagePrivate, Local: true, Description: "main::Private()", Source: "main.sec:4:1"},
				{Name: "helper_symbol", Symbol: helper, Linkage: LinkageNativeLinkable, Description: "tools::Helper(int)", Source: "main.sec:9:5"}},
			Foreign:      []ForeignDeclaration{{Name: "malloc", Description: "main::Reserve()", Source: "main.sec:2:1"}},
			Dependencies: []ObjectDependency{{From: entry, To: private, Reason: "program entry"}, {From: private, To: helper, Reason: "call"}}},
		{Path: f.compile(t, "tools", "int helper_symbol(int x) { return x + 1; }"), Unit: "module:tools", PlanID: "plan-1", Origin: "Sec module tools",
			Symbols: []ObjectSymbol{{Name: "helper_symbol", Symbol: helper, Linkage: LinkageNativeLinkable, Description: "tools::Helper(int)", Source: "tools.sec:3:1"}}},
	}}
}

func mustPlan(t *testing.T, request LinkPlanRequest) LinkPlan {
	t.Helper()
	plan, err := BuildLinkPlan(request)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func wantFailure(t *testing.T, err error, class FailureClass, parts ...string) {
	t.Helper()
	var failure *Failure
	if !errors.As(err, &failure) || failure.Class != class {
		t.Fatalf("got %v, want %s", err, class)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("%q is missing in %v", part, err)
		}
	}
}

// The plan names every input, links, and the image fulfils it.
// Rules: rules/compiler/linking.md — §§ 3–7, 17, 37, 41, 50–51, 56, 62, 65.
func TestLinkPlanBuildsVerifiedProgram(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	request := fixture.program(t)
	plan := mustPlan(t, request)
	if err := plan.Link(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	run := exec.Command(request.Output)
	if _ = run.Run(); run.ProcessState.ExitCode() != 7 {
		t.Fatal(run.ProcessState)
	}
	var kinds []string
	for _, input := range plan.Inputs {
		if input.Digest == "" || input.Origin == "" || !filepath.IsAbs(input.Path) {
			t.Fatal("input without identity or origin", input)
		}
		kinds = append(kinds, input.Kind)
	}
	want := "GeneratedStartupObject GeneratedStartupObject GeneratedStartupObject SecObject SecObject StaticLibrary SharedLibrary StaticLibrary SharedLibrary GeneratedClosingObject GeneratedClosingObject"
	if strings.Join(kinds, " ") != want {
		t.Fatal(kinds)
	}
	for _, argument := range plan.Arguments() {
		if strings.HasPrefix(argument, "-L") || strings.HasPrefix(argument, "-l") {
			t.Fatal("the linker would search", argument)
		}
	}
	if !reflect.DeepEqual(plan.Imports, []string{"__libc_start_main", "malloc"}) || len(plan.Dependencies) != 1 || plan.Dependencies[0].Realization.LoaderIdentity != "libc.so.6" {
		t.Fatal(plan.Imports, plan.Dependencies)
	}
	report := plan.Report()
	if report.Fingerprint != plan.Fingerprint() || report.Driver.Origin != "test" || report.Linker.Version == "" || len(report.SearchPaths) == 0 || len(report.Roots) != 2 || report.LTO != "none" {
		t.Fatal(report)
	}
}

// Neither the order of the objects nor of what is said about them matters, and
// everything that can change the image changes the fingerprint.
// Rules: rules/compiler/linking.md — §§ 59, 61–62.
func TestLinkPlanIsDeterministic(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	request := fixture.program(t)
	plan := mustPlan(t, request)
	turned := request
	turned.Objects = []SecObject{request.Objects[1], request.Objects[0]}
	main := &turned.Objects[1]
	main.Symbols = []ObjectSymbol{main.Symbols[2], main.Symbols[0], main.Symbols[1]}
	main.Dependencies = []ObjectDependency{main.Dependencies[1], main.Dependencies[0]}
	if again := mustPlan(t, turned); again.Fingerprint() != plan.Fingerprint() || !reflect.DeepEqual(again.Arguments(), plan.Arguments()) || !reflect.DeepEqual(again.Report(), plan.Report()) {
		t.Fatal("the plan depends on input order")
	}
	moved := request
	moved.Output += "-elsewhere"
	if mustPlan(t, moved).Fingerprint() != plan.Fingerprint() {
		t.Fatal("the output path is part of the identity")
	}
	for name, change := range map[string]func(*LinkPlanRequest){
		"strip":   func(r *LinkPlanRequest) { r.Strip = true },
		"variant": func(r *LinkPlanRequest) { r.Variant = "other" },
		"linker":  func(r *LinkPlanRequest) { r.Toolchain.LinkerVersion += "+" },
		"driver":  func(r *LinkPlanRequest) { r.Toolchain.DriverVersion += "+" },
		"object": func(r *LinkPlanRequest) {
			r.Objects = append([]SecObject(nil), r.Objects...)
			r.Objects[1].Path = fixture.compile(t, "tools2", "int helper_symbol(int x) { return x + 2; }")
		},
	} {
		changed := request
		change(&changed)
		if mustPlan(t, changed).Fingerprint() == plan.Fingerprint() {
			t.Errorf("%s does not change the fingerprint", name)
		}
	}
}

// Errors that the plan can see never reach the linker.
// Rules: rules/compiler/linking.md — §§ 18–21, 23, 43, 51, 63–64.
func TestLinkPlanRejections(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	base := fixture.program(t)
	private, stranger := base.Objects[0].Symbols[1].Symbol, archiveTestSymbol(t, "stranger").Native
	change := func(edit func(*LinkPlanRequest)) error {
		request := base
		request.Objects = append([]SecObject(nil), base.Objects...)
		for index := range request.Objects {
			request.Objects[index].Symbols = append([]ObjectSymbol(nil), base.Objects[index].Symbols...)
		}
		edit(&request)
		_, err := BuildLinkPlan(request)
		return err
	}
	wantFailure(t, change(func(r *LinkPlanRequest) {
		r.Objects[1].Path = fixture.compile(t, "missing", "extern int no_such_function(void); int helper_symbol(int x) { return no_such_function(); }")
		r.Objects[1].Foreign = []ForeignDeclaration{{Name: "no_such_function", Description: "tools::Missing()", Source: "tools.sec:7:1"}}
	}), LinkResolutionFailure, "no_such_function", "tools::Missing() (tools.sec:7:1)", "used by tools::Helper(int) (tools.sec:3:1)")
	wantFailure(t, change(func(r *LinkPlanRequest) { r.Objects = r.Objects[:1] }), LinkResolutionFailure, "no object defines tools::Helper(int)")
	wantFailure(t, change(func(r *LinkPlanRequest) { r.Objects[1].Symbols[0].Symbol = stranger }), LinkResolutionFailure, "different ABI contracts", "main.sec:9:5", "tools.sec:3:1")
	wantFailure(t, change(func(r *LinkPlanRequest) { r.Objects[1].PlanID = "plan-0" }), ArtifactVerificationFailure, `"plan-0"`)
	wantFailure(t, change(func(r *LinkPlanRequest) {
		r.Objects[1].Path = fixture.compile(t, "unknown", "int helper_symbol(int x) { return x; } int stray(void) { return 1; }")
	}), ArtifactVerificationFailure, `"stray"`, "no canonical identity")
	wantFailure(t, change(func(r *LinkPlanRequest) {
		r.Objects[1].Path = planFixture{armTriple, fixture.directory}.compile(t, "arm", "int helper_symbol(int x) { return x; }")
	}), ArtifactVerificationFailure, "EM_AARCH64")
	wantFailure(t, change(func(r *LinkPlanRequest) {
		r.Requirements = []LinkRequirement{{ID: "shutdown", Kind: LinkRootShutdown, Symbol: stranger, Reason: "static destruction"}}
	}), LinkResolutionFailure, "static destruction")
	wantFailure(t, change(func(r *LinkPlanRequest) {
		r.Requirements = []LinkRequirement{{ID: "runtime", Kind: LinkRootRuntime, Facility: "scheduler", Reason: "a spawned task"}}
	}), LinkResolutionFailure, "a spawned task", "scheduler")
	wantFailure(t, change(func(r *LinkPlanRequest) {
		r.Objects = append(r.Objects, SecObject{Path: fixture.compile(t, "twice", "int helper_symbol(int x) { return x; }"), Unit: "module:twice", PlanID: "plan-1", Symbols: r.Objects[1].Symbols})
	}), LinkResolutionFailure)
	if err := change(func(r *LinkPlanRequest) {
		r.Requirements = []LinkRequirement{{ID: "vector", Kind: LinkRootPlatform, Symbol: private, Reason: "the machine jumps here at reset"}}
	}); err != nil {
		t.Fatal(err)
	}
}

// Generated code may only call the allocator that the plan is bound to. A
// program's own declaration of the same function is its own affair.
// Rules: rules/platform/target_profiles.md — § 41A(4), (9).
func TestLinkPlanChecksTheAllocator(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	base := fixture.program(t)
	library, _ := base.Environment.facility(base.Environment.CLibrary)
	bound := AllocatorBinding{Identity: "sec.test-heap.v1", Allocate: "malloc", Release: "free", Library: library.File}
	build := func(binding AllocatorBinding, declared bool, helper string) error {
		request := base
		request.Allocator = binding
		request.Objects = append([]SecObject(nil), base.Objects...)
		if !declared {
			request.Objects[0].Foreign = nil
		}
		if helper != "" {
			request.Objects[1].Path = fixture.compile(t, helper, "extern void *"+helper+"(unsigned long, unsigned long); int helper_symbol(int x) { return "+helper+"(8, x) == 0; }")
		}
		_, err := BuildLinkPlan(request)
		return err
	}
	if err := build(bound, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := build(AllocatorBinding{}, true, ""); err != nil {
		t.Fatal(err)
	}
	wantFailure(t, build(AllocatorBinding{}, false, ""), LinkResolutionFailure, "Sec module main", "no qualified allocation provider", hostTriple)
	wantFailure(t, build(bound, false, "calloc"), ArtifactVerificationFailure, "Sec module tools", `"calloc"`, bound.Identity)
	other := bound
	other.Library = "libother.so.1"
	wantFailure(t, build(other, false, ""), LinkResolutionFailure, other.Library, library.File)
}

// A platform root keeps code that nothing calls, and the image is checked for
// it.
// Rules: rules/compiler/linking.md — §§ 43–45, 51.
func TestLinkPlanKeepsPlatformRoots(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	request := fixture.program(t)
	vector := archiveTestSymbol(t, "vector").Native
	source := "int helper_symbol(int x) { return x + 1; } __attribute__((used)) static int vector_symbol(void) { return 3; }"
	request.Objects[1].Path = fixture.compile(t, "vector", source)
	request.Objects[1].Symbols = append(request.Objects[1].Symbols, ObjectSymbol{Name: "vector_symbol", Symbol: vector, Linkage: LinkagePlatformRequired, Local: true, Description: "the reset vector"})
	loose := mustPlan(t, request)
	request.Requirements = []LinkRequirement{{ID: "platform:reset", Kind: LinkRootPlatform, Symbol: vector, Reason: "the machine starts here"}}
	plan := mustPlan(t, request)
	if err := plan.Link(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	request.Objects[1].Path = fixture.compile(t, "novector", "int helper_symbol(int x) { return x + 1; }")
	without := filepath.Join(fixture.directory, "without")
	fixture.link(t, plan, without, func(arguments []string) []string {
		for index, argument := range arguments {
			if strings.HasSuffix(argument, "vector.o") {
				arguments[index] = request.Objects[1].Path
			}
		}
		return arguments
	})
	if err := plan.VerifyArtifact(without); err == nil || !strings.Contains(err.Error(), "the reset vector") {
		t.Fatal(err)
	}
	if err := loose.VerifyArtifact(without); err != nil {
		t.Fatal("unused private code is required", err)
	}
}

// link runs the plan's command with a change the plan did not ask for.
func (f planFixture) link(t *testing.T, plan LinkPlan, output string, change func([]string) []string) {
	t.Helper()
	command := exec.Command(plan.request.Toolchain.Driver, append(change(plan.Arguments()), "-o", output)...)
	if text, err := command.CombinedOutput(); err != nil {
		t.Fatal(string(text))
	}
}

// The linker's success proves nothing: each wrong image below links.
// Rules: rules/compiler/linking.md — §§ 50–51, 54, 57, 64.3.
func TestArtifactVerificationFindsWrongImages(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	plan := mustPlan(t, fixture.program(t))
	add := func(extra ...string) func([]string) []string {
		return func(arguments []string) []string { return append(arguments, extra...) }
	}
	swap := func(from, to string) func([]string) []string {
		return func(arguments []string) []string {
			for index := range arguments {
				if arguments[index] == from {
					arguments[index] = to
				}
			}
			return arguments
		}
	}
	other := fixture.compile(t, "other", "extern int puts(const char *); int helper_symbol(int x) { return puts(\"\") + x; }")
	for name, test := range map[string]struct {
		change func([]string) []string
		want   string
	}{
		"as planned":        {add(), ""},
		"another entry":     {add("-Wl,-e,main"), "does not start at _start"},
		"stripped":          {add("-Wl,--strip-all"), ""},
		"library path":      {add("-Wl,-rpath,/opt/lib"), "search path"},
		"another loader":    {add("-Wl,--dynamic-linker=/lib/other.so"), "dynamic loader"},
		"unplanned import":  {swap(plan.Inputs[4].Path, other), `"puts"`},
		"unplanned library": {add("-Wl,--no-as-needed", fixture.sharedLibrary(t)), "libextra.so"},
		"shared library":    {swap("-pie", "-shared"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "image")
			fixture.link(t, plan, output, test.change)
			err := plan.VerifyArtifact(output)
			if fine := name == "as planned"; fine != (err == nil) || err != nil && !strings.Contains(err.Error(), test.want) {
				t.Fatal(err)
			}
		})
	}
}

func (f planFixture) sharedLibrary(t *testing.T) string {
	t.Helper()
	output := filepath.Join(f.directory, "libextra.so")
	if text, err := exec.Command("clang", "-target", f.triple, "-shared", "-nostdlib", "-Wl,-soname,libextra.so", f.compile(t, "extra", "int extra(void) { return 1; }"), "-o", output).CombinedOutput(); err != nil {
		t.Fatal(string(text))
	}
	return output
}

// A stripped image is accepted only when stripping was asked for.
// Rules: rules/compiler/linking.md — §§ 48, 51.
func TestLinkPlanStrips(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	request := fixture.program(t)
	request.Strip = true
	plan := mustPlan(t, request)
	if err := plan.Link(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	unstripped := filepath.Join(fixture.directory, "unstripped")
	fixture.link(t, plan, unstripped, func(arguments []string) []string {
		kept := arguments[:0]
		for _, argument := range arguments {
			if argument != "-Wl,--strip-all" {
				kept = append(kept, argument)
			}
		}
		return kept
	})
	if err := plan.VerifyArtifact(unstripped); err == nil {
		t.Fatal("an unstripped image was accepted")
	}
}

// Code the machine has no instruction for comes from the environment's own
// archive, member by member.
// Rules: rules/compiler/linking.md — §§ 26–27, 56.
func TestLinkPlanSelectsArchiveMembers(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	request := fixture.program(t)
	request.Objects[1].Path = fixture.compile(t, "divide", "int helper_symbol(int x) { volatile unsigned __int128 a = 14, b = 2; return (int)(a / b); }")
	plan := mustPlan(t, request)
	if len(plan.Resolution.Selection.Members) == 0 || plan.Resolution.Selection.Members[0].Archive != "compiler-support" {
		t.Fatal(plan.Resolution.Selection)
	}
	if err := plan.Link(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(mustPlan(t, fixture.program(t)).Resolution.Selection.Members) != 0 {
		t.Fatal("an unused member was selected")
	}
}

// Variables and files the host happens to have change neither the plan nor the
// image.
// Rules: rules/compiler/linking.md — §§ 53–54, 60, 66.
func TestHostStateDoesNotReachTheLink(t *testing.T) {
	fixture := newPlanFixture(t, hostTriple)
	request := fixture.program(t)
	plan := mustPlan(t, request)
	decoys := t.TempDir()
	for _, name := range []string{"Scrt1.o", "crti.o", "libc.so.6", "libc.so", "libgcc.a"} {
		if err := os.WriteFile(filepath.Join(decoys, name), []byte("decoy"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"LIBRARY_PATH", "LD_RUN_PATH", "LD_LIBRARY_PATH", "COMPILER_PATH", "GCC_EXEC_PREFIX", "CPATH"} {
		t.Setenv(name, decoys)
	}
	t.Chdir(decoys)
	toolchain, err := ResolveLinkToolchain(context.Background(), request.Environment, ToolchainRequest{Driver: "clang", Origin: "test"})
	if err != nil {
		t.Fatal(err)
	}
	request.Toolchain = toolchain
	again := mustPlan(t, request)
	if again.Fingerprint() != plan.Fingerprint() || !reflect.DeepEqual(again.Arguments(), plan.Arguments()) {
		t.Fatal("host state changed the plan")
	}
	if err := again.Link(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
}

// crossDriver is a clang whose target files and linker come from one directory,
// as a cross toolchain's do.
func crossDriver(t *testing.T, directories ...string) string {
	t.Helper()
	linker, err := exec.LookPath("ld.lld")
	if err != nil {
		t.Skip("lld unavailable")
	}
	driver := filepath.Join(t.TempDir(), "clang")
	script := "#!/bin/sh\nfor argument do\n  case \"$argument\" in\n  -print-prog-name=ld) echo '" + linker + "'; exit ;;\n  -print-search-dirs) echo 'libraries: =" + strings.Join(directories, ":") + "'; exit ;;\n  esac\ndone\nexec clang \"$@\"\n"
	if err := os.WriteFile(driver, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return driver
}

// A cross build takes everything from the target's own toolchain. The host's
// linker and files are refused, also when they come first in a search.
// Rules: rules/compiler/linking.md — §§ 4, 52–56, 66.
func TestCrossLinkUsesOnlyTheTargetsToolchain(t *testing.T) {
	fixture := newPlanFixture(t, armTriple)
	environment := fixture.environment(t)
	if _, err := ResolveLinkToolchain(context.Background(), environment, ToolchainRequest{Driver: "clang", Origin: "test"}); err == nil {
		t.Skip("the host has an arm64 toolchain")
	} else {
		wantFailure(t, err, ToolchainInvocationFailure)
	}
	host := newPlanFixture(t, hostTriple)
	hostTools, err := ResolveLinkToolchain(context.Background(), host.environment(t), ToolchainRequest{Driver: "clang", Origin: "test"})
	if err != nil {
		t.Fatal(err)
	}
	// The host's own files under the target's names.
	mixed, sysroot := t.TempDir(), t.TempDir()
	for _, facility := range hostTools.Facilities {
		data, err := os.ReadFile(facility.Path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mixed, facility.File), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, err = ResolveLinkToolchain(context.Background(), environment, ToolchainRequest{Driver: crossDriver(t, mixed), Origin: "test"})
	wantFailure(t, err, ToolchainInvocationFailure, "Scrt1.o", "EM_X86_64")

	fixture.sysroot(t, sysroot)
	toolchain, err := ResolveLinkToolchain(context.Background(), environment, ToolchainRequest{Driver: crossDriver(t, mixed, sysroot), Origin: "test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, facility := range toolchain.Facilities {
		if filepath.Dir(facility.Path) != sysroot {
			t.Fatal("a host file was chosen", facility.Path)
		}
	}
	request := host.program(t)
	request.Environment, request.Toolchain, request.Output = environment, toolchain, filepath.Join(fixture.directory, "program")
	_, err = BuildLinkPlan(request)
	wantFailure(t, err, ArtifactVerificationFailure, "EM_X86_64")
	request.Objects[0].Path = fixture.compile(t, "main", "extern int helper_symbol(int); extern void *malloc(unsigned long); int main(void) { return helper_symbol(6) + (malloc(1) == 0); }")
	request.Objects[1].Path = fixture.compile(t, "tools", "int helper_symbol(int x) { return x + 1; }")
	plan := mustPlan(t, request)
	if err := plan.Link(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	image, err := elf.Open(request.Output)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	if image.Machine != elf.EM_AARCH64 {
		t.Fatal(image.Machine)
	}
}

// sysroot writes the smallest set of target files an environment needs.
func (f planFixture) sysroot(t *testing.T, directory string) {
	t.Helper()
	place := func(name, source string) {
		data, err := os.ReadFile(f.compile(t, "sysroot", source))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	place("Scrt1.o", "extern int main(void); extern int __libc_start_main(int (*)(void)); void _start(void) { __libc_start_main(main); }")
	for _, name := range []string{"crti.o", "crtbeginS.o", "crtendS.o", "crtn.o"} {
		place(name, "")
	}
	for name, source := range map[string]string{"libc.so.6": "int __libc_start_main(int (*m)(void)) { return m(); } void *malloc(unsigned long n) { return 0; }", "ld-linux-aarch64.so.1": "void *__tls_get_addr(void *p) { return p; }"} {
		if text, err := exec.Command("clang", "-target", f.triple, "-shared", "-nostdlib", "-fuse-ld=lld", "-Wl,-soname,"+name, f.compile(t, "library", source), "-o", filepath.Join(directory, name)).CombinedOutput(); err != nil {
			t.Fatal(string(text))
		}
	}
	for _, name := range []string{"libgcc.a", "libc_nonshared.a"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("!<arch>\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// A target without an environment is an error, not a guess from the host.
// Rules: rules/compiler/linking.md — §§ 4, 52–53, 64.1, 66.
func TestLinkEnvironmentAndToolchainRejections(t *testing.T) {
	for _, triple := range []string{"", "x86_64-pc-windows-msvc", "arm64-apple-macosx11.0.0", "riscv64-unknown-linux-gnu", "x86_64-unknown-linux-musl"} {
		if _, err := ResolveLinkEnvironment(triple); err == nil {
			t.Error("no error for", triple)
		}
	}
	fixture := newPlanFixture(t, hostTriple)
	environment := fixture.environment(t)
	resolve := func(driver string) error {
		_, err := ResolveLinkToolchain(context.Background(), environment, ToolchainRequest{Driver: driver, Origin: "test"})
		return err
	}
	wantFailure(t, resolve(filepath.Join(fixture.directory, "missing")), ToolchainInvocationFailure, "not found")
	script := func(text string) string {
		path := filepath.Join(t.TempDir(), "clang")
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+text+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	wantFailure(t, resolve(script("echo 'gcc 15'")), ToolchainInvocationFailure, "clang is required")
	other := script("echo 'GNU ld 2.0'; echo '   elf_i386'")
	wantFailure(t, resolve(script("case \"$*\" in *prog-name*) echo '"+other+"';; *) exec clang \"$@\";; esac")), ToolchainInvocationFailure, "does not link elf_x86_64")
	wantFailure(t, resolve(crossDriver(t, t.TempDir())), ToolchainInvocationFailure, "Scrt1.o", "none of the toolchain's library directories")
	if _, err := BuildLinkPlan(LinkPlanRequest{Environment: environment}); err == nil {
		t.Fatal("a plan without a toolchain")
	}
}
