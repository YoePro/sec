package semantic

import (
	"strings"
	"testing"

	"sec/internal/sema"
)

// TestArenaBackingFactsRequireResolvedStorage guards the builder/verifier
// boundary: absent storage facts must not become an ordinary borrowed buffer,
// and an unresolved provider must not acquire a valid backing classification.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§9–20,110–116.
func TestArenaBackingFactsRequireResolvedStorage(t *testing.T) {
	for _, test := range []struct {
		name   string
		kind   OpKind
		mutate func(*sema.ResolvedArenaOperationPlan)
	}{
		{"borrowed", OpArenaNew, nil},
		{"missing-origin", OpArenaNew, func(p *sema.ResolvedArenaOperationPlan) { p.StorageOrigin = "" }},
		{"missing-stability", OpArenaNew, func(p *sema.ResolvedArenaOperationPlan) { p.AddressStability = "" }},
		{"missing-memory-space", OpArenaNew, func(p *sema.ResolvedArenaOperationPlan) { p.MemorySpace = sema.AddressSpaceNone }},
		{"unresolved-provider", OpArenaCreateOwnedFixed, func(p *sema.ResolvedArenaOperationPlan) {
			p.BackingRelation, p.ReclamationAuthority = sema.BackingRelationOwned, sema.ReclamationUnknown
			p.MemorySpace = sema.AddressSpaceNone
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			module, op := arenaOperationFixture(test.kind, 64)
			if err := Verify(module); err != nil {
				t.Fatal("invalid baseline", err)
			}
			plan := sema.ResolvedArenaOperationPlan{InvalidationDomain: 5,
				StorageOrigin: sema.StorageOriginArena, BackingRelation: sema.BackingRelationBorrowed,
				ReclamationAuthority: sema.ReclamationExternalOwner,
				AddressStability:     sema.AddressStabilityStable, MemorySpace: sema.AddressSpaceOrdinary}
			transition := sema.BackingTransitionNone
			if test.kind == OpArenaCreateOwnedFixed {
				transition = sema.BackingTransitionEstablishDomain
			}
			if test.mutate != nil {
				test.mutate(&plan)
			}
			op.Backing = arenaBackingFacts(plan, transition)
			err := Verify(module)
			if test.mutate == nil {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "canonical storage classification") {
				t.Fatalf("unresolved storage became usable: %v", err)
			}
		})
	}
}
