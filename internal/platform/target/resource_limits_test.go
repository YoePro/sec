package target

import (
	"encoding/json"
	"math/big"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sec/internal/layout"
)

// TestResourceLimitStates distinguishes finite zero, policy-unlimited and
// unavailable knowledge; only a known finite bound can certify finite demand.
// Rules: rules/platform/target_profiles.md §§14-15,17,22.
func TestResourceLimitStates(t *testing.T) {
	zero, err := NewKnownResourceLimit[ResourceBytes](big.NewInt(0), "device zero-byte budget")
	if err != nil {
		t.Fatal(err)
	}
	finite, err := NewKnownResourceLimit[ResourceBytes](big.NewInt(32768), "device heap budget")
	if err != nil {
		t.Fatal(err)
	}
	noLimit, err := NewNoDeclaredResourceLimit[ResourceBytes]("profile imposes no finite heap limit")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		limit ResourceLimit[ResourceBytes]
		state ResourceLimitState
		known bool
		proof [6]bool
	}{
		{"zero value", ResourceLimit[ResourceBytes]{}, UnknownLimit, false, [6]bool{}},
		{"explicit unknown", NewUnknownResourceLimit[ResourceBytes]("runtime publishes no bound"), UnknownLimit, false, [6]bool{}},
		{"no declared limit", noLimit, NoDeclaredLimit, false, [6]bool{}},
		{"finite zero", zero, KnownLimit, true, [6]bool{false, false, true, false, false, false}},
		{"finite positive", finite, KnownLimit, true, [6]bool{false, false, true, true, true, false}},
	} {
		t.Run(test.name, func(t *testing.T) {
			bound, known := test.limit.FiniteBound()
			if test.limit.State() != test.state || known != test.known || (bound != nil) != known {
				t.Fatalf("state=%s bound=%v known=%t", test.limit.State(), bound, known)
			}
			for i, demand := range []*big.Int{nil, big.NewInt(-1), big.NewInt(0), big.NewInt(1), big.NewInt(32768), big.NewInt(32769)} {
				want := test.proof[i]
				if got := test.limit.ProvesWithinFiniteLimit(demand); got != want {
					t.Fatalf("demand %v: proof=%t want %t", demand, got, want)
				}
			}
		})
	}
	for _, value := range []*big.Int{nil, big.NewInt(-1)} {
		if _, err := NewKnownResourceLimit[ResourceCount](value, "project"); err == nil {
			t.Fatal("accepted missing/negative known bound")
		}
	}
	if _, err := NewKnownResourceLimit[ResourceCount](big.NewInt(1), " \n"); err == nil {
		t.Fatal("accepted a supplied finite fact without provenance")
	}
	if _, err := NewNoDeclaredResourceLimit[ResourceCount](""); err == nil {
		t.Fatal("accepted an unlimited policy claim without provenance")
	}
	counts := reflect.TypeOf(ResourceLimit[ResourceCount]{})
	bytes := reflect.TypeOf(ResourceLimit[ResourceBytes]{})
	if counts.AssignableTo(bytes) || bytes.AssignableTo(counts) || counts.ConvertibleTo(bytes) || bytes.ConvertibleTo(counts) {
		t.Fatal("count and byte resource domains are interchangeable")
	}
}

// TestResourceLimitsSnapshotAndConcurrency verifies arbitrary-precision facts
// cannot change through constructor inputs, numeric queries or profile copies.
// Rules: rules/platform/target_profiles.md §§14-15,21,23.
func TestResourceLimitsSnapshotAndConcurrency(t *testing.T) {
	value := new(big.Int).Lsh(big.NewInt(1), 200)
	want := value.String()
	limit, err := NewKnownResourceLimit[ResourceBytes](value, "device:large-budget")
	if err != nil {
		t.Fatal(err)
	}
	value.SetInt64(0)
	snapshot := limit.Snapshot()
	*snapshot.Value = "0"
	snapshot.Provenance = "changed copy"
	profile := ResolvedTargetProfile{ResourceLimits: ProfileResourceLimits{HeapBudget: limit}}
	copy := profile
	copy.ResourceLimits.HeapBudget = ResourceLimit[ResourceBytes]{}
	if profile.ResourceLimits.HeapBudget.State() != KnownLimit || copy.ResourceLimits.HeapBudget.State() != UnknownLimit {
		t.Fatal("profile copies share mutable constraints")
	}
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := 0; j < 32; j++ {
				bound, ok := profile.ResourceLimits.HeapBudget.FiniteBound()
				if !ok || bound.String() != want || limit.Provenance() != "device:large-budget" {
					t.Error("resource snapshot changed")
					return
				}
				bound.SetInt64(9)
			}
		}()
	}
	workers.Wait()
}

