package deadlock

import (
	"encoding/json"
	"fmt"
	"sort"
)

// ResourceRootKind identifies a canonical symbolic origin, never a source name.
// Rules: rules/analysis/deadlock_analysis.md §§5,39,47.
type ResourceRootKind string

const (
	ParameterRoot  ResourceRootKind = "parameter"
	ReceiverRoot   ResourceRootKind = "receiver"
	CapturedRoot   ResourceRootKind = "captured"
	StaticRoot     ResourceRootKind = "static"
	AllocationRoot ResourceRootKind = "allocation-site"
	ForeignRoot    ResourceRootKind = "foreign"
	UnknownRoot    ResourceRootKind = "unknown"
)

type ResourceProjectionKind string

const (
	ResourceField    ResourceProjectionKind = "field"
	ResourceElement  ResourceProjectionKind = "element"
	ResourceAnyIndex ResourceProjectionKind = "any-index"
)

// ResourceProjection keeps canonical member/index identities supplied by Place
// analysis. AnyIndex widens only that coordinate, retaining the surrounding path.
// Rules: rules/analysis/deadlock_analysis.md §§5,32,39(2),47(4).
type ResourceProjection struct {
	Kind ResourceProjectionKind
	Key  string
}

// SymbolicResource binds a flow-local resource ID to a structural origin.
// Parameter uses a zero-based ordinal; Receiver needs no key. Other roots use
// canonical symbol/origin/site IDs, including a distinct uncertainty ID for each
// unknown origin. Keys are not parsed or compared as source spellings.
// Rules: rules/analysis/deadlock_analysis.md §§5,38–40,47.
type SymbolicResource struct {
	ID         NodeID
	Root       ResourceRootKind
	Parameter  int
	Key        string
	Projection []ResourceProjection
}

// canonicalSummaryOrigins validates complete, unique structural resource origins
// and detaches their projections. It does not infer disjointness between roots.
// Rules: rules/analysis/deadlock_analysis.md §§5,32,39,43,47,82.
func canonicalSummaryOrigins(flow ResourceFlow, resources []SymbolicResource) ([]SymbolicResource, error) {
	declared := map[NodeID]bool{}
	for _, id := range flow.Resources {
		declared[id] = true
	}
	seen, origins := map[NodeID]bool{}, map[string]bool{}
	out := append([]SymbolicResource(nil), resources...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	for i := range out {
		r := &out[i]
		if !declared[r.ID] || seen[r.ID] || r.Parameter < 0 {
			return nil, fmt.Errorf("invalid or duplicate symbolic resource %q", r.ID)
		}
		seen[r.ID] = true
		switch r.Root {
		case ParameterRoot:
			if r.Key != "" {
				return nil, fmt.Errorf("parameter resource %q has an extraneous key", r.ID)
			}
		case ReceiverRoot:
			if r.Key != "" || r.Parameter != 0 {
				return nil, fmt.Errorf("invalid receiver origin %q", r.ID)
			}
		case CapturedRoot, StaticRoot, AllocationRoot, ForeignRoot, UnknownRoot:
			if r.Key == "" || r.Parameter != 0 {
				return nil, fmt.Errorf("resource %q requires a canonical origin key", r.ID)
			}
		default:
			return nil, fmt.Errorf("unsupported symbolic root %q", r.Root)
		}
		r.Projection = append([]ResourceProjection{}, r.Projection...)
		for _, step := range r.Projection {
			if (step.Kind == ResourceAnyIndex && step.Key == "") ||
				((step.Kind == ResourceField || step.Kind == ResourceElement) && step.Key != "") {
				continue
			}
			return nil, fmt.Errorf("invalid resource projection of %q", r.ID)
		}
		identity := *r
		identity.ID = ""
		encoded, _ := json.Marshal(identity) // Closed scalar/slice record; cannot fail.
		if origins[string(encoded)] {
			return nil, fmt.Errorf("duplicate structural resource origin %q", r.ID)
		}
		origins[string(encoded)] = true
	}
	if len(seen) != len(declared) {
		return nil, fmt.Errorf("summary requires an origin for every resource")
	}
	return out, nil
}
