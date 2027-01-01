package sema

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// channelTargetSource specializes a source fixture without changing its
// runtime-capable capacity or ordinary constructor allocation error channel.
// Rules: rules/concurrency/channels.md §§6,19–20,56.
func channelTargetSource(t *testing.T, mask layout.ChannelFeatures, count uint64, literal bool) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/sema/channel_target_contracts.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(string(data), "return 4", fmt.Sprintf("return %d", count), 1)
	if literal {
		source = strings.Replace(source, "MaxSenders: SenderLimit()", fmt.Sprintf("MaxSenders: %d", count), 1)
	}
	var names []string
	for i, name := range []string{"Revocation", "Expiration", "ISRSafeSend", "Statistics"} {
		if mask&(1<<i) != 0 {
			names = append(names, "ChannelCapability."+name)
		}
	}
	return strings.Replace(source, "Capabilities: {}", "Capabilities: {"+strings.Join(names, ", ")+"}", 1)
}

// analyzeChannelTarget exercises the canonical CTE/configuration pipeline
// under explicitly selected synthetic target facts, never registered support.
// Rules: rules/concurrency/channels.md §§6(3),56; rules/compiler/compile_time_evaluation.md §8(8).
func analyzeChannelTarget(t *testing.T, plan layout.ResolvedScalarPlan, source string) (*Analyzer, *ast.Program, []Error) {
	t.Helper()
	p := parser.New(lexer.NewWithFile(source, "channel-target.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzerWithScalarPlan(plan)
	return a, program, a.Analyze(program)
}

// Every exact set, both target widths, CTE/literal counts and independent
// support states use the same source validator and detached configuration facts.
// Rules: rules/concurrency/channels.md §§6,19,24,45,56.
func TestChannelTargetCapabilityMatrix(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		base := layout.ResolvedScalarPlan{TargetOS: "test-os", TargetArch: "test-arch", Profile: "test-profile", Allocation: layout.AssumedAllocation("test-profile"), PointerWidthBits: width, Endianness: layout.LittleEndian}
		for mask := layout.ChannelFeatures(0); mask < 16; mask++ {
			for _, state := range []layout.CapabilityAvailability{layout.CapabilitySupported, layout.CapabilityUnsupported, layout.CapabilityUnknown} {
				fact := layout.ChannelCapability{Features: mask, Availability: state, Provenance: "synthetic test contract", Reason: "feature combination unavailable"}
				if state == layout.CapabilitySupported {
					fact.DefaultMaxSenders = 2
					fact.MaxSenders = 8
					fact.MonotonicClock = true
					fact.ISRSafeNonblockingSend = true
				}
				facts := []layout.ChannelCapability{fact}
				if mask != 0 {
					facts = append(facts, layout.ChannelCapability{Availability: layout.CapabilitySupported, DefaultMaxSenders: 2, MaxSenders: 8, Provenance: "synthetic base contract"})
				}
				plan, err := base.WithChannelCapabilities(facts)
				if err != nil {
					t.Fatal(err)
				}
				for _, literal := range []bool{false, true} {
					a, program, errs := analyzeChannelTarget(t, plan, channelTargetSource(t, mask, 4, literal))
					calls := channelCalls(program)
					accepted := state == layout.CapabilitySupported || state == layout.CapabilityUnknown && mask == 0
					if !accepted {
						if len(errs) == 0 {
							t.Fatal("unproven feature accepted", width, mask, state)
						}
						for _, e := range errs {
							if e.ID != diagnostics.CompilerCapabilityUnavailable {
								t.Fatal("wrong diagnostic", e)
							}
						}
						if _, ok := a.ResolvedChannelConfigurationOf(calls[0]); ok {
							t.Fatal("invalid constructor published facts")
						}
						continue
					}
					if len(errs) != 0 {
						t.Fatal(width, mask, state, literal, errs)
					}
					configuration, ok := a.ResolvedChannelConfigurationOf(calls[0])
					if !ok || configuration.MaxSenders.Uint64() != 4 || configuration.TargetContract != fact || configuration.PlanFingerprint != plan.Fingerprints().Plan {
						t.Fatal("lost exact contract", configuration, fact)
					}
					configuration.MaxSenders.SetInt64(999)
					if len(configuration.Capabilities) > 0 {
						configuration.Capabilities[0] = "wrong"
					}
					again, _ := a.ResolvedChannelConfigurationOf(calls[0])
					if again.MaxSenders.Uint64() != 4 || reflect.DeepEqual(again.Capabilities, []string{"wrong"}) {
						t.Fatal("mutable query")
					}
					if state == layout.CapabilitySupported || mask != 0 {
						defaulted, ok := a.ResolvedChannelConfigurationOf(calls[1])
						if !ok || defaulted.MaxSenders.Uint64() != 2 || defaulted.TargetContract.Features != 0 {
							t.Fatal("default not plan-derived", defaulted)
						}
					} else if _, ok := a.ResolvedChannelConfigurationOf(calls[1]); ok {
						t.Fatal("unknown profile invented default")
					}
				}
			}
		}
	}
}

// Support for singletons never authorizes their combination; bounds are
// checked on both the literal fast path and the deferred semantic CTE path.
// Rules: rules/concurrency/channels.md §§6(3–7),24,56.
func TestChannelTargetCombinationAndBounds(t *testing.T) {
	base := layout.ResolvedScalarPlan{TargetOS: "test", TargetArch: "test", Profile: "test", Allocation: layout.AssumedAllocation("test"), PointerWidthBits: 64, Endianness: layout.LittleEndian}
	var facts []layout.ChannelCapability
	for _, features := range []layout.ChannelFeatures{0, layout.ChannelRevocation, layout.ChannelStatistics} {
		facts = append(facts, layout.ChannelCapability{Features: features, Availability: layout.CapabilitySupported, DefaultMaxSenders: 2, MaxSenders: 8, Provenance: "synthetic"})
	}
	plan, err := base.WithChannelCapabilities(facts)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		mask  layout.ChannelFeatures
		count uint64
		want  string
	}{{layout.ChannelRevocation | layout.ChannelStatistics, 4, "exact capability combination"}, {0, 9, "exceeds selected target/profile maximum 8"}, {layout.ChannelRevocation, 9, "exceeds selected target/profile maximum 8"}} {
		for _, literal := range []bool{false, true} {
			a, program, errs := analyzeChannelTarget(t, plan, channelTargetSource(t, test.mask, test.count, literal))
			if len(errs) != 1 || errs[0].ID != diagnostics.CompilerCapabilityUnavailable || !strings.Contains(errs[0].Message+errs[0].Help, test.want) {
				t.Fatal(test, literal, errs)
			}
			if _, ok := a.ResolvedChannelConfigurationOf(channelCalls(program)[0]); ok {
				t.Fatal("rejected configuration escaped")
			}
		}
	}
	changed := plan
	changed.Profile = "other"
	_, _, errs := analyzeChannelTarget(t, changed, channelTargetSource(t, layout.ChannelRevocation, 4, false))
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "different resolved target/profile") {
		t.Fatal("stale plan accepted", errs)
	}
}
