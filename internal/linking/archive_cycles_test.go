package linking

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sec/internal/diagnostics"
)

// TestArchiveCycleCapabilities separates canonical resolution from target
// capability: a valid fixed point still needs explicit realization support.
// Rules: rules/compiler/linking.md — §§4,26-29,52,63-64.2.
func TestArchiveCycleCapabilities(t *testing.T) {
	request, artifacts := archiveGroupFixture(t)
	policy := resolutionTestPolicy(t, OutputExecutable, false)
	var baseline []ArchiveDependencyEdge
	for _, capability := range []NativeCycleCapability{NativeCyclesUnknown, NativeCyclesUnsupported, NativeCyclesSupported} {
		materializer, err := NewArchiveMaterializer(policy.environment, "fixture-toolchain", GNUDriverArchiveGroup, capability)
		if err != nil {
			t.Fatal(err)
		}
		result, err := materializer.Materialize(policy, request, nil, artifacts)
		if capability == NativeCyclesSupported {
			if err != nil || len(result.Cycle) != 2 || result.CycleCapability != capability || !reflect.DeepEqual(result.Cycle, baseline) {
				t.Fatal("explicitly supported fixed point rejected", result, err)
			}
			continue
		}
		var failure *ArchiveCycleError
		if !errors.As(err, &failure) || !reflect.DeepEqual(result, ArchiveInvocation{}) || failure.Environment != policy.environment || failure.Toolchain != "fixture-toolchain" || failure.Capability != capability || len(failure.Cycle) != 2 || failure.DiagnosticID() != diagnostics.LinkResolution || failure.Help() == "" {
			t.Fatal("unsupported/unproved cycle materialized", result, err)
		}
		for i, edge := range failure.Cycle {
			if edge.To != failure.Cycle[(i+1)%len(failure.Cycle)].From || edge.ReferencedBy == "" || edge.DefinedBy == "" || !validArchiveSymbol(edge.Symbol) || !strings.Contains(err.Error(), archiveSymbolDescription(edge.Symbol)) {
				t.Fatal("cycle lacks closed member/symbol evidence", failure)
			}
		}
		if baseline == nil {
			baseline = append([]ArchiveDependencyEdge(nil), failure.Cycle...)
		} else if !reflect.DeepEqual(baseline, failure.Cycle) {
			t.Fatal("capability changed canonical cycle", failure)
		}
		failure.Cycle[0].ReferencedBy = "mutated"
	}
	if value, err := NewArchiveMaterializer(policy.environment, "fixture-toolchain", GNUDriverArchiveGroup, "host-default"); err == nil || value != (ArchiveMaterializer{}) {
		t.Fatal("invented cycle capability accepted", value, err)
	}
	// Remove B -> A. A -> B remains live, while the unused containers still
	// contain a cycle; neither the unused cycle nor mere group syntax grants
	// or requires selected-environment cycle support.
	request.Archives[1].Members[0].References = nil
	x, y := archiveTestSymbol(t, "unused-x"), archiveTestSymbol(t, "unused-y")
	request.Archives = append(request.Archives,
		StaticArchive{ID: "x", Members: []ArchiveLinkUnit{{ID: "x", Definitions: []ArchiveSymbol{x}, References: []ArchiveSymbol{y}}}},
		StaticArchive{ID: "y", Members: []ArchiveLinkUnit{{ID: "y", Definitions: []ArchiveSymbol{y}, References: []ArchiveSymbol{x}}}})
	for _, capability := range []NativeCycleCapability{NativeCyclesUnknown, NativeCyclesUnsupported} {
		materializer, err := NewArchiveMaterializer(policy.environment, "fixture-toolchain", GNUDriverArchiveGroup, capability)
		if err != nil {
			t.Fatal(err)
		}
		result, err := materializer.Materialize(policy, request, nil, artifacts)
		if err != nil || len(result.Cycle) != 0 || len(result.Archives) != 2 || len(result.Resolution.Selection.Members) != 2 || result.CycleCapability != capability {
			t.Fatal("acyclic live closure rejected due to unused cycle", result, err)
		}
	}
	// An ordinary archive already extracts its own member fixed point. A
	// within-container cycle is not a cross-library rescan requirement.
	request, artifacts = archiveGroupFixture(t)
	request.Archives[0].Members = append(request.Archives[0].Members, request.Archives[1].Members...)
	request.Archives = request.Archives[:1]
	request.Archives[0].Members[1].References = []ArchiveSymbol{request.Archives[0].Members[0].Definitions[0]}
	materializer, err := NewArchiveMaterializer(policy.environment, "fixture-toolchain", GNUDriverArchiveGroup, NativeCyclesUnsupported)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := materializer.Materialize(policy, request, nil, artifacts[1:]); err != nil || len(result.Cycle) != 0 || len(result.Resolution.Selection.Members) != 3 {
		t.Fatal("within-container extraction confused with archive cycle", result, err)
	}
}

