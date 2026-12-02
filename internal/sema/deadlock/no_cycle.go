package deadlock

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"sort"
)

type DependencyCoverage string

const (
	CoverageUnknown    DependencyCoverage = ""
	CoverageIncomplete DependencyCoverage = "incomplete"
	CoverageComplete   DependencyCoverage = "complete"
)

// NoCycleScope identifies the exact resource/context query and its assumptions.
// Complete is a producer-established sound overapproximation of dependencies,
// including alias/context effects, for this scope only. Neither an empty graph
// nor precise-looking edge evidence establishes coverage. Unknowns records
// unresolved dependencies/assumptions that prevent a positive proof.
// Rules: rules/analysis/deadlock_analysis.md §§31,51,63,67(1)-(4),82.
type NoCycleScope struct {
	GraphScope, ResourceSet, ContextRelation, Origin string
	Coverage                                         DependencyCoverage
	Assumptions, Unknowns                            []string
}

type NoCycleFactKind string

const (
	NoLockOrderCycle NoCycleFactKind = "NoLockOrderCycle"
	NoDeadlockCycle  NoCycleFactKind = "NoDeadlockCycle"
)

// NoCycleProofDetails is a detached, scoped positive fact. Order is one
// topological certificate, not a required global resource-acquisition order.
// Fingerprint binds graph kind/scope/nodes/edges and producer coverage context;
// source locations and cycle-explanation preferences are not proof inputs.
// Rules: rules/analysis/deadlock_analysis.md §§31(3)-(5),67(1)-(4),82.
type NoCycleProofDetails struct {
	Kind        NoCycleFactKind
	Scope       NoCycleScope
	Fingerprint [32]byte
	Order       []NodeID
}

// NoCycleProof is issued only for a complete acyclic scoped dependency graph.
// Its zero value is unavailable, not a positive deadlock-freedom assertion.
// Rules: rules/analysis/deadlock_analysis.md §§63,67.
type NoCycleProof struct {
	details NoCycleProofDetails
}

// Valid reports whether this value is an issued scoped positive fact.
// Rules: rules/analysis/deadlock_analysis.md §67.
func (proof NoCycleProof) Valid() bool { return proof.details.Kind != "" }

// Details returns independent scope and certificate slices for tooling/readers.
// Rules: rules/analysis/deadlock_analysis.md §§67(4),82.
func (proof NoCycleProof) Details() NoCycleProofDetails {
	details := proof.details
	details.Scope.Assumptions = append([]string(nil), details.Scope.Assumptions...)
	details.Scope.Unknowns = append([]string(nil), details.Scope.Unknowns...)
	details.Order = append([]NodeID(nil), details.Order...)
	return details
}

type NoCycleUnavailable string

const (
	NoCycleCoverageUnproven NoCycleUnavailable = "coverage-unproven"
	NoCycleCandidatePresent NoCycleUnavailable = "structural-cycle-present"
)

// NoCycleAssessment keeps structural analysis separate from a positive proof.
// Unavailable never classifies a graph cycle as a proven/potential deadlock.
// Rules: rules/analysis/deadlock_analysis.md §§8,51,63,67.
type NoCycleAssessment struct {
	Analysis    Result
	Proof       NoCycleProof
	Unavailable NoCycleUnavailable
}

// ProveNoCycle reuses canonical graph validation/SCC facts and issues a positive
// fact only with explicit complete coverage, no unresolved scope obligations and
// a topological certificate. Conservative/unknown edge feasibility is harmless
// for acyclicity of a sound overapproximation; missing dependencies are not.
// Lock-order and generalized wait-for proofs remain distinct and scoped. This
// query does not produce source coverage facts or certify whole-program safety.
// Rules: rules/analysis/deadlock_analysis.md §§7-8,31,45,51,63,67,82.
func ProveNoCycle(graph Graph, scope NoCycleScope) (NoCycleAssessment, error) {
	analysis, err := Analyze(graph)
	if err != nil {
		return NoCycleAssessment{}, err
	}
	scope, err = canonicalNoCycleScope(graph.Scope, scope)
	if err != nil {
		return NoCycleAssessment{}, err
	}
	assessment := NoCycleAssessment{Analysis: analysis}
	if scope.Coverage != CoverageComplete || len(scope.Unknowns) != 0 {
		assessment.Unavailable = NoCycleCoverageUnproven
		return assessment, nil
	}
	nodes := append([]NodeID(nil), graph.Nodes...)
	sort.Slice(nodes, func(i, j int) bool { return nodes[i] < nodes[j] })
	order := noCycleCertificate(nodes, analysis.Edges)
	if len(order) != len(nodes) {
		assessment.Unavailable = NoCycleCandidatePresent
		return assessment, nil
	}
	kind := NoLockOrderCycle
	if graph.Kind == WaitForGraph {
		kind = NoDeadlockCycle
	}
	assessment.Proof = NoCycleProof{details: NoCycleProofDetails{Kind: kind, Scope: scope, Fingerprint: noCycleFingerprint(graph.Kind, nodes, analysis.Edges, scope), Order: order}}
	return assessment, nil
}

