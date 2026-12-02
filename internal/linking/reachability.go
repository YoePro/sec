package linking

import (
	"fmt"
	"sort"
)

type LinkRootIdentity string
type LinkRootKind string

const (
	LinkRootExecutable     LinkRootKind = "executable-entry"
	LinkRootLibrarySurface LinkRootKind = "library-surface"
	LinkRootRuntime        LinkRootKind = "runtime"
	LinkRootInitialization LinkRootKind = "initialization"
	LinkRootShutdown       LinkRootKind = "shutdown"
	LinkRootStaticStorage  LinkRootKind = "static-storage"
	LinkRootCallback       LinkRootKind = "callback"
	LinkRootPlatform       LinkRootKind = "platform-retention"
)

// LinkRoot is an explicit artifact requirement. The owning entry, library,
// runtime, lifecycle, callback or platform producer supplies its identity and
// reason. Public source visibility or a declaration's existence grants no root.
// Rules: rules/compiler/linking.md — §§34-39,41-43.
type LinkRoot struct {
	ID     LinkRootIdentity
	Kind   LinkRootKind
	Symbol ArchiveSymbol
	Reason string
}

// LinkDependency retains a producer-owned mandatory binary dependency. Reason
// identifies the actual call/data/address/ABI/startup/shutdown/runtime/platform
// fact; neither symbol names nor object section spellings infer these edges.
// Rules: rules/compiler/linking.md — §§34,38-43.
type LinkDependency struct {
	From, To ArchiveSymbol
	Reason   string
}

// LinkReachabilityGraph is one resolved producer scope with canonical native or
// qualified foreign nodes. Scope identifies the concrete artifact/plan context;
// it does not assert that a caller supplied every whole-program root or edge.
// Rules: rules/compiler/linking.md — §§15-18,34-43.
type LinkReachabilityGraph struct {
	Scope        string
	Nodes        []ArchiveSymbol
	Roots        []LinkRoot
	Dependencies []LinkDependency
}

// LinkReachabilityCause is one compact path prefix to an explicit root. Depth 0
// has no predecessor and retains the root's reason; other entries retain the
// exact dependency and point to a cause at Depth-1 under the same root.
// Rules: rules/compiler/linking.md — §§34-35,40,64.
type LinkReachabilityCause struct {
	Symbol      ArchiveSymbol
	Root        LinkRootIdentity
	Predecessor ArchiveSymbol
	Depth       int
	Reason      string
}

// LinkReachability is detached and canonical. Reachable and Causes align in
// symbol order; Roots retains every explicit root, even if several root facts
// name one symbol. Causes selects one shortest path with stable root/edge ties.
// It is scoped retention evidence, not an assertion of whole-program coverage.
// Rules: rules/compiler/linking.md — §§34-43,64.
type LinkReachability struct {
	Scope     string
	Roots     []LinkRoot
	Reachable []ArchiveSymbol
	Causes    []LinkReachabilityCause
}

// AnalyzeLinkReachability computes the iterative closure of explicit roots over
// canonical dependencies. It preserves roots independently of call reachability
// (including shutdown/static/callback/platform retention), handles cycles, and
// never activates an unused public declaration, foreign import or possible thunk.
// Roots and adjacency are canonicalized before multi-source breadth-first
// traversal, making shortest cause paths independent of producer ordering.
// Rules: rules/compiler/linking.md — §§34-43,64.
func AnalyzeLinkReachability(graph LinkReachabilityGraph) (LinkReachability, error) {
	if graph.Scope == "" {
		return LinkReachability{}, fmt.Errorf("link reachability requires an explicit artifact/plan scope")
	}
	known := map[ArchiveSymbol]bool{}
	for _, symbol := range graph.Nodes {
		if !validArchiveSymbol(symbol) || known[symbol] {
			return LinkReachability{}, fmt.Errorf("invalid or duplicate link reachability node")
		}
		known[symbol] = true
	}
	nodes := canonicalArchiveSymbols(graph.Nodes)
	rank := map[ArchiveSymbol]int{}
	for i, symbol := range nodes {
		rank[symbol] = i
	}
	roots := append([]LinkRoot(nil), graph.Roots...)
	sort.Slice(roots, func(i, j int) bool { return roots[i].ID < roots[j].ID })
	for i, root := range roots {
		if root.ID == "" || i > 0 && roots[i-1].ID == root.ID || !validLinkRootKind(root.Kind) || !known[root.Symbol] || root.Reason == "" {
			return LinkReachability{}, fmt.Errorf("invalid or duplicate link root %q", root.ID)
		}
	}
	adjacency := map[ArchiveSymbol][]LinkDependency{}
	seen := map[LinkDependency]bool{}
	for _, dependency := range graph.Dependencies {
		if !known[dependency.From] || !known[dependency.To] || dependency.Reason == "" {
			return LinkReachability{}, fmt.Errorf("dangling or unexplained link dependency")
		}
		if !seen[dependency] {
			adjacency[dependency.From] = append(adjacency[dependency.From], dependency)
			seen[dependency] = true
		}
	}
	for symbol := range adjacency {
		edges := adjacency[symbol]
		sort.Slice(edges, func(i, j int) bool {
			if rank[edges[i].To] != rank[edges[j].To] {
				return rank[edges[i].To] < rank[edges[j].To]
			}
			return edges[i].Reason < edges[j].Reason
		})
	}
	causes := map[ArchiveSymbol]LinkReachabilityCause{}
	var pending []ArchiveSymbol
	for _, root := range roots {
		if _, exists := causes[root.Symbol]; exists {
			continue
		}
		causes[root.Symbol] = LinkReachabilityCause{Symbol: root.Symbol, Root: root.ID, Reason: root.Reason}
		pending = append(pending, root.Symbol)
	}
	for next := 0; next < len(pending); next++ {
		symbol := pending[next]
		parent := causes[symbol]
		for _, dependency := range adjacency[symbol] {
			if _, exists := causes[dependency.To]; exists {
				continue
			}
			causes[dependency.To] = LinkReachabilityCause{Symbol: dependency.To, Root: parent.Root, Predecessor: symbol, Depth: parent.Depth + 1, Reason: dependency.Reason}
			pending = append(pending, dependency.To)
		}
	}
	result := LinkReachability{Scope: graph.Scope, Roots: roots}
	for _, symbol := range nodes {
		if cause, reachable := causes[symbol]; reachable {
			result.Reachable = append(result.Reachable, symbol)
			result.Causes = append(result.Causes, cause)
		}
	}
	return result, nil
}

// validLinkRootKind requires an explicit owning root category. Additional
// platform facilities use platform-retention with their own canonical reason;
// an unknown category is never guessed from spelling or declaration visibility.
// Rules: rules/compiler/linking.md — §§35-39,42-43.
func validLinkRootKind(kind LinkRootKind) bool {
	switch kind {
	case LinkRootExecutable, LinkRootLibrarySurface, LinkRootRuntime, LinkRootInitialization, LinkRootShutdown, LinkRootStaticStorage, LinkRootCallback, LinkRootPlatform:
		return true
	}
	return false
}
