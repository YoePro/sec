package linking

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

type LibrarySurfaceIdentity string

// LibraryBinarySurface is an owner-declared binary-consumable contract, not the
// list of public Sec declarations. Origin identifies its canonical metadata
// requirement; the producer establishes legality and any required ABI/export
// policy. This model grants no general source-level C export mechanism.
// Rules: rules/compiler/linking.md — §§12-14,35-36,46.
type LibraryBinarySurface struct {
	ID      LibrarySurfaceIdentity
	Scope   string
	Kind    OutputArtifactKind
	Origin  string
	Entries []ArchiveSymbol
}

// ResolvedLibrarySurface retains the canonical declared surface and closure of
// its explicit roots plus the graph's pre-existing artifact requirements.
// Reachability.Roots can be consumed by existing retention/archive services;
// it is not proof of whole-program graph or physical binding completeness.
// Rules: rules/compiler/linking.md — §§34-36,44-46.
type ResolvedLibrarySurface struct {
	Surface      LibraryBinarySurface
	Reachability LinkReachability
}

// ResolveLibrarySurface roots exactly the supplied binary surface for reusable
// static/shared outputs, without inventing internal callers or promoting other
// declarations. Repeated entries are idempotent and existing lifecycle/platform
// roots remain intact. Missing scope/nodes and contradictory root facts fail.
// Root identity is framed and independent of entry/traversal/worker order.
// Rules: rules/compiler/linking.md — §§12-14,34-36,38-46.
func ResolveLibrarySurface(graph LinkReachabilityGraph, surface LibraryBinarySurface) (ResolvedLibrarySurface, error) {
	if surface.ID == "" || surface.Origin == "" || surface.Scope != graph.Scope || (surface.Kind != OutputStaticLibrary && surface.Kind != OutputSharedLibrary) {
		return ResolvedLibrarySurface{}, fmt.Errorf("library surface requires identity, origin, matching artifact scope and reusable library output kind")
	}
	base, err := AnalyzeLinkReachability(graph)
	if err != nil {
		return ResolvedLibrarySurface{}, err
	}
	known := map[ArchiveSymbol]bool{}
	for _, symbol := range graph.Nodes {
		known[symbol] = true
	}
	entries := canonicalArchiveSymbols(surface.Entries)
	augmented := graph
	augmented.Roots = append([]LinkRoot(nil), base.Roots...)
	roots := map[LinkRootIdentity]LinkRoot{}
	for _, root := range base.Roots {
		roots[root.ID] = root
	}
	for _, entry := range entries {
		if !known[entry] {
			return ResolvedLibrarySurface{}, fmt.Errorf("library surface names an absent or invalid canonical graph node")
		}
		root := LinkRoot{
			ID: librarySurfaceRootIdentity(surface, entry), Kind: LinkRootLibrarySurface, Symbol: entry,
			Reason: fmt.Sprintf("binary surface %q required by %q", surface.ID, surface.Origin),
		}
		if previous, exists := roots[root.ID]; exists {
			if previous != root {
				return ResolvedLibrarySurface{}, fmt.Errorf("library surface root conflicts with an existing requirement %q", root.ID)
			}
			continue
		}
		augmented.Roots = append(augmented.Roots, root)
		roots[root.ID] = root
	}
	reachability, err := AnalyzeLinkReachability(augmented)
	if err != nil {
		return ResolvedLibrarySurface{}, err
	}
	surface.Entries = entries
	return ResolvedLibrarySurface{Surface: surface, Reachability: reachability}, nil
}

// librarySurfaceRootIdentity gives each scoped owner requirement and symbol its
// own stable root key. Framing prevents separator/concatenation collisions;
// multiple origins remain independent explicit requirements for one symbol.
// This private serialization is neither a source nor object-format spelling.
// Rules: rules/compiler/linking.md — §§34-36,46.
func librarySurfaceRootIdentity(surface LibraryBinarySurface, entry ArchiveSymbol) LinkRootIdentity {
	digest := sha256.New()
	for _, part := range []string{"sec.library-surface-root.v1", surface.Scope, string(surface.ID), string(surface.Kind), surface.Origin, entry.Native.String(), entry.ForeignProvider, entry.ForeignName} {
		writeSymbolIdentityPart(digest, part)
	}
	return LinkRootIdentity("library-surface:" + hex.EncodeToString(digest.Sum(nil)))
}
