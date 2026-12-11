package sema

import (
	"os"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// TestDeferResourceLifecycle distinguishes an executed lifecycle action from
// registered exit cleanup across branches, loop exits and early returns.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–26,29;
// rules/memory/ownership.md — §§20–21; rules/concurrency/tasks.md — §17.
func TestDeferResourceLifecycle(t *testing.T) {
	for _, name := range []string{"valid", "invalid", "children", "children_invalid"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../../testdata/control_flow/defer_lifecycle/" + name + ".sec")
			if err != nil {
				t.Fatal(err)
			}
			_, errors := analyzeSourceWithAnalyzerRaw(t, string(data))
			if name == "valid" || name == "children" {
				if len(errors) != 0 {
					t.Fatal(errors)
				}
				return
			}
			if name == "invalid" {
				if len(errors) != 5 {
					t.Fatal(errors)
				}
				for _, d := range errors {
					if d.ID != diagnostics.ResourceOpenAtScopeExit {
						t.Fatal(d)
					}
				}
			} else if len(errors) != 2 {
				t.Fatal(errors)
			}
		})
	}
}

// TestResourceLifecycleDimensions checks the independent meet dimensions and
// current retention predicate, including mixed immediate/future exit coverage.
// Rules: rules/control-flow/defer.md — §§9,24–25,29;
// rules/concurrency/tasks.md — §17; rules/memory/arena.md — §52.
func TestResourceLifecycleDimensions(t *testing.T) {
	token := lexer.Token{Line: 3, Column: 4}
	now := resolvedResourceLifecycle(token)
	future := resourceLifecycleState{AtExit: true, ExitAt: token}
	for _, test := range []struct {
		left, right   resourceLifecycleState
		current, exit bool
	}{
		{now, now, true, true}, {now, future, false, true},
		{future, future, false, true}, {future, resourceLifecycleState{}, false, false},
	} {
		x := resourceLifecycleStates{"owner": test.left}
		y := resourceLifecycleStates{"owner": test.right}
		joined := intersectResourceLifecycleStates(x, y)["owner"]
		if joined.Current != test.current || joined.AtExit != test.exit {
			t.Fatal(joined)
		}
		if !test.current && joined.CurrentAt.Line != 0 {
			t.Fatal("fabricated executed action", joined)
		}
		copy := copyResourceLifecycleStates(x)
		copy["owner"] = future
		if x["owner"] != test.left {
			t.Fatal("snapshot alias")
		}
	}
	if resourceLifecycleStatesEqual(resourceLifecycleStates{"owner": now}, resourceLifecycleStates{"owner": future}) {
		t.Fatal("loop convergence conflated pending cleanup with current completion")
	}
}

// TestDeferredLifecycleKeepsCurrentRetention rejects name-only cleanup proof
// and distinguishes child completion at exit from current Arena safety.
// Rules: rules/control-flow/defer.md — §§9,29; rules/memory/arena.md — §52;
// rules/concurrency/spawn.md — §§12–13.
func TestDeferredLifecycleKeepsCurrentRetention(t *testing.T) {
	a := NewAnalyzer()
	a.symbols = newSymbolTable()
	a.closedResources = resourceLifecycleStates{}
	owner := lexer.Token{Line: 2, Column: 5}
	site := lexer.Token{Line: 4, Column: 9}
	a.symbols.set("child", Symbol{Name: "child", Token: owner})
	a.deferOuterSymbols = a.symbols
	before := resourceLifecycleStates{}
	executed := resolvedResourceLifecycle(site)
	executed.Binding = lexer.Token{Line: 3, Column: 5}
	a.closedResources["child"] = executed
	a.registerDeferredResourceLifecycles(before)
	if before["child"].AtExit {
		t.Fatal("a shadow discharged an outer binding")
	}
	executed.Binding = owner
	a.closedResources["child"] = executed
	a.registerDeferredResourceLifecycles(before)
	if !before["child"].AtExit || before["child"].Current {
		t.Fatal("cleanup registration executed its body", before)
	}
	a.closedResources = before
	a.spawnArena = &spawnArenaState{retentions: []*spawnArenaRetention{{Holder: "child", HolderToken: owner, Dependencies: []spawnArenaDependency{{Domain: "pool"}}}}}
	if _, _, retained := a.spawnArenaRetentionFor("pool"); !retained {
		t.Fatal("future join released a current Arena dependency")
	}
	a.closedResources["child"] = executed
	if _, _, retained := a.spawnArenaRetentionFor("pool"); retained {
		t.Fatal("executed join did not discharge retention")
	}
}
