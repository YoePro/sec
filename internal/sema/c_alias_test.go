package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

type cAliasSource struct {
	file, text string
	layer      CBindingLayer // zero: not a binding file
}

func analyzeCAliasSources(t *testing.T, sources ...cAliasSource) (*Analyzer, []Error) {
	t.Helper()
	program := &ast.Program{}
	surface := CBindingSurface{Identity: "sec.test@1.0.0/linux-amd64-glibc", Files: map[string]CBindingLayer{}}
	for _, source := range sources {
		p := parser.New(lexer.NewWithFile(source.text, source.file))
		result := p.Parse()
		if result.HasErrors {
			t.Fatalf("parse %s: %v", source.file, p.Errors())
		}
		program.Statements = append(program.Statements, result.Program.Statements...)
		if source.layer != 0 {
			surface.Files[source.file] = source.layer
		}
	}
	model := layout.CModelSysVX8664
	analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: model.PointerWidthBits, CABI: model})
	analyzer.SetCBindingSurface(surface)
	return analyzer, analyzer.Analyze(program)
}

const cAliasUser = `module main

extern "C" fn Allocate(size: c::stddef::size_t) RawPtr[c::char]

fn Use(n: uint64) void {
    let size: c::stddef::size_t := 16
    let text: c::example::pointer := unsafe Allocate(size)
    discard text
    discard n
}
`

// MD-021 §§ 3, 8.6: a selected binding module's aliases are transparent:
// a use resolves to the target type itself, in declarations and extern
// signatures, and no nominal identity is introduced.
func TestCAliasResolvesTransparently(t *testing.T) {
	analyzer, errs := analyzeCAliasSources(t,
		cAliasSource{"bindings/common/stddef.sec", "module common\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n@cAlias(name: \"c::example::pointer\", target: RawPtr[c::char])\n", CBindingCommon},
		cAliasSource{"main.sec", cAliasUser, 0},
	)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	facts := analyzer.CAliasFacts()
	if len(facts) != 2 || facts[0].Name != "c::example::pointer" || facts[0].Target.Kind != RawPtrType ||
		facts[1].Name != "c::stddef::size_t" || facts[1].Target.Name != "c::ulong" || facts[1].Layer != CBindingCommon {
		t.Fatalf("facts = %+v", facts)
	}
	// Transparency: the alias is c::ulong, so a Sec integer still needs an
	// explicit conversion exactly as for c::ulong.
	_, errs = analyzeCAliasSources(t,
		cAliasSource{"bindings/common/stddef.sec", "module common\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n", CBindingCommon},
		cAliasSource{"main.sec", "module main\n\nfn Use(n: uint64) void {\n    let size: c::stddef::size_t := n\n    discard size\n}\n", 0},
	)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "cannot initialize c::ulong with uint64") {
		t.Fatalf("transparent identity: %v", errs)
	}
}

// MD-021 § 8.6(2): one environment definition specializes one common
// definition; chains resolve after specialization.
func TestCAliasEnvironmentSpecializesCommon(t *testing.T) {
	analyzer, errs := analyzeCAliasSources(t,
		cAliasSource{"bindings/common/types.sec", "module common\n\n@cAlias(name: \"c::stddef::size_t\", target: c::uint)\n@cAlias(name: \"c::stddef::ssize_t\", target: c::stddef::ptrdiff_t)\n", CBindingCommon},
		cAliasSource{"bindings/amd64/types.sec", "module amd64\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n@cAlias(name: \"c::stddef::ptrdiff_t\", target: c::long)\n", CBindingEnvironment},
	)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	got := map[string]string{}
	for _, fact := range analyzer.CAliasFacts() {
		got[fact.Name] = fact.Target.Name + "/" + fact.Layer.String()
	}
	want := map[string]string{"c::stddef::size_t": "c::ulong/environment", "c::stddef::ptrdiff_t": "c::long/environment", "c::stddef::ssize_t": "c::long/common"}
	for name, target := range want {
		if got[name] != target {
			t.Fatalf("%s = %q, want %q (all %v)", name, got[name], target, got)
		}
	}
}

