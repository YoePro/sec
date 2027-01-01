package target

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sec/internal/layout"
)

// Every record states all facts, belongs to one registered hosted target and is
// that target's only default. Nothing else gets a provider: a target is not
// qualified by being hosted, by its operating system or by its architecture.
// Rules: rules/platform/target_profiles.md — §§ 41(5), 41A(1)-(3).
func TestSystemHeapCatalog(t *testing.T) {
	bound := map[string]layout.HeapProvider{}
	for _, record := range systemHeapRecords {
		if err := record.Validate(); err != nil {
			t.Error(err)
		}
		if bound[record.Triple].Present() {
			t.Errorf("%s has two records", record.Triple)
		}
		bound[record.Triple] = record
	}
	for _, definition := range Definitions() {
		if definition.Arch == "any" {
			continue
		}
		name := definition.OS + "-" + definition.Arch
		profile, err := ResolveTargetProfile(definition, "", "", "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		record := bound[definition.LLVMTriple]
		delete(bound, definition.LLVMTriple)
		if profile.Heap != record || plan.Heap != record {
			t.Errorf("%s: the profile has %q, the plan %q, the catalog %q", name, profile.Heap.Identity(), plan.Heap.Identity(), record.Identity())
		}
		want := layout.AllocationAvailabilityUnknown
		if record.Present() {
			want = layout.AllocationSupported
			if profile.BaseProfileFamily != FamilyHosted || profile.ProviderIdentity != layout.SystemHeapContract ||
				profile.AllocationActivation != layout.AllocationEnabled || profile.AllocationContextKind != layout.AllocationCompilerContext {
				t.Errorf("%s: %+v", name, profile)
			}
		}
		if profile.AllocationAvailability != want {
			t.Errorf("%s: allocation is %s, want %s", name, profile.AllocationAvailability, want)
		}
		_, err = ResolveTargetProfile(definition, "", "hosted", layout.SystemHeapContract)
		if (err == nil) != record.Present() {
			t.Errorf("%s: an explicit system heap gives %v", name, err)
		}
	}
	for triple := range bound {
		t.Errorf("the record for %s belongs to no registered target", triple)
	}
}

// Selecting a provider does not enable a disabled profile, and noalloc needs
// none. A target whose allocator is known to break the contract is unsupported.
// Rules: rules/platform/target_profiles.md — §§ 41(3), 41A(2)-(3), (10).
func TestSystemHeapNeedsPermission(t *testing.T) {
	linux := targetByOSArch(t, "linux", "amd64")
	noalloc, err := ResolveTargetProfile(linux, "", "noalloc", "")
	if err != nil || noalloc.Heap.Present() || noalloc.ActiveHeap().Present() || noalloc.ProviderIdentity != "" {
		t.Errorf("noalloc: %+v, %v", noalloc, err)
	}
	named := noalloc
	named.Heap = systemHeapRecords[0]
	if named.ActiveHeap().Present() || ValidateTargetProfile(linux, named) == nil {
		t.Error("a record enabled allocation that the profile has turned off")
	}
	arm := targetByOSArch(t, "linux", "arm64")
	incompatibleSystemHeaps[arm.LLVMTriple] = "its allocator does not return null"
	defer delete(incompatibleSystemHeaps, arm.LLVMTriple)
	baseline, err := ResolveTargetProfile(arm, "", "", "")
	if err != nil || baseline.AllocationAvailability != layout.AllocationUnsupported || baseline.AllocationActivation != layout.AllocationDisabled {
		t.Errorf("incompatible: %+v, %v", baseline, err)
	}
	if _, err := ResolveTargetProfile(arm, "", "hosted", layout.SystemHeapContract); err == nil || !strings.Contains(err.Error(), "does not return null") {
		t.Errorf("incompatible: %v", err)
	}
}

// A record of another target, ABI or data model is refused, and so is one with
// a missing fact.
// Rules: rules/platform/target_profiles.md — § 41A(1), (4).
func TestSystemHeapBindingBelongsToItsTarget(t *testing.T) {
	linux := targetByOSArch(t, "linux", "amd64")
	for name, change := range map[string]func(*layout.HeapProvider){
		"target":          func(h *layout.HeapProvider) { h.Triple = "aarch64-unknown-linux-gnu" },
		"ABI":             func(h *layout.HeapProvider) { h.ABI = "musl" },
		"pointer width":   func(h *layout.HeapProvider) { h.PointerBits = 32 },
		"size width":      func(h *layout.HeapProvider) { h.SizeBits, h.ExtentBits = 32, 31 },
		"extent":          func(h *layout.HeapProvider) { h.SizeBits = 32 },
		"alignment":       func(h *layout.HeapProvider) { h.MaximumAlignment = 24 },
		"weak alignment":  func(h *layout.HeapProvider) { h.MaximumAlignment = 16 },
		"block alignment": func(h *layout.HeapProvider) { h.BlockAlignment = 2 * h.MaximumAlignment },
		"release":         func(h *layout.HeapProvider) { h.Release = "" },
		"reclamation":     func(h *layout.HeapProvider) { h.IndividualReclamation = false },
		"growth":          func(h *layout.HeapProvider) { h.NonrelocatingArenaChunks = false },
		"qualification":   func(h *layout.HeapProvider) { h.Qualification = "" },
		"runtime version": func(h *layout.HeapProvider) { h.RuntimeSince = "" },
	} {
		record := systemHeapRecords[0]
		change(&record)
		withProviders(t, linux.LLVMTriple, systemHeapCatalogs([]layout.HeapProvider{record})[record.Triple])
		allocationProviderCatalogs[linux.LLVMTriple] = []AllocationProvider{{ID: layout.SystemHeapContract, Modes: []string{"hosted"}, Default: true, Provenance: "test", Heap: record}}
		if _, err := ResolveTargetProfile(linux, "", "hosted", layout.SystemHeapContract); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if profile, err := ResolveTargetProfile(linux, "", "", ""); err == nil && profile.Heap.Present() {
			t.Errorf("%s: the default uses it", name)
		}
	}
	plan, err := targetByOSArch(t, "linux", "arm64").ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	plan.Heap = systemHeapRecords[0]
	if err := targetByOSArch(t, "linux", "arm64").VerifyPlan(plan); err == nil {
		t.Error("a plan took the record of another target")
	}
}

// Every field of a record changes its identity, and with it the profile and
// the memory, runtime and link domains of the plan. Nothing else of the plan
// depends on it. Reading a written record gives the same identity.
// Rules: rules/platform/target_profiles.md — §§ 33, 41A(1), (9); rules/platform/platform_model.md — § 23.
func TestSystemHeapRecordIdentity(t *testing.T) {
	linux := targetByOSArch(t, "linux", "amd64")
	record := systemHeapRecords[0]
	plan, err := linux.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	before := plan.Fingerprints()
	for index := range reflect.TypeFor[layout.HeapProvider]().NumField() {
		changed := record
		field := reflect.ValueOf(&changed).Elem().Field(index)
		switch field.Kind() {
		case reflect.String:
			field.SetString(field.String() + "x")
		case reflect.Bool:
			field.SetBool(!field.Bool())
		default:
			field.SetUint(field.Uint() + 1)
		}
		name := reflect.TypeFor[layout.HeapProvider]().Field(index).Name
		if changed.Digest() == record.Digest() || changed.Identity() == record.Identity() {
			t.Errorf("%s is no part of the identity", name)
		}
		other := plan
		other.Heap = changed
		after := other.Fingerprints()
		if after.Memory == before.Memory || after.Runtime == before.Runtime || after.Link == before.Link || after.Plan == before.Plan {
			t.Errorf("%s does not reach the plan", name)
		}
		if after.Layout != before.Layout || after.ABI != before.ABI || after.Architecture != before.Architecture || after.Execution != before.Execution {
			t.Errorf("%s reaches a domain that does not depend on it", name)
		}
	}
	encoded, err := json.Marshal(record)
	var read layout.HeapProvider
	if err != nil || json.Unmarshal(encoded, &read) != nil || read.Identity() != record.Identity() {
		t.Errorf("read %+v, %v", read, err)
	}
	profile, err := ResolveTargetProfile(linux, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := requireProfileFingerprints(t, linux, profile)
	record.Revision++
	withProviders(t, linux.LLVMTriple, systemHeapCatalogs([]layout.HeapProvider{record})[linux.LLVMTriple])
	if ValidateTargetProfile(linux, profile) == nil {
		t.Error("a profile with the old record is still valid")
	}
	if profile, err = ResolveTargetProfile(linux, "", "", ""); err != nil {
		t.Fatal(err)
	}
	second := requireProfileFingerprints(t, linux, profile)
	if first.Allocation == second.Allocation || first.Profile == second.Profile || first.Resources != second.Resources || first.Identity != second.Identity {
		t.Errorf("a new record gives %+v after %+v", second, first)
	}
}

// A test may bind a heap of its own to a target. The plan then allocates, under
// an identity that no qualified record has, and the target is as before
// afterwards.
// Rules: rules/platform/target_profiles.md — § 41A(10).
func TestBindTestHeapIsSeparateFromTheCatalog(t *testing.T) {
	platform := Target{OS: "linux", Arch: "armv7"}
	definition, _ := Find(platform)
	resolve := func() layout.ResolvedScalarPlan {
		t.Helper()
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	before := resolve()
	release, err := BindTestHeap(platform)
	if err != nil {
		t.Fatal(err)
	}
	bound := resolve()
	release()
	if !bound.AllocationCapabilities().HasActiveArenaContext() || !strings.Contains(bound.Heap.Identity(), "/test-heap-1/") ||
		bound.Heap.Qualification != "none: bound by a test" || bound.Fingerprints().Link == before.Fingerprints().Link {
		t.Errorf("the test heap is %q with %+v", bound.Heap.Identity(), bound.AllocationCapabilities())
	}
	if after := resolve(); after.Heap.Present() || after.AllocationCapabilities() != before.AllocationCapabilities() || after.Fingerprints() != before.Fingerprints() {
		t.Error("the target keeps the heap of the test")
	}
	if _, err := BindTestHeap(Target{OS: "linux", Arch: "none"}); err == nil {
		t.Error("an unknown target got a heap")
	}
}
