package sema

import (
	"math/big"
	"os"
	"sec/internal/ast"
	"sec/internal/lexer"
	"strings"
	"testing"
)

// TestDeferProofIsolation distinguishes registration-time continuation from
// future cleanup and keeps fresh body-local guards usable.
// Rules: rules/control-flow/defer.md — §§9,24,26,29;
// rules/errors/panic.md — §§15.6,15.8.
func TestDeferProofIsolation(t *testing.T) {
	for _, name := range []string{"valid", "invalid", "body_invalid"} {
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile("../../testdata/control_flow/defer_flow_isolation/" + name + ".sec")
			if err != nil {
				t.Fatal(err)
			}
			a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
			if name == "valid" {
				if len(errors) != 0 {
					t.Fatal(errors)
				}
				if len(a.resolvedDeferPlans) != 5 {
					t.Fatalf("plans = %d, want 5", len(a.resolvedDeferPlans))
				}
			} else if name == "body_invalid" {
				if len(errors) != 1 || !strings.Contains(errors[0].Message, "unknownCleanup") || len(a.resolvedDeferPlans) != 0 {
					t.Fatalf("rejected cleanup leaked state or published a plan: %v", errors)
				}
			} else {
				if len(errors) != 2 || !strings.Contains(errors[0].Message, "noPanic") || !strings.Contains(errors[1].Message, "noPanic") {
					t.Fatalf("errors = %v", errors)
				}
			}
		})
	}
}

// TestDeferAuxiliaryDomainsRestore verifies that even rejected cleanup analysis
// cannot mutate registration-time proof versions, loop replay or move origins.
// Source-keyed resolved facts are intentionally outside this rollback boundary.
// Rules: rules/control-flow/defer.md — §§9,24,29;
// rules/memory/copy_move.md — §29(2).
func TestDeferAuxiliaryDomainsRestore(t *testing.T) {
	a := NewAnalyzer()
	a.symbols = newSymbolTable()
	a.symbols.set("mutable", Symbol{Name: "mutable", Mutable: true})
	a.constInts = map[string]*big.Int{"mutable": big.NewInt(9), "fixed": big.NewInt(2)}
	a.conditionBindingVersions = map[string]uint64{"mutable": 7}
	a.conditionProofBarrier, a.arrayIndexMutationEpoch, a.arenaHeadroomBarrier = 11, 12, 13
	a.activeConditionFacts = []activeConditionFact{{epoch: 12}}
	a.deferFactBase = 1
	a.firstIterationConsts = map[string]*big.Int{"mutable": big.NewInt(9)}
	a.firstIterationDepth = 4
	key := sourceTokenKey{Line: 3}
	a.nestedCallableWrites = map[sourceTokenKey][]nestedCallableWrite{key: {{Known: true}}}
	root := PlaceRootID(1)
	original := &ast.Identifier{Value: "original"}
	a.incomingMoves = map[PlaceRootID]ast.Expression{root: original}
	a.activeCollectionIterations = []activeCollectionIteration{{}}
	a.activeIterationDependencies = []activeIterationDependency{{}}
	a.loopBreakFrames = []loopBreakFrame{{}}
	a.loopBackedgePlaces = map[string]bool{"mutable": true}
	a.loopStarts = []lexer.Token{{Line: 2}}
	restore := a.isolateDeferredFlowState()
	if len(a.activeConditionFacts) != 0 || a.deferFactBase != 0 || len(a.firstIterationConsts) != 0 || len(a.activeCollectionIterations) != 0 || len(a.activeIterationDependencies) != 0 || len(a.loopBreakFrames) != 0 || len(a.loopBackedgePlaces) != 0 || len(a.loopStarts) != 0 {
		t.Fatal("enclosing execution context leaked into cleanup")
	}
	if _, exists := a.constInts["mutable"]; exists || a.constInts["fixed"].Int64() != 2 {
		t.Fatal("cleanup used mutable registration value or lost immutable constant")
	}
	a.conditionBindingVersions["mutable"]++
	a.conditionBindingVersions["new"] = 1
	a.conditionProofBarrier++
	a.arrayIndexMutationEpoch++
	a.arenaHeadroomBarrier++
	a.nestedCallableWrites[key][0].Known = false
	a.incomingMoves[root] = &ast.Identifier{Value: "future"}
	restore()
	if a.conditionBindingVersions["mutable"] != 7 || len(a.conditionBindingVersions) != 1 || a.conditionProofBarrier != 11 || a.arrayIndexMutationEpoch != 12 || a.arenaHeadroomBarrier != 13 || len(a.activeConditionFacts) != 1 || a.deferFactBase != 1 {
		t.Fatal("proof state changed before cleanup")
	}
	if !a.nestedCallableWrites[key][0].Known || a.incomingMoves[root] != original || a.firstIterationConsts["mutable"].Int64() != 9 || a.firstIterationDepth != 4 {
		t.Fatal("future provenance or first-iteration writes escaped")
	}
	if len(a.activeCollectionIterations) != 1 || len(a.activeIterationDependencies) != 1 || len(a.loopBreakFrames) != 1 || !a.loopBackedgePlaces["mutable"] || len(a.loopStarts) != 1 {
		t.Fatal("enclosing loop state was not restored")
	}
}

// TestDeferredSpawnRetentionIsolation preserves pointer coherence inside the
// copied child lifecycle state without sharing mutable records with registration.
// Rules: rules/control-flow/defer.md — §§10,24,29;
// rules/concurrency/spawn.md — §§12–13.
func TestDeferredSpawnRetentionIsolation(t *testing.T) {
	expression := &ast.SpawnExpression{}
	token := lexer.Token{Line: 9}
	retention := &spawnArenaRetention{Holder: "child", Dependencies: []spawnArenaDependency{{Domain: "arena"}}}
	source := &spawnArenaState{
		retentions: []*spawnArenaRetention{retention}, bySpawn: map[*ast.SpawnExpression]*spawnArenaRetention{expression: retention},
		completions: map[lexer.Token]bool{}, handles: map[string]bool{"child": true}, bound: map[*ast.SpawnExpression]bool{expression: true}, pending: []*ast.SpawnExpression{expression},
	}
	a := NewAnalyzer()
	a.spawnArena = source
	restore := a.isolateDeferredFlowState()
	if a.spawnArena == source || a.spawnArena.retentions[0] != a.spawnArena.bySpawn[expression] {
		t.Fatal("copy shares state or loses retention identity")
	}
	a.spawnArena.bySpawn[expression].Escaped = true
	a.spawnArena.retentions[0].Dependencies[0].Domain = "changed"
	a.spawnArena.completions[token] = true
	delete(a.spawnArena.handles, "child")
	delete(a.spawnArena.bound, expression)
	a.spawnArena.pending[0] = nil
	restore()
	if a.spawnArena != source || retention.Escaped || retention.Dependencies[0].Domain != "arena" || source.completions[token] || !source.handles["child"] || !source.bound[expression] || source.pending[0] != expression {
		t.Fatal("future completion or transfer changed registration state")
	}
	if cloneDeferredSpawnArenaState(nil) != nil {
		t.Fatal("nil state changed")
	}
}
