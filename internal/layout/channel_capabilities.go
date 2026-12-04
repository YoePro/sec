package layout

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// ChannelFeatures identifies one exact optional-feature combination. Support
// for separate features never proves that their combination is implementable.
// Rules: rules/concurrency/channels.md §§5–6,56.
type ChannelFeatures uint8

const (
	ChannelRevocation ChannelFeatures = 1 << iota
	ChannelExpiration
	ChannelISRSafeSend
	ChannelStatistics
	channelFeatureMask = ChannelRevocation | ChannelExpiration | ChannelISRSafeSend | ChannelStatistics
)

// ChannelCapability is producer evidence for a complete combination contract.
// Sender limits include the initial Tx. Clock/ISR guarantees are affirmative
// requirements for the corresponding features, never inferred from host APIs.
// Rules: rules/concurrency/channels.md §§6,19,24,45,56.
type ChannelCapability struct {
	Features                               ChannelFeatures
	Availability                           CapabilityAvailability
	DefaultMaxSenders, MaxSenders          uint64
	MonotonicClock, ISRSafeNonblockingSend bool
	Provenance, Reason                     string
}

// ChannelCapabilities holds immutable target/profile-bound producer facts.
// Missing combinations remain Unknown; serialized inspection cannot install
// trusted evidence. No registered target gains support by default.
// Rules: rules/concurrency/channels.md §56; rules/platform/target_profiles.md §31.
type ChannelCapabilities struct{ snapshot *channelCapabilitySnapshot }
type channelCapabilitySnapshot struct {
	plan  ResolvedScalarPlan
	facts []ChannelCapability
}

// WithChannelCapabilities validates and freezes exact combination contracts.
// Positive support requires a bounded sender layout and all feature prerequisites.
// Rules: rules/concurrency/channels.md §§6,24,45,56.
func (p ResolvedScalarPlan) WithChannelCapabilities(facts []ChannelCapability) (ResolvedScalarPlan, error) {
	if err := p.Validate(); err != nil {
		return ResolvedScalarPlan{}, err
	}
	if strings.TrimSpace(p.Profile) == "" {
		return ResolvedScalarPlan{}, fmt.Errorf("channel capabilities require a resolved target profile")
	}
	copyFacts := append([]ChannelCapability(nil), facts...)
	seen := map[ChannelFeatures]bool{}
	for _, f := range copyFacts {
		if f.Features & ^channelFeatureMask != 0 || seen[f.Features] {
			return ResolvedScalarPlan{}, fmt.Errorf("invalid or duplicate channel feature combination %d", f.Features)
		}
		seen[f.Features] = true
		switch f.Availability {
		case CapabilityUnknown:
			if f.DefaultMaxSenders != 0 || f.MaxSenders != 0 || f.MonotonicClock || f.ISRSafeNonblockingSend {
				return ResolvedScalarPlan{}, fmt.Errorf("unknown channel contract cannot assert implementation facts")
			}
		case CapabilitySupported, CapabilityUnsupported:
			if strings.TrimSpace(f.Provenance) == "" {
				return ResolvedScalarPlan{}, fmt.Errorf("known channel contract requires provenance")
			}
			if f.Availability == CapabilityUnsupported {
				if strings.TrimSpace(f.Reason) == "" {
					return ResolvedScalarPlan{}, fmt.Errorf("unsupported channel contract requires a reason")
				}
				break
			}
			if f.DefaultMaxSenders < 1 || f.MaxSenders < f.DefaultMaxSenders {
				return ResolvedScalarPlan{}, fmt.Errorf("supported channel contract requires valid default/maximum sender counts")
			}
			if p.PointerWidthBits < 64 && f.MaxSenders>>p.PointerWidthBits != 0 {
				return ResolvedScalarPlan{}, fmt.Errorf("channel sender limit does not fit target uint")
			}
			if f.Features&ChannelExpiration != 0 && !f.MonotonicClock {
				return ResolvedScalarPlan{}, fmt.Errorf("channel Expiration requires a monotonic clock contract")
			}
			if f.Features&ChannelISRSafeSend != 0 && !f.ISRSafeNonblockingSend {
				return ResolvedScalarPlan{}, fmt.Errorf("channel ISRSafeSend requires an ISR-safe nonblocking send contract")
			}
		default:
			return ResolvedScalarPlan{}, fmt.Errorf("invalid channel availability %q", f.Availability)
		}
	}
	sort.Slice(copyFacts, func(i, j int) bool { return copyFacts[i].Features < copyFacts[j].Features })
	p.Channels = ChannelCapabilities{snapshot: &channelCapabilitySnapshot{plan: capabilityPlanBase(p), facts: copyFacts}}
	return p, nil
}

// validateFor prevents capability reuse after any selected plan fact changes.
// Rules: rules/concurrency/channels.md §56; rules/platform/target_profiles.md §31.
func (c ChannelCapabilities) validateFor(p ResolvedScalarPlan) error {
	if c.snapshot != nil && !reflect.DeepEqual(capabilityPlanBase(p), c.snapshot.plan) {
		return fmt.Errorf("channel capability snapshot belongs to a different resolved target/profile plan")
	}
	return nil
}

// Facts returns detached, canonically ordered inspection records.
// Rules: rules/platform/platform_model.md §23; rules/concurrency/channels.md §56.
func (c ChannelCapabilities) Facts() []ChannelCapability {
	if c.snapshot == nil {
		return nil
	}
	return append([]ChannelCapability(nil), c.snapshot.facts...)
}

// ChannelCapability queries the exact combination without subset/host inference.
// Rules: rules/concurrency/channels.md §§6(5),56.
func (p ResolvedScalarPlan) ChannelCapability(features ChannelFeatures) (ChannelCapability, error) {
	unknown := ChannelCapability{Features: features, Availability: CapabilityUnknown}
	if features & ^channelFeatureMask != 0 {
		return unknown, fmt.Errorf("invalid channel feature combination %d", features)
	}
	if err := p.Validate(); err != nil {
		return unknown, err
	}
	for _, f := range p.Channels.Facts() {
		if f.Features == features {
			return f, nil
		}
	}
	return unknown, nil
}

// MarshalJSON exposes evidence for inspection without establishing authority.
// Rules: rules/platform/platform_model.md §23.
func (c ChannelCapabilities) MarshalJSON() ([]byte, error) { return json.Marshal(c.Facts()) }

// UnmarshalJSON permits the absent null field on an unresolved plan, refuses
// untrusted evidence and leaves existing snapshots intact.
// Rules: rules/platform/platform_model.md §23; rules/concurrency/channels.md §56.
func (c *ChannelCapabilities) UnmarshalJSON(data []byte) error {
	if c.snapshot == nil && bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	return fmt.Errorf("channel capability evidence is read-only")
}

// semanticFacts excludes descriptive provenance and explicit Unknown from reuse.
// Rules: rules/platform/platform_model.md §23; rules/concurrency/channels.md §56.
func (c ChannelCapabilities) semanticFacts() []ChannelCapability {
	var facts []ChannelCapability
	for _, f := range c.Facts() {
		if f.Availability == CapabilityUnknown {
			continue
		}
		f.Provenance, f.Reason = "", ""
		facts = append(facts, f)
	}
	return facts
}
