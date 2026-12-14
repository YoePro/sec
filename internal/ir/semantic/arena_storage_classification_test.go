package semantic

import (
	"strings"
	"testing"
)

// TestArenaCanonicalBackingClassification rejects fabricated storage evidence
// for every Arena operation and preserves fixed/static and target-space plans.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§9–10,18,126;
// rules/memory/storage.md — §§9,13–16.
func TestArenaCanonicalBackingClassification(t *testing.T) {
	for _, kind := range []OpKind{OpArenaCreateBorrowed, OpArenaCreateOwnedFixed, OpArenaCreateGrowable,
		OpArenaNew, OpArenaAlloc, OpArenaReset, OpArenaRelease, OpArenaDestroy} {
		for _, test := range []struct {
			name   string
			mutate func(*BackingMetadata)
		}{
			{"automatic-origin", func(b *BackingMetadata) { b.Origin = "Automatic" }},
			{"unknown-origin", func(b *BackingMetadata) { b.Origin = "Unknown" }},
			{"invented-origin", func(b *BackingMetadata) { b.Origin = "ArenaLike" }},
			{"movable", func(b *BackingMetadata) { b.Stability = "Movable" }},
			{"unknown-stability", func(b *BackingMetadata) { b.Stability = "Unknown" }},
			{"unknown-authority", func(b *BackingMetadata) { b.Authority = "Unknown" }},
			{"invented-authority", func(b *BackingMetadata) { b.Authority = "ProviderMagic" }},
			{"invented-memory-space", func(b *BackingMetadata) { b.Space = "heap-ish" }},
		} {
			t.Run(string(kind)+"/"+test.name, func(t *testing.T) {
				m, op := arenaOperationFixture(kind, 64)
				if err := Verify(m); err != nil {
					t.Fatal("invalid baseline", err)
				}
				test.mutate(op.Backing)
				if err := Verify(m); err == nil || !strings.Contains(err.Error(), "canonical storage classification") {
					t.Fatalf("fabricated storage contract accepted or wrong rejection: %v", err)
				}
			})
		}
	}
	for _, test := range []struct{ stability, authority, space string }{
		{"Stable", "ExternalOwner", "ordinary"},
		{"Fixed", "StaticDomain", "ordinary"},
		{"Fixed", "Platform", "mmio"},
		{"Stable", "ExternalOwner", "target:scratch"},
	} {
		t.Run(test.stability+"/"+test.authority+"/"+test.space, func(t *testing.T) {
			m, op := arenaOperationFixture(OpArenaReset, 64)
			op.Backing.Stability, op.Backing.Authority, op.Backing.Space = test.stability, test.authority, test.space
			if err := Verify(m); err != nil {
				t.Fatal("valid logical storage contract rejected", err)
			}
		})
	}
}
