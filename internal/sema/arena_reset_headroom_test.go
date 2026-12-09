package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// arenaHeadroomSource wraps body in a function owning a borrowed Arena.
func arenaHeadroomSource(body string) string {
	return "module main\n\nfn Helper() void {\n}\n\nfn Use() void {\n    let mut buffer: byte[64]\n    let mut arena := Arena.FromBuffer(ref mut buffer[..])\n" + body + "}\n\nfn main() int {\n    Use()\n    return 0\n}\n"
}

type headroomOutcome struct {
	errors     []Error
	forms      map[int]ArenaEpochAdvanceForm
	proofs     map[int]string
	advisories map[int]bool
	analyzer   *Analyzer
}

func analyzeArenaHeadroom(t *testing.T, source string, rules diagnostics.RulePolicy) headroomOutcome {
	t.Helper()
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(source, "headroom.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzerWithScalarPlan(plan)
	if rules != nil {
		a.SetDiagnosticRules(rules)
	}
	out := headroomOutcome{errors: a.Analyze(program), forms: map[int]ArenaEpochAdvanceForm{}, proofs: map[int]string{}, advisories: map[int]bool{}, analyzer: a}
	for _, reset := range arenaResetPlans(a) {
		out.forms[reset.Source.Line] = reset.EpochAdvance.Form
		out.proofs[reset.Source.Line] = reset.EpochAdvance.Proof
	}
	for _, warning := range append(a.Warnings(), out.errors...) {
		if warning.ID == diagnostics.ArenaResetHeadroomUnproven {
			out.advisories[warning.Line] = true
		}
	}
	return out
}

// lineOf finds the 1-based line of the n-th (1-based) occurrence of needle.
func lineOf(t *testing.T, source, needle string, n int) int {
	t.Helper()
	offset := 0
	for i := 0; i < n; i++ {
		index := strings.Index(source[offset:], needle)
		if index < 0 {
			t.Fatalf("missing occurrence %d of %q", n, needle)
		}
		offset += index + len(needle)
	}
	return strings.Count(source[:offset], "\n") + 1
}

// The member is a get-only bool readable through owners and shared or
// exclusive references; assignment, a call form and a read after Release are
// rejected by the ordinary rules (T01-T07).
// Rules: rules/memory/arena.md — § 132(1)-(3).
func TestArenaHasResetHeadroomMemberContract(t *testing.T) {
	valid := "module main\n\nfn Shared(arena: ref Arena) bool {\n    return arena.HasResetHeadroom\n}\n\nfn Exclusive(arena: ref mut Arena) bool {\n    return arena.HasResetHeadroom\n}\n\nfn Owner() bool {\n    let mut buffer: byte[8]\n    let arena := Arena.FromBuffer(ref mut buffer[..])\n    let can: bool := arena.HasResetHeadroom\n    return can && arena.HasResetHeadroom\n}\n\nfn main() int {\n    return 0\n}\n"
	if out := analyzeArenaHeadroom(t, valid, nil); len(out.errors) != 0 {
		t.Fatal(out.errors)
	}
	if member, ok := compilerKnownMember(builtinType("Arena"), "HasResetHeadroom", false); !ok || member.Kind != CompilerKnownProperty || member.Result.Kind != BoolType || member.AllocationBehavior != AllocationFree || len(member.Effects) != 0 {
		t.Fatalf("HasResetHeadroom registry entry: %+v %v", member, ok)
	}
	for name, body := range map[string]string{
		"assignment":    "    arena.HasResetHeadroom = true\n",
		"call form":     "    let can := arena.HasResetHeadroom()\n",
		"after release": "    arena.Release()\n    let can := arena.HasResetHeadroom\n",
	} {
		if out := analyzeArenaHeadroom(t, arenaHeadroomSource(body), nil); len(out.errors) == 0 {
			t.Fatalf("%s must be rejected", name)
		}
	}
}

// A true observation of the same domain at the same epoch state proves the
// guarded Reset: it gets the proven-bounded form with the observation's
// provenance, keeps no exhaustion panic and gets no A2013 advice; an
// unguarded Reset stays checked with the advice (T21, T23, T24, T26, T27, T30,
// T47, T48).
// Rules: rules/memory/arena.md — § 132(6)-(9).
func TestArenaResetHeadroomGuardsProveReset(t *testing.T) {
	for name, body := range map[string]string{
		"direct guard":          "    if arena.HasResetHeadroom {\n        arena.Reset()\n    }\n",
		"immutable binding":     "    let can := arena.HasResetHeadroom\n    if can {\n        arena.Reset()\n    }\n",
		"negated early return":  "    if !arena.HasResetHeadroom {\n        return\n    }\n    arena.Reset()\n",
		"conjunction":           "    let ready := true\n    if ready && arena.HasResetHeadroom {\n        arena.Reset()\n    }\n",
		"fresh guard per reset": "    if arena.HasResetHeadroom {\n        arena.Reset()\n    }\n    if arena.HasResetHeadroom {\n        arena.Reset()\n    }\n",
		"guard inside loop":     "    let mut i: uint := 0\n    while i < 3 {\n        if arena.HasResetHeadroom {\n            arena.Reset()\n        }\n        i = i + 1\n    }\n",
		"allocation between":    "    if arena.HasResetHeadroom {\n        let value := arena.New[int]()\n        discard value\n        arena.Reset()\n    }\n",
		"guard inside defer":    "    defer {\n        if arena.HasResetHeadroom {\n            arena.Reset()\n        }\n    }\n",
	} {
		t.Run(name, func(t *testing.T) {
			source := arenaHeadroomSource(body)
			out := analyzeArenaHeadroom(t, source, nil)
			if len(out.errors) != 0 {
				t.Fatal(out.errors)
			}
			if len(out.forms) == 0 {
				t.Fatal("no Reset plan")
			}
			for line, form := range out.forms {
				if form != ArenaEpochAdvanceProvenBounded || !strings.HasPrefix(out.proofs[line], "has-reset-headroom@headroom.sec:") || out.advisories[line] {
					t.Fatalf("line %d: form %q proof %q advisory %v", line, form, out.proofs[line], out.advisories[line])
				}
			}
			summary := out.analyzer.CallGraph().EffectSummary(callGraphNodeIDByName(t, out.analyzer.CallGraph(), "Use"))
			for _, effect := range summary.DirectEffects {
				if effect.Kind == EffectMayPanicArenaEpochExhaustion {
					t.Fatalf("proven Reset keeps the exhaustion panic: %+v", summary)
				}
			}
		})
	}
}

// Without a valid observation the Reset stays checked, keeps MayPanic and
// gets the advice: no guard, a second Reset after one observation, a guard
// outside a loop, an intervening call, another domain's observation, the
// false edge (T22, T25, T28, T31, T33, T45-T48).
// Rules: rules/memory/arena.md — § 132(6)-(9).
func TestArenaResetHeadroomUnprovenResets(t *testing.T) {
	for name, tc := range map[string]struct {
		body   string
		needle string
		n      int
	}{
		"no guard":           {"    arena.Reset()\n", "arena.Reset()", 1},
		"second reset":       {"    if arena.HasResetHeadroom {\n        arena.Reset()\n        arena.Reset()\n    }\n", "arena.Reset()", 2},
		"guard outside loop": {"    let mut i: uint := 0\n    if arena.HasResetHeadroom {\n        while i < 3 {\n            arena.Reset()\n            i = i + 1\n        }\n    }\n", "arena.Reset()", 1},
		"intervening call":   {"    if arena.HasResetHeadroom {\n        Helper()\n        arena.Reset()\n    }\n", "arena.Reset()", 1},
		"other domain":       {"    let mut other: byte[8]\n    let mut second := Arena.FromBuffer(ref mut other[..])\n    if second.HasResetHeadroom {\n        arena.Reset()\n    }\n", "arena.Reset()", 1},
		"false edge":         {"    if arena.HasResetHeadroom {\n    } else {\n        arena.Reset()\n    }\n", "arena.Reset()", 1},
		"stored then reset":  {"    let can := arena.HasResetHeadroom\n    arena.Reset()\n    if can {\n        arena.Reset()\n    }\n", "arena.Reset()", 2},
		// A defer body runs at cleanup time: an observation where it
		// registered proves nothing there (defer.md § 24; § 132(7)).
		"guard outside defer": {"    if arena.HasResetHeadroom {\n        defer {\n            arena.Reset()\n        }\n    }\n", "arena.Reset()", 1},
	} {
		t.Run(name, func(t *testing.T) {
			source := arenaHeadroomSource(tc.body)
			out := analyzeArenaHeadroom(t, source, nil)
			if len(out.errors) != 0 {
				t.Fatal(out.errors)
			}
			line := lineOf(t, source, tc.needle, tc.n)
			if out.forms[line] != ArenaEpochAdvanceChecked || out.proofs[line] != "" || !out.advisories[line] {
				t.Fatalf("line %d: form %q proof %q advisory %v (forms %v)", line, out.forms[line], out.proofs[line], out.advisories[line], out.forms)
			}
			summary := out.analyzer.CallGraph().EffectSummary(callGraphNodeIDByName(t, out.analyzer.CallGraph(), "Use"))
			if !summary.MayPanic {
				t.Fatalf("unproven Reset must keep MayPanic: %+v", summary)
			}
		})
	}
}

// @noPanic accepts a guarded Reset and still rejects an unguarded one; a
// proof reached through a ref mut Arena parameter uses the referenced domain
// (T38, T39, T06).
// Rules: rules/memory/arena.md — § 132(8); rules/analysis/effect_analysis.md — § 23(6A).
func TestArenaResetHeadroomNoPanic(t *testing.T) {
	guarded := "module main\n\n@noPanic\nfn Cycle(arena: ref mut Arena) void {\n    if arena.HasResetHeadroom {\n        arena.Reset()\n    }\n}\n\nfn main() int {\n    return 0\n}\n"
	if out := analyzeArenaHeadroom(t, guarded, nil); len(out.errors) != 0 {
		t.Fatalf("guarded Reset under @noPanic: %v", out.errors)
	}
	unguarded := strings.Replace(guarded, "    if arena.HasResetHeadroom {\n        arena.Reset()\n    }\n", "    arena.Reset()\n", 1)
	out := analyzeArenaHeadroom(t, unguarded, nil)
	joined := ""
	for _, err := range out.errors {
		joined += err.Message + "\n"
	}
	if !strings.Contains(joined, "arena-epoch-exhaustion") || !strings.Contains(joined, "@noPanic") {
		t.Fatalf("unguarded Reset under @noPanic must fail: %v", out.errors)
	}
}

// A2013 is a registered configurable advisory: off removes it, error makes
// the analysis fail with the same identity, and promotion never changes the
// Reset plan (T52, T53, T55).
// Rules: rules/tooling/diagnostics.md — §§ 18, 31B.
func TestArenaResetHeadroomAdvisoryPolicy(t *testing.T) {
	definition, ok := diagnostics.Lookup(diagnostics.ArenaResetHeadroomUnproven)
	if !ok || definition.Name != "arena.reset-headroom-unproven" || definition.DefaultSeverity != diagnostics.SeverityInformation || definition.Mandatory {
		t.Fatalf("A2013 registry entry: %+v %v", definition, ok)
	}
	source := arenaHeadroomSource("    arena.Reset()\n")
	line := lineOf(t, source, "arena.Reset()", 1)
	if out := analyzeArenaHeadroom(t, source, diagnostics.RulePolicy{"arena.reset-headroom-unproven": "off"}); len(out.advisories) != 0 || len(out.errors) != 0 || out.forms[line] != ArenaEpochAdvanceChecked {
		t.Fatalf("off: %+v", out)
	}
	out := analyzeArenaHeadroom(t, source, diagnostics.RulePolicy{"arena.reset-headroom-unproven": "error"})
	if len(out.errors) != 1 || out.errors[0].ID != diagnostics.ArenaResetHeadroomUnproven || out.forms[line] != ArenaEpochAdvanceChecked {
		t.Fatalf("error: %v", out.errors)
	}
	count := 0
	for _, warning := range analyzeArenaHeadroom(t, source, nil).analyzer.Warnings() {
		if warning.ID == diagnostics.ArenaResetHeadroomUnproven {
			count++
			if warning.Severity != diagnostics.SeverityInformation || !strings.Contains(warning.Help, "Check HasResetHeadroom before Reset()") || !strings.Contains(warning.Help, "64 bits") {
				t.Fatalf("advisory shape: %+v", warning)
			}
		}
	}
	if count != 1 {
		t.Fatalf("want one deduplicated advisory, got %d", count)
	}
}