// TestArchiveCycleDeterminism keeps witness identity independent of source,
// member, physical mapping and worker order; output evidence is detached.
// Rules: rules/compiler/linking.md — §§28-29,59,63.
func TestArchiveCycleDeterminism(t *testing.T) {
	request, artifacts := archiveGroupFixture(t)
	materializer, err := NewArchiveMaterializer("fixture-environment", "fixture-toolchain", GNUDriverArchiveGroup, NativeCyclesSupported)
	if err != nil {
		t.Fatal(err)
	}
	policy := resolutionTestPolicy(t, OutputExecutable, false)
	baseline, err := materializer.Materialize(policy, request, nil, artifacts)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(29))
	for i := 0; i < 40; i++ {
		rng.Shuffle(len(request.Archives), func(i, j int) { request.Archives[i], request.Archives[j] = request.Archives[j], request.Archives[i] })
		for j := range request.Archives {
			members := request.Archives[j].Members
			rng.Shuffle(len(members), func(i, j int) { members[i], members[j] = members[j], members[i] })
		}
		rng.Shuffle(len(artifacts), func(i, j int) { artifacts[i], artifacts[j] = artifacts[j], artifacts[i] })
		actual, err := materializer.Materialize(policy, request, nil, artifacts)
		if err != nil || !reflect.DeepEqual(actual, baseline) {
			t.Fatal("ordering changed selected cycle or invocation", actual, err)
		}
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := materializer.Materialize(policy, request, nil, artifacts)
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	baseline.Cycle[0].From = "mutated"
	fresh, err := materializer.Materialize(policy, request, nil, artifacts)
	if err != nil || fresh.Cycle[0].From == "mutated" {
		t.Fatal("cycle aliases shared facts", fresh, err)
	}
}

// TestArchiveCycleDeepGraph exercises iterative traversal, a cycle reached by a
// long acyclic prefix and deterministic choice between multiple cycle edges.
// Rules: rules/compiler/linking.md — §§26-29,59.
func TestArchiveCycleDeepGraph(t *testing.T) {
	const count = 3000
	symbols := make([]ArchiveSymbol, count)
	selection := ArchiveSelection{}
	for i := range symbols {
		symbols[i] = archiveTestSymbol(t, fmt.Sprintf("deep-%04d", i))
	}
	for i := range symbols {
		member := SelectedArchiveMember{Archive: StaticArchiveIdentity(fmt.Sprintf("archive-%04d", i)), Unit: ArchiveLinkUnit{ID: LinkUnitIdentity(fmt.Sprintf("member-%04d", i)), Definitions: []ArchiveSymbol{symbols[i]}}}
		if i+1 < count {
			member.Unit.References = []ArchiveSymbol{symbols[i+1]}
		}
		selection.Members = append(selection.Members, member)
	}
	if cycle := selectedArchiveCycle(selection); len(cycle) != 0 {
		t.Fatal("acyclic prefix became a cycle", cycle)
	}
	selection.Members[count-1].Unit.References = []ArchiveSymbol{symbols[count-3], symbols[count-2]}
	cycle := selectedArchiveCycle(selection)
	if len(cycle) != 3 || cycle[0].From != selection.Members[count-3].Archive || cycle[len(cycle)-1].To != cycle[0].From {
		t.Fatal("wrong cycle after long prefix", cycle)
	}
}
