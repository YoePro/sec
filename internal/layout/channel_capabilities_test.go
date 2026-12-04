package layout

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Every optional combination needs its own immutable target-bound proof;
// provenance is inspectable but never part of semantic reuse identity.
// Rules: rules/concurrency/channels.md §§6,24,45,56; rules/platform/platform_model.md §23.
func TestChannelCapabilityContracts(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		base := atomicTestPlan()
		base.PointerWidthBits = width
		for mask := ChannelFeatures(0); mask < 16; mask++ {
			for _, state := range []CapabilityAvailability{CapabilityUnknown, CapabilitySupported, CapabilityUnsupported} {
				fact := ChannelCapability{Features: mask, Availability: state, Provenance: "synthetic test contract", Reason: "not implemented"}
				if state == CapabilitySupported {
					fact.DefaultMaxSenders = 2
					fact.MaxSenders = 8
					fact.MonotonicClock = true
					fact.ISRSafeNonblockingSend = true
				}
				input := []ChannelCapability{fact}
				plan, err := base.WithChannelCapabilities(input)
				if err != nil {
					t.Fatal(width, mask, state, err)
				}
				input[0].MaxSenders = 999
				got, err := plan.ChannelCapability(mask)
				if err != nil || got != fact {
					t.Fatal(got, err)
				}
				out := plan.Channels.Facts()
				out[0].Reason = "mutated"
				if again, _ := plan.ChannelCapability(mask); again != fact {
					t.Fatal("mutable query")
				}
				if unknown, err := plan.ChannelCapability(mask ^ 1); err != nil || unknown.Availability != CapabilityUnknown {
					t.Fatal("subset support inferred", unknown, err)
				}
				before := plan.Fingerprints()
				fact.Provenance = "different producer description"
				fact.Reason = "different explanation"
				other, err := base.WithChannelCapabilities([]ChannelCapability{fact})
				if err != nil || other.Fingerprints() != before {
					t.Fatal("provenance changed reuse", err)
				}
				if state == CapabilityUnknown && before != base.Fingerprints() {
					t.Fatal("explicit Unknown changed meaning")
				}
				if state != CapabilityUnknown {
					plain := base.Fingerprints()
					if before.Memory == plain.Memory || before.Runtime == plain.Runtime || before.Execution == plain.Execution || before.Layout != plain.Layout || before.ABI != plain.ABI || before.Architecture != plain.Architecture {
						t.Fatal("wrong fingerprint dependency domains")
					}
				}
				encoded, err := json.Marshal(plan.Channels)
				if err != nil {
					t.Fatal(err)
				}
				if err = json.Unmarshal(encoded, &plan.Channels); err == nil {
					t.Fatal("untrusted evidence installed")
				}
				if again, _ := plan.ChannelCapability(mask); again != got {
					t.Fatal("rejected JSON mutated evidence")
				}
				changed := plan
				changed.Profile = "other"
				if _, err := changed.ChannelCapability(mask); err == nil {
					t.Fatal("profile mismatch accepted")
				}
				changed = plan
				changed.TargetArch = "other"
				if _, err := changed.ChannelCapability(mask); err == nil {
					t.Fatal("target mismatch accepted")
				}
			}
		}
	}
}

