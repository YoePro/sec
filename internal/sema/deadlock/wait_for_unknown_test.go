package deadlock

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func waitForTestUnknown() UnknownForeignWait {
	return UnknownForeignWait{ID: "unknown-wait", Context: WaitNode{WaitExecution, "main"}, ForeignOrigin: "canonical/foreign-contract", Reason: "MayBlock without an identified progress dependency",
		Evidence: EdgeEvidence{File: "testdata/foreign.sec", Line: 6, Column: 2, Uncertainty: []string{"provider unavailable"}, Path: &PathConditionSummary{Terms: []PathTerm{{Predicate: "call-reached"}}}}}
}

func waitForTestScope() NoCycleScope {
	return NoCycleScope{GraphScope: "plan/snapshot", ResourceSet: "canonical resource query", ContextRelation: "canonical relation", Origin: "test verified coverage producer", Coverage: CoverageComplete}
}

func TestUnknownForeignWaitStaysLocalWithoutSpeculativeResourceEdges(t *testing.T) {
	in := waitForTestInput()
	in.Dependencies = nil
	in.UnknownForeignWaits = []UnknownForeignWait{waitForTestUnknown()}
	in.Causes = []CauseFrame{{ID: "foreign-call", CallSite: "ffi-site", Caller: "main", Callee: "foreign-contract"}}
	in.UnknownForeignWaits[0].Evidence.Cause = "foreign-call"
	p := waitForTestRun(t, in)
	d := p.Details()
	if len(d.Graph.Nodes) != 4 || len(d.Graph.Edges) != 0 || len(d.Graph.Evidence) != 0 || len(d.UnknownForeignWaits) != 1 || len(d.Graph.Causes) != 1 {
		t.Fatal("unknown wait acquired fabricated graph dependencies", d)
	}
	u := d.UnknownForeignWaits[0]
	if u.Evidence.Context != "main" || u.Evidence.Origin != u.ForeignOrigin || u.Evidence.Cause != "foreign-call" || u.Evidence.Line != 6 || u.Evidence.Path == nil {
		t.Fatal(u)
	}
	// Growing unrelated resource inventory does not make an unidentified wait
	// depend on them, or invent a provider/actor for the foreign code.
	for i := 0; i < 80; i++ {
		in.Nodes = append(in.Nodes, WaitNode{WaitResource, fmt.Sprintf("unrelated-%d", i)})
	}
	more := waitForTestRun(t, in).Details()
	if len(more.Graph.Edges) != 0 || !reflect.DeepEqual(d.UnknownForeignWaits, more.UnknownForeignWaits) {
		t.Fatal(more)
	}
	assessment, err := p.ProveNoCycle(waitForTestScope())
	if err != nil || assessment.Proof.Valid() || assessment.Unavailable != NoCycleCoverageUnproven {
		t.Fatal("unknown wait became a positive safety proof", assessment, err)
	}
}

func TestWaitForUnknownDoesNotContaminateAnIndependentCycleWitness(t *testing.T) {
	in := waitForTestInput()
	in.UnknownForeignWaits = []UnknownForeignWait{waitForTestUnknown()}
	for i := range in.Dependencies {
		in.Dependencies[i].Evidence = EdgeEvidence{Strength: ProvenPossible, PreciseIdentity: true, Context: "canonical-context", Path: &PathConditionSummary{}}
	}
	d := waitForTestRun(t, in).Details()
	cycles := waitForTestCycles(t, d.Graph)
	if len(cycles) != 1 || len(cycles[0].Cycle) != 4 {
		t.Fatal(d, cycles)
	}
	// Local uncertainty blocks a global positive proof but does not erase an
	// independently verified cycle or arbitrarily attach itself to its edges.
	candidate := classificationCandidate(t, d.Graph, cycles[0].Cycle)
	if result := classificationAssess(t, candidate, classificationWitness(candidate)); result.Class != ProvenDeadlock {
		t.Fatal(result)
	}
	for _, fact := range d.Graph.Evidence {
		if len(fact.Uncertainty) != 0 {
			t.Fatal("unrelated unknown spread into cycle evidence", fact)
		}
	}
}

func TestWaitForPositiveProofAndUnknownProgressBarrier(t *testing.T) {
	in := waitForTestInput()
	in.Dependencies = in.Dependencies[:1]
	p := waitForTestRun(t, in)
	scope := waitForTestScope()
	assessment, err := p.ProveNoCycle(scope)
	if err != nil || !assessment.Proof.Valid() || assessment.Proof.Details().Kind != NoDeadlockCycle {
		t.Fatal(assessment, err)
	}
	in.Nodes = append(in.Nodes, WaitNode{WaitUnknownProgress, "unresolved-dimension"})
	assessment, err = waitForTestRun(t, in).ProveNoCycle(scope)
	if err != nil || assessment.Proof.Valid() || assessment.Unavailable != NoCycleCoverageUnproven || len(scope.Unknowns) != 0 {
		t.Fatal(assessment, err, scope)
	}
	if got, err := (WaitForProjection{}).ProveNoCycle(scope); err == nil || got.Proof.Valid() {
		t.Fatal("zero projection proved safe")
	}
}

func TestWaitForLocalizedUnknownSnapshotsConcurrentAndDetached(t *testing.T) {
	in := waitForTestInput()
	in.UnknownForeignWaits = []UnknownForeignWait{waitForTestUnknown()}
	p := waitForTestRun(t, in)
	baseline := p.Details()
	in.UnknownForeignWaits[0].Evidence.Path.Terms[0].Predicate = "input mutation"
	view := p.Details()
	view.UnknownForeignWaits[0].Evidence.Uncertainty[0] = "view mutation"
	view.UnknownForeignWaits[0].Evidence.Path.Terms[0].Predicate = "view mutation"
	view.Graph.Nodes[0] = "mutated"
	delete(view.Nodes, baseline.Graph.Nodes[0])
	delete(view.Kinds, "main-join")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				d := p.Details()
				if !reflect.DeepEqual(d, baseline) {
					t.Error("snapshot mutation")
					return
				}
				d.UnknownForeignWaits[0].Evidence.Uncertainty[0] = "reader change"
				if _, err := p.ProveNoCycle(waitForTestScope()); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if got := p.Details(); !reflect.DeepEqual(got, baseline) {
		t.Fatal("shared projection state", got)
	}
}