// AppliesTo revalidates exact dependency and producer-context identity before a
// proof is reused. Changed edges/nodes/kind/scope/assumptions or lost coverage
// invalidate the fact even if another query could establish a fresh proof.
// Rules: rules/analysis/deadlock_analysis.md §§67(2)-(3),77-82.
func (proof NoCycleProof) AppliesTo(graph Graph, scope NoCycleScope) (bool, error) {
	assessment, err := ProveNoCycle(graph, scope)
	if err != nil {
		return false, err
	}
	return proof.Valid() && assessment.Proof.Valid() && proof.details.Fingerprint == assessment.Proof.details.Fingerprint, nil
}

// canonicalNoCycleScope validates explicit proof boundaries and snapshots
// assumption/uncertainty sets without inferring completion from graph shape.
// Rules: rules/analysis/deadlock_analysis.md §§63,67,82.
func canonicalNoCycleScope(graphScope string, scope NoCycleScope) (NoCycleScope, error) {
	if scope.GraphScope != graphScope || scope.ResourceSet == "" || scope.ContextRelation == "" || scope.Origin == "" {
		return NoCycleScope{}, fmt.Errorf("no-cycle query requires matching graph scope, explicit resource set, context relation and producer origin")
	}
	if scope.Coverage != CoverageUnknown && scope.Coverage != CoverageIncomplete && scope.Coverage != CoverageComplete {
		return NoCycleScope{}, fmt.Errorf("unknown dependency coverage state %q", scope.Coverage)
	}
	for _, target := range []*[]string{&scope.Assumptions, &scope.Unknowns} {
		values := append([]string(nil), (*target)...)
		sort.Strings(values)
		unique := values[:0]
		for _, value := range values {
			if value == "" {
				return NoCycleScope{}, fmt.Errorf("empty no-cycle scope assumption or uncertainty")
			}
			if len(unique) == 0 || unique[len(unique)-1] != value {
				unique = append(unique, value)
			}
		}
		*target = unique
	}
	return scope, nil
}

// noCycleCertificate uses iterative Kahn traversal over canonical nodes/edges.
// Every edge, including parallel provenance edges, must respect the returned
// order. Cycles leave vertices unprocessed; no partial order certifies them.
// Rules: rules/analysis/deadlock_analysis.md §§31,45,67.
func noCycleCertificate(nodes []NodeID, edges []Edge) []NodeID {
	degree := map[NodeID]int{}
	out := map[NodeID][]NodeID{}
	for _, edge := range edges {
		degree[edge.To]++
		out[edge.From] = append(out[edge.From], edge.To)
	}
	var order []NodeID
	for _, node := range nodes {
		if degree[node] == 0 {
			order = append(order, node)
		}
	}
	for i := 0; i < len(order); i++ {
		for _, next := range out[order[i]] {
			degree[next]--
			if degree[next] == 0 {
				order = append(order, next)
			}
		}
	}
	return order
}

// noCycleFingerprint binds the exact semantic graph and scoped coverage claim.
// Framed tagged parts avoid delimiter collisions; diagnostic/witness ranking
// changes alone cannot alter an otherwise identical acyclicity proof.
// Rules: rules/analysis/deadlock_analysis.md §§67,77-82.
func noCycleFingerprint(kind GraphKind, nodes []NodeID, edges []Edge, scope NoCycleScope) [32]byte {
	digest := sha256.New()
	for _, part := range []string{"sec.deadlock.no-cycle.v1", string(kind), scope.GraphScope, scope.ResourceSet, scope.ContextRelation, scope.Origin, string(scope.Coverage)} {
		writeNoCycleProofPart(digest, part)
	}
	for _, value := range scope.Assumptions {
		writeNoCycleProofPart(digest, "assumption")
		writeNoCycleProofPart(digest, value)
	}
	for _, node := range nodes {
		writeNoCycleProofPart(digest, "node")
		writeNoCycleProofPart(digest, string(node))
	}
	for _, edge := range edges {
		for _, part := range []string{"edge", string(edge.ID), string(edge.From), string(edge.To)} {
			writeNoCycleProofPart(digest, part)
		}
	}
	var fingerprint [32]byte
	copy(fingerprint[:], digest.Sum(nil))
	return fingerprint
}

// writeNoCycleProofPart preserves exact opaque scope/identity bytes in a
// versioned private fingerprint, without inventing a persisted summary format.
// Rules: rules/analysis/deadlock_analysis.md §§67,82.
func writeNoCycleProofPart(digest hash.Hash, part string) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(part)))
	_, _ = digest.Write(size[:])
	_, _ = digest.Write([]byte(part))
}