// Invalid evidence is rejected atomically; positive clock/ISR prerequisites and
// bounded sender layouts cannot be replaced by a feature name or empty proof.
// Rules: rules/concurrency/channels.md §§6,24,45,56.
func TestChannelCapabilityRejectsMalformedEvidence(t *testing.T) {
	base := atomicTestPlan()
	valid := ChannelCapability{Availability: CapabilitySupported, DefaultMaxSenders: 2, MaxSenders: 8, Provenance: "synthetic"}
	for _, change := range []func(*ChannelCapability){
		func(f *ChannelCapability) { f.Features = 16 },
		func(f *ChannelCapability) { f.Availability = "maybe" },
		func(f *ChannelCapability) { f.Provenance = " " },
		func(f *ChannelCapability) { f.DefaultMaxSenders = 0 },
		func(f *ChannelCapability) { f.MaxSenders = 1 },
		func(f *ChannelCapability) { f.Features = ChannelExpiration },
		func(f *ChannelCapability) { f.Features = ChannelISRSafeSend },
		func(f *ChannelCapability) { f.Availability = CapabilityUnknown },
		func(f *ChannelCapability) { f.Availability = CapabilityUnsupported; f.Reason = "" },
	} {
		bad := valid
		change(&bad)
		prefix := valid
		prefix.Features = ChannelStatistics
		if plan, err := base.WithChannelCapabilities([]ChannelCapability{prefix, bad}); err == nil || !reflect.DeepEqual(plan, ResolvedScalarPlan{}) {
			t.Fatal("partial or invalid evidence accepted", bad, err)
		}
	}
	if _, err := base.WithChannelCapabilities([]ChannelCapability{valid, valid}); err == nil {
		t.Fatal("duplicate accepted")
	}
	base.PointerWidthBits = 32
	valid.MaxSenders = 1 << 32
	if _, err := base.WithChannelCapabilities([]ChannelCapability{valid}); err == nil {
		t.Fatal("target uint overflow accepted")
	}
	if _, err := base.ChannelCapability(16); err == nil {
		t.Fatal("unknown feature accepted")
	}
	base.Profile = ""
	if _, err := base.WithChannelCapabilities(nil); err == nil {
		t.Fatal("missing profile accepted")
	}
}

// Canonical order and independent capability tables survive composition.
// Rules: rules/concurrency/channels.md §56; rules/platform/target_profiles.md §31.
func TestChannelCapabilityCanonicalComposition(t *testing.T) {
	base := atomicTestPlan()
	a := ChannelCapability{Features: ChannelStatistics, Availability: CapabilityUnsupported, Provenance: "test", Reason: "no statistics"}
	b := ChannelCapability{Features: ChannelRevocation, Availability: CapabilityUnsupported, Provenance: "test", Reason: "no revocation"}
	first, err := base.WithChannelCapabilities([]ChannelCapability{a, b})
	if err != nil {
		t.Fatal(err)
	}
	second, err := base.WithChannelCapabilities([]ChannelCapability{b, a})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Channels.Facts(), second.Channels.Facts()) || first.Fingerprints() != second.Fingerprints() {
		t.Fatal("order-dependent contracts")
	}
	combined, err := first.WithPhysicalThreadCapability(PhysicalThreadCapability{Availability: PhysicalThreadSupported, Provenance: "independent thread contract"})
	if err != nil || combined.Validate() != nil {
		t.Fatal("nested independent capability snapshots", err)
	}
	if got, err := combined.ChannelCapability(ChannelRevocation); err != nil || got != b {
		t.Fatal(got, err)
	}
}

// Mutable layout inputs must not rewrite the frozen selected-plan binding.
// Rules: rules/concurrency/channels.md §56; rules/platform/target_profiles.md §31.
func TestChannelCapabilityFreezesAlignmentBinding(t *testing.T) {
	for _, atomic := range []bool{false, true} {
		base := atomicTestPlan()
		key := StorageRepresentation{Class: IntegerStorage, WidthBits: 64}
		alignments := ScalarAlignments{key: 8}
		if atomic {
			base.AtomicAlignments = alignments
		} else {
			base.Alignments = alignments
		}
		plan, err := base.WithChannelCapabilities([]ChannelCapability{{Availability: CapabilitySupported, DefaultMaxSenders: 2, MaxSenders: 8, Provenance: "synthetic"}})
		if err != nil {
			t.Fatal(err)
		}
		alignments[key] = 16
		if _, err := plan.ChannelCapability(0); err == nil {
			t.Fatal("alignment mutation rewrote proof binding", atomic)
		}
	}
}