// TestResourceLimitTransport preserves explicit units, states, provenance and
// large values; malformed transport cannot replace a previously valid fact.
// Rules: rules/platform/target_profiles.md §§14-15,21-22.
func TestResourceLimitTransport(t *testing.T) {
	large := new(big.Int).Lsh(big.NewInt(1), 200)
	known, _ := NewKnownResourceLimit[ResourceBytes](large, "target/runtime")
	unlimited, _ := NewNoDeclaredResourceLimit[ResourceBytes]("profile")
	for _, limit := range []ResourceLimit[ResourceBytes]{known, unlimited, {}, NewUnknownResourceLimit[ResourceBytes]("missing device fact")} {
		encoded, err := json.Marshal(limit)
		if err != nil {
			t.Fatal(err)
		}
		var decoded ResourceLimit[ResourceBytes]
		if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != limit {
			t.Fatalf("round trip %s: %+v %v", encoded, decoded, err)
		}
		if !strings.Contains(string(encoded), `"unit":"bytes"`) || !strings.Contains(string(encoded), `"state":"`+string(limit.State())+`"`) {
			t.Fatalf("implicit/missing domain or state: %s", encoded)
		}
		var count ResourceLimit[ResourceCount]
		if err := json.Unmarshal(encoded, &count); err == nil {
			t.Fatal("byte fact was accepted in a count domain")
		}
	}
	for _, bad := range []string{
		`null`, `{}`, `[]`,
		`{"unit":"bytes"}`, `{"state":"UnknownLimit"}`,
		`{"state":"UnknownLimit","unit":"count"}`,
		`{"state":"unlimited","unit":"bytes"}`,
		`{"state":"KnownLimit","unit":"bytes","provenance":"x"}`,
		`{"state":"KnownLimit","unit":"bytes","value":"3"}`,
		`{"state":"KnownLimit","unit":"bytes","value":3,"provenance":"x"}`,
		`{"state":"NoDeclaredLimit","unit":"bytes","value":"3","provenance":"x"}`,
		`{"state":"UnknownLimit","unit":"bytes","value":"0"}`,
		`{"state":"UnknownLimit","unit":"bytes","value":null}`,
		`{"state":"UnknownLimit","unit":"bytes","provenance":null}`,
		`{"state":"KnownLimit","unit":"bytes","value":"1","value":"2","provenance":"x"}`,
		`{"state":"KnownLimit","state":"UnknownLimit","unit":"bytes","value":"1","provenance":"x"}`,
		`{"state":"UnknownLimit","unit":"bytes","extra":true}`,
		`{"state":"UnknownLimit","unit":"bytes"} {}`,
	} {
		decoded := known
		if err := json.Unmarshal([]byte(bad), &decoded); err == nil || decoded != known {
			t.Fatalf("accepted or partially published invalid record %s: %v", bad, err)
		}
	}
	for _, value := range []string{"-1", "+1", "01", "1.0", "1e2", "", " 1"} {
		record := `{"state":"KnownLimit","unit":"bytes","value":"` + value + `","provenance":"x"}`
		decoded := known
		if err := json.Unmarshal([]byte(record), &decoded); err == nil || decoded != known {
			t.Fatalf("accepted noncanonical finite bound %s: %v", record, err)
		}
	}
}

// TestResolvedProfilesKeepResourceLimitsUnknown checks all registered families:
// no resource producer is fabricated from Hosted/RTOS/BareMetal or allocation
// policy, and every transported resource field has an explicit unknown state.
// Rules: rules/platform/target_profiles.md §§14-17,22.
func TestResolvedProfilesKeepResourceLimitsUnknown(t *testing.T) {
	for _, definition := range Definitions() {
		if definition.Profile == "" {
			continue
		}
		profile, err := ResolveTargetProfile(definition, "", "noalloc", "")
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(profile.ResourceLimits)
		if err != nil {
			t.Fatal(err)
		}
		var resources map[string]ResourceLimitSnapshot
		if err := json.Unmarshal(encoded, &resources); err != nil || len(resources) != 11 {
			t.Fatalf("resource snapshot %s: %v", encoded, err)
		}
		for name, record := range resources {
			if record.State != UnknownLimit || record.Value != nil || (record.Unit != "bytes" && record.Unit != "count") {
				t.Fatalf("%s invented %s: %+v", definition.LLVMTriple, name, record)
			}
		}
		known, _ := NewKnownResourceLimit[ResourceBytes](big.NewInt(32768), "test-only budget")
		profile.ResourceLimits.HeapBudget = known
		if profile.AllocationActivation != layout.AllocationDisabled || profile.ProviderIdentity != "" {
			t.Fatal("finite byte budget enabled heap allocation")
		}
		data, err := json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		var restored ResolvedTargetProfile
		if err := json.Unmarshal(data, &restored); err != nil || restored != profile {
			t.Fatalf("profile transport lost explicit resource facts: %v", err)
		}
	}
}
