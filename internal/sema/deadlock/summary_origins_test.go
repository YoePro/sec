package deadlock

import (
	"fmt"
	"reflect"
	"testing"
)

func TestSummaryPreservesAllCanonicalRootsAndBoundedProjections(t *testing.T) {
	in := SummaryInput{Callable: "canonical/callable", Flow: ResourceFlow{Scope: "plan/snapshot", Entry: "entry", Blocks: []ResourceBlock{{ID: "entry"}}}, ReturnBlocks: []FlowBlockID{"entry"}}
	for n, kind := range []ResourceRootKind{ParameterRoot, ReceiverRoot, CapturedRoot, StaticRoot, AllocationRoot, ForeignRoot, UnknownRoot} {
		r := SymbolicResource{ID: NodeID(fmt.Sprint(n)), Root: kind, Projection: []ResourceProjection{{ResourceField, "module/member"}, {ResourceAnyIndex, ""}, {ResourceField, "canonical/lock"}, {ResourceElement, "index-128-bit-proof"}}}
		if kind != ParameterRoot && kind != ReceiverRoot {
			r.Key = "origin/" + string(kind)
		}
		in.Resources = append(in.Resources, r)
		in.Flow.Resources = append(in.Flow.Resources, r.ID)
	}
	// Another unknown and a known element keep distinct origins, never Unknown-all.
	r := in.Resources[6]
	r.ID = "unknown-other"
	r.Key = "unknown/other"
	in.Resources = append(in.Resources, r)
	in.Flow.Resources = append(in.Flow.Resources, r.ID)
	r = in.Resources[0]
	r.ID = "exact"
	r.Projection = []ResourceProjection{{ResourceField, "module/member"}, {ResourceElement, "index/0"}, {ResourceField, "canonical/lock"}}
	in.Resources = append(in.Resources, r)
	in.Flow.Resources = append(in.Flow.Resources, r.ID)
	s := summaryTestBuild(t, in)
	a, _ := s.Details()
	if len(a.Input.Resources) != 9 || !reflect.DeepEqual(a.Input.Resources[0].Projection, in.Resources[0].Projection) {
		t.Fatal(a)
	}
	// Sorting producer registration must not change the semantic snapshot.
	for l, h := 0, len(in.Resources)-1; l < h; l, h = l+1, h-1 {
		in.Resources[l], in.Resources[h] = in.Resources[h], in.Resources[l]
		in.Flow.Resources[l], in.Flow.Resources[h] = in.Flow.Resources[h], in.Flow.Resources[l]
	}
	b, _ := summaryTestBuild(t, in).Details()
	if !reflect.DeepEqual(a, b) {
		t.Fatal("registration order changed summary")
	}
	in.Resources[0].Projection[0].Key = "mutated"
	a.Input.Resources[0].Projection[0].Key = "mutated result"
	c, _ := s.Details()
	if c.Input.Resources[0].Projection[0].Key != "module/member" {
		t.Fatal("shared projection", c.Input.Resources)
	}
	call := SummaryCall{Scope: "plan/snapshot", Site: "canonical/call-site"}
	for _, origin := range c.Input.Resources {
		call.Bindings = append(call.Bindings, CallResourceBinding{origin.ID, NodeID("caller/" + string(origin.ID))})
	}
	bound, err := InstantiateFunctionSummary(s, call)
	if err != nil {
		t.Fatal(err)
	}
	for i, origin := range bound.Origins {
		if !reflect.DeepEqual(origin.Symbolic, c.Input.Resources[i]) || origin.Actual != NodeID("caller/"+string(origin.Symbolic.ID)) {
			t.Fatal("lost symbolic root/projection at call boundary", origin)
		}
	}
}