// MD-021 §§ 3(4), 8.6(2)-(4) and attributes.md § 95(1): every rejection
// carries its own registered diagnostic.
func TestCAliasRejections(t *testing.T) {
	cases := []struct {
		name    string
		sources []cAliasSource
		id      string
		message string
	}{
		{"outside binding module", []cAliasSource{{"main.sec", "module main\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n", 0}},
			diagnostics.CAliasOutsideBindingModule, "not in a module of the selected C binding environment"},
		{"fundamental name", []cAliasSource{{"b/common.sec", "module common\n\n@cAlias(name: \"c::int\", target: c::long)\n", CBindingCommon}},
			diagnostics.CAliasInvalidName, "compiler-owned fundamental C namespace"},
		{"not c::", []cAliasSource{{"b/common.sec", "module common\n\n@cAlias(name: \"stddef::size_t\", target: c::long)\n", CBindingCommon}},
			diagnostics.CAliasInvalidName, "must start with c::"},
		{"bad segment", []cAliasSource{{"b/common.sec", "module common\n\n@cAlias(name: \"c::std def::x\", target: c::long)\n", CBindingCommon}},
			diagnostics.CAliasInvalidName, "non-identifier segment"},
		{"same-layer duplicate", []cAliasSource{
			{"b/one.sec", "module common\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n", CBindingCommon},
			{"b/two.sec", "module common\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n", CBindingCommon}},
			diagnostics.CAliasDuplicate, "declared twice on the common layer"},
		{"environment duplicate", []cAliasSource{
			{"b/one.sec", "module amd64\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n@cAlias(name: \"c::stddef::size_t\", target: c::uint)\n", CBindingEnvironment}},
			diagnostics.CAliasDuplicate, "declared twice on the environment layer"},
		{"cycle", []cAliasSource{{"b/common.sec", "module common\n\n@cAlias(name: \"c::a::x\", target: c::a::y)\n@cAlias(name: \"c::a::y\", target: c::a::x)\n", CBindingCommon}},
			diagnostics.CAliasCycle, "circular alias chain"},
		{"illegal target", []cAliasSource{{"b/common.sec", "module common\n\n@cAlias(name: \"c::a::text\", target: string)\n", CBindingCommon}},
			diagnostics.CAliasIllegalTarget, "cannot cross a C ABI boundary"},
		{"unknown target", []cAliasSource{{"b/common.sec", "module common\n\n@cAlias(name: \"c::a::x\", target: c::a::missing)\n", CBindingCommon}},
			diagnostics.ForeignUnresolvedCBindingType, "no C binding environment defines it"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, errs := analyzeCAliasSources(t, test.sources...)
			for _, err := range errs {
				if err.ID == test.id && strings.Contains(err.Message, test.message) {
					return
				}
			}
			t.Fatalf("want %s %q, got %v", test.id, test.message, errs)
		})
	}
}

// ffi.md § 56(2): without a selected environment every binding name stays
// S1078, and a use of an alias that failed reports no dependent error.
func TestCAliasWithoutSurfaceKeepsS1078(t *testing.T) {
	_, errs := analyzeCAliasSources(t, cAliasSource{"main.sec", "module main\n\nfn Use() void {\n    let size: c::stddef::size_t := 1\n    discard size\n}\n", 0})
	if len(errs) != 1 || errs[0].ID != diagnostics.ForeignUnresolvedCBindingType {
		t.Fatalf("errors = %v", errs)
	}
	_, errs = analyzeCAliasSources(t,
		cAliasSource{"b/common.sec", "module common\n\n@cAlias(name: \"c::a::text\", target: string)\n", CBindingCommon},
		cAliasSource{"main.sec", "module main\n\nfn Use() void {\n    let t: c::a::text := \"x\"\n    discard t\n}\n", 0})
	if len(errs) != 1 || errs[0].ID != diagnostics.CAliasIllegalTarget {
		t.Fatalf("dependent errors after a failed alias: %v", errs)
	}
}

