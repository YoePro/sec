package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

func buildHeadroomSource(t *testing.T, body string) *Module {
	t.Helper()
	source := strings.Replace(epochAdvanceSource, "    arena.Reset()\n", body, 1)
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "armv7"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(source, "epoch.sec")).Parse()
	a := sema.NewAnalyzerWithScalarPlan(plan)
	a.AssumeAllocationPolicy("hosted")
	if errs := a.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := Build(parsed.Program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"epoch.sec"}, MaxPackage: 19})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	return module
}

func findArenaOps(module *Module, kind OpKind) []*Operation {
	var ops []*Operation
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for index := range block.Operations {
				if block.Operations[index].Kind == kind {
					ops = append(ops, &block.Operations[index])
				}
			}
		}
	}
	return ops
}

// A HasResetHeadroom read lowers to the read-only arena.has-reset-headroom
// observation: one bool, the owner's current state and epoch unchanged, the
// runtime predicate at the plan's full logical width (64 bits on a 32-bit
// target), and the proof identity the guarded Reset's proven-bounded advance
// cites (T19, T57 logical facts, T60).
// Rules: rules/memory/arena.md — § 132(4)-(5), § 132(11).
func TestArenaHasResetHeadroomLowersToObservation(t *testing.T) {
	module := buildHeadroomSource(t, "    if arena.HasResetHeadroom {\n        arena.Reset()\n    }\n")
	observations, resets := findArenaOps(module, OpArenaHasResetHeadroom), findArenaOps(module, OpArenaReset)
	if len(observations) != 1 || len(resets) != 1 {
		t.Fatalf("observations %d resets %d:\n%s", len(observations), len(resets), Format(module))
	}
	observation, reset := observations[0], resets[0]
	f := observation.Arena
	if f.StateBefore != f.StateAfter || f.EpochBefore != f.EpochAfter || f.EpochBefore != reset.Arena.EpochBefore || f.StateBefore != reset.Arena.StateBefore ||
		f.Headroom.Query != "runtime-predicate" || f.Headroom.LogicalEpochBits != 64 || observation.Backing.Transition != string(sema.BackingTransitionNone) {
		t.Fatalf("observation facts %+v %+v; reset %+v", f, observation.Backing, reset.Arena)
	}
	if reset.Arena.EpochAdvance.Form != string(sema.ArenaEpochAdvanceProvenBounded) || reset.Arena.EpochAdvance.Proof != f.Headroom.Proof {
		t.Fatalf("guarded Reset must cite the observation: %+v vs %q", reset.Arena.EpochAdvance, f.Headroom.Proof)
	}
	if text := Format(module); !strings.Contains(text, "arena.has-reset-headroom") || !strings.Contains(text, "headroom-query=runtime-predicate width=64 proof=\"has-reset-headroom@epoch.sec:") {
		t.Fatalf("printed observation:\n%s", text)
	}
}

// The verifier rejects a consumed proof that no dominating observation of the
// Reset's domain and epoch establishes (forged, other domain, crossed
// advance) and an observation that claims a transition (T59, T60).
// Rules: rules/memory/arena.md — § 132(11); MD-153 § 8(7).
func TestArenaHeadroomVerifierRejectsInconsistentFacts(t *testing.T) {
	for name, corrupt := range map[string]func(observation, reset *Operation){
		"forged proof":     func(_, reset *Operation) { reset.Arena.EpochAdvance.Proof = "has-reset-headroom@epoch.sec:99:1" },
		"other domain":     func(observation, _ *Operation) { observation.Backing.Domain += 100 },
		"crossed advance":  func(observation, _ *Operation) { observation.Arena.EpochBefore += 7; observation.Arena.EpochAfter += 7 },
		"state transition": func(observation, _ *Operation) { observation.Arena.StateAfter++ },
		"missing query":    func(observation, _ *Operation) { observation.Arena.Headroom.Query = "" },
		"missing storage":  func(observation, _ *Operation) { observation.Backing.Space = "" },
		"wrong origin":     func(observation, _ *Operation) { observation.Backing.Origin = "Automatic" },
		"movable backing":  func(observation, _ *Operation) { observation.Backing.Stability = "Movable" },
	} {
		t.Run(name, func(t *testing.T) {
			module := buildHeadroomSource(t, "    if arena.HasResetHeadroom {\n        arena.Reset()\n    }\n")
			corrupt(findArenaOps(module, OpArenaHasResetHeadroom)[0], findArenaOps(module, OpArenaReset)[0])
			if err := Verify(module); err == nil {
				t.Fatalf("%s accepted:\n%s", name, Format(module))
			}
		})
	}
}

// An unguarded Reset after an unrelated observation keeps the checked
// advance; the observation alone never makes it proven (T61).
// Rules: rules/memory/arena.md — § 132(6), § 132(11).
func TestArenaHeadroomObservationWithoutGuardKeepsCheckedReset(t *testing.T) {
	module := buildHeadroomSource(t, "    let seen := arena.HasResetHeadroom\n    arena.Reset()\n    discard seen\n")
	resets := findArenaOps(module, OpArenaReset)
	if len(findArenaOps(module, OpArenaHasResetHeadroom)) != 1 || len(resets) != 1 || resets[0].Arena.EpochAdvance.Form != string(sema.ArenaEpochAdvanceChecked) {
		t.Fatalf("unguarded Reset:\n%s", Format(module))
	}
}
