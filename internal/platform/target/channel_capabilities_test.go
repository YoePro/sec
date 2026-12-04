package target

import (
	"sec/internal/layout"
	"testing"
)

// Registry projection carries producer facts without treating native host,
// ordinary atomics or scheduler availability as channel implementation proof.
// Rules: rules/concurrency/channels.md §56; rules/platform/platform_model.md §23.
func TestChannelCapabilityTargetProjection(t *testing.T) {
	for _, definition := range Definitions() {
		plan, err := definition.ScalarPlan()
		if err != nil {
			if len(definition.Channels.Facts()) != 0 {
				t.Fatal("unresolved target contains channel evidence", err)
			}
			continue
		}
		for mask := layout.ChannelFeatures(0); mask < 16; mask++ {
			got, err := plan.ChannelCapability(mask)
			if err != nil || got.Availability != layout.CapabilityUnknown {
				t.Fatal("registered target guessed support", definition.OS, definition.Arch, got, err)
			}
		}
	}
	definition, ok := Find(Target{OS: "linux", Arch: "armv7"})
	if !ok {
		t.Fatal("missing test target")
	}
	base, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	fact := layout.ChannelCapability{Features: layout.ChannelStatistics, Availability: layout.CapabilitySupported, DefaultMaxSenders: 2, MaxSenders: 8, Provenance: "synthetic projection test"}
	bound, err := base.WithChannelCapabilities([]layout.ChannelCapability{fact})
	if err != nil {
		t.Fatal(err)
	}
	definition.Channels = bound.Channels
	projected, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := projected.ChannelCapability(fact.Features); err != nil || got != fact {
		t.Fatal(got, err)
	}
	definition.OS = "other"
	if _, err := definition.ScalarPlan(); err == nil {
		t.Fatal("foreign target retained channel support")
	}
}