// An alias names C structs, unions, enums, an incomplete struct and a function
// pointer as it names a scalar: the use is the target type itself.
// Rules: rules/platform/ffi.md — §§ 15–24, 56(3); MD-021 correction §§ 3(4), 8.6(4).
func TestCAliasTargetsForeignData(t *testing.T) {
	const binding = `module common

extern "C" type FileStatus struct { size: c::long, mode: c::uint bit[12], }
extern "C" type Value union { whole: c::int, real: c::double, }
extern "C" type Kind enum { File = 1, Directory = 2, }
extern "C" type Directory struct
extern "C" type Entry struct { length: c::int, name: c::flex[c::char], }

@cAlias(name: "c::posix::stat", target: FileStatus)
@cAlias(name: "c::posix::sigval", target: Value)
@cAlias(name: "c::posix::kind", target: Kind)
@cAlias(name: "c::posix::DIR", target: Directory)
@cAlias(name: "c::posix::dirent", target: Entry)
@cAlias(name: "c::posix::handler", target: c::fn(c::int) void)
`
	const user = `module main

extern "C" fn Status(kind: c::posix::kind, value: c::posix::sigval) c::posix::stat
extern "C" fn Open(handler: c::posix::handler) RawPtr[c::posix::DIR]
extern "C" fn Read(directory: ref mut c::posix::DIR) RawPtr[c::posix::dirent]
extern "C" type Pair struct { status: c::posix::stat, handler: c::posix::handler, }

fn Mode(pair: Pair) c::uint {
    return pair.status.mode
}

fn First(entry: ref c::posix::dirent) c::char {
    unsafe {
        return entry.name.Ptr.Read()
    }
}
`
	analyzer, errs := analyzeCAliasSources(t, cAliasSource{"bindings/common/posix.sec", binding, CBindingCommon}, cAliasSource{"main.sec", user, 0})
	for _, err := range errs {
		if !strings.Contains(err.Message, "is never used") {
			t.Errorf("unexpected error: %s %s:%d", err.Message, err.File, err.Line)
		}
	}
	want := map[string]string{"c::posix::stat": "FileStatus", "c::posix::sigval": "Value", "c::posix::kind": "Kind", "c::posix::DIR": "Directory", "c::posix::dirent": "Entry"}
	for _, fact := range analyzer.CAliasFacts() {
		if name := want[fact.Name]; name != "" && (fact.Target.Name != name || fact.Target.ForeignABI != "C") {
			t.Errorf("%s = %+v", fact.Name, fact.Target)
		}
	}
	// A place that the target cannot take is refused through the alias too.
	for source, message := range map[string]string{
		"extern \"C\" fn Bad(directory: c::posix::DIR) void":                      "incomplete C struct",
		"extern \"C\" fn Bad(entry: c::posix::dirent) void":                       "used only through its address",
		"extern \"C\" type Bad struct { entry: c::posix::dirent, }":               "used only through its address",
		"fn Bad(a: c::posix::sigval, b: c::posix::sigval) bool { return a == b }": "cannot compare Value and Value",
	} {
		_, errs := analyzeCAliasSources(t, cAliasSource{"bindings/common/posix.sec", binding, CBindingCommon}, cAliasSource{"main.sec", "module main\n\n" + source + "\n", 0})
		found := false
		for _, err := range errs {
			found = found || strings.Contains(err.Message, message)
		}
		if !found {
			t.Errorf("%s: %v, want %q", source, errs, message)
		}
	}
}

// Rules: rules/platform/ffi.md — § 56(3); rules/memory/layout.md — § 25(1).
func TestCAliasKeepsLayoutCyclesVisible(t *testing.T) {
	const source = `module common

extern "C" type Node struct { value: c::int, next: %s, }

@cAlias(name: "c::list::node", target: Node)
`
	for next, cyclic := range map[string]bool{"c::list::node": true, "c::list::node[2]": true, "RawPtr[c::list::node]": false} {
		_, errs := analyzeCAliasSources(t, cAliasSource{"bindings/common/list.sec", fmt.Sprintf(source, next), CBindingCommon})
		found := false
		for _, err := range errs {
			found = found || strings.Contains(err.Message, "Node") && !strings.Contains(err.Message, "is never used")
		}
		if found != cyclic {
			t.Errorf("next: %s: %v, want a layout cycle %t", next, errs, cyclic)
		}
	}
}

// A result computed for one binding surface is stale for another: the
// surface's fingerprint is part of the layout, ABI and plan identities, in
// the analyzer itself and in one rebuilt from its configuration.
// Rules: MD-021 correction § 8.8(3); rules/platform/platform_model.md — § 23.
func TestCBindingSurfaceJoinsPlanFingerprints(t *testing.T) {
	plan := layout.ResolvedScalarPlan{PointerWidthBits: 64, CABI: layout.CModelSysVX8664}
	with := func(fingerprint string) *Analyzer {
		analyzer := NewAnalyzerWithScalarPlan(plan)
		analyzer.SetCBindingSurface(CBindingSurface{Identity: "sec.test@1.0.0/linux", Fingerprint: fingerprint})
		return analyzer
	}
	none, first, second := plan.Fingerprints(), with("a").PlanFingerprints(), with("b").PlanFingerprints()
	if with("").PlanFingerprints() != none {
		t.Error("a plan without an environment changed identity")
	}
	for _, pair := range [][2]layout.PlanFingerprints{{none, first}, {first, second}} {
		if pair[0].Plan == pair[1].Plan || pair[0].ABI == pair[1].ABI || pair[0].Layout == pair[1].Layout {
			t.Errorf("one identity for two surfaces: %+v", pair)
		}
		if pair[0].Memory != pair[1].Memory || pair[0].Link != pair[1].Link {
			t.Errorf("an unrelated domain changed: %+v", pair)
		}
	}
	analyzer := with("a")
	if analyzer.freshConfiguredAnalyzer().PlanFingerprints() != first {
		t.Error("the rebuilt analyzer lost the binding surface")
	}
	analyzer.SetCBindingSurface(CBindingSurface{Fingerprint: "b"})
	if analyzer.PlanFingerprints() != second {
		t.Error("the replaced surface is still part of the identity")
	}
}

// An alias converts like the type it names, in the ordinary, checked and
// pointer forms.
// Rules: rules/platform/ffi.md — §§ 8, 56(3).
func TestCAliasConversions(t *testing.T) {
	const binding = "module common\n\n@cAlias(name: \"c::stddef::size_t\", target: c::ulong)\n@cAlias(name: \"c::posix::fd\", target: c::int)\n@cAlias(name: \"c::posix::text\", target: RawPtr[c::char])\n"
	for source, message := range map[string]string{
		"fn F(n: uint32) c::stddef::size_t { return c::stddef::size_t(n) }":                       "",
		"fn F(n: int64) Result[c::posix::fd, ConversionError] { return Ok(try c::posix::fd(n)) }": "",
		"fn F(p: RawPtr[byte]) c::posix::text { unsafe { return c::posix::text(p) } }":            "",
		"fn F(n: int64) c::posix::fd { return c::posix::fd(n) }":                                  "requires try",
		"fn F(n: int64) void { discard c::posix::unknown(n) }":                                    "unknown function or type c::posix::unknown",
		"fn F(a: c::posix::fd) void { discard c::posix::fd(a, a) }":                               "expects 1 argument",
	} {
		_, errs := analyzeCAliasSources(t, cAliasSource{"bindings/common/common.sec", binding, CBindingCommon}, cAliasSource{"main.sec", "module main\n\n" + source + "\n", 0})
		var messages []string
		for _, err := range errs {
			if err.Severity == "" || err.Severity == "error" {
				messages = append(messages, err.Message)
			}
		}
		if message == "" && len(messages) != 0 || message != "" && !strings.Contains(strings.Join(messages, "\n"), message) {
			t.Errorf("%s: %q, want %q", source, messages, message)
		}
	}
}

// Without an environment S1078 says why none was selected.
// Rules: MD-021 correction § 8.5(2); rules/platform/ffi.md — § 56(6).
func TestUnresolvedCBindingNamesTheReason(t *testing.T) {
	p := parser.New(lexer.NewWithFile("module main\n\nfn F(n: c::stddef::size_t) void { discard n }\n", "main.sec"))
	analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64, CABI: layout.CModelSysVX8664})
	analyzer.SetCBindingSurface(CBindingSurface{Unresolved: "variant demo matches several C binding environments"})
	errs := analyzer.Analyze(p.Parse().Program)
	if len(errs) != 1 || errs[0].ID != diagnostics.ForeignUnresolvedCBindingType || !strings.Contains(errs[0].Message, "variant demo matches several") {
		t.Fatalf("errors = %v", errs)
	}
}
