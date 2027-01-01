package target

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// The table in the rulebook is the matrix: every row is a capability, in the
// same order, with the same disposition in every family.
// Rules: rules/platform/target_profiles.md — § 6.
func TestFamilyBaselinesEqualTheRulebook(t *testing.T) {
	text, err := os.ReadFile("../../../rules/platform/target_profiles.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(text), "## 6. Sec 0.1 baseline matrix")
	section, _, _ = strings.Cut(section, "## 7.")
	dispositions := map[string]ProfileDisposition{
		"Required": DispositionRequired, "EnabledIfSupported": DispositionEnabledIfSupported,
		"Disabled": DispositionDisabled, "TargetDefined": DispositionTargetDefined,
	}
	rows := [][]string{}
	for _, line := range strings.Split(section, "\n") {
		if strings.HasPrefix(line, "| ") && !strings.HasPrefix(line, "| Capability") {
			rows = append(rows, strings.Split(line, "|"))
		}
	}
	capabilities := layout.ProfileCapabilityList()
	if len(rows) != len(capabilities) || len(familyBaselines) != len(capabilities) {
		t.Fatalf("%d rows in the rulebook, %d in the compiler, %d capabilities", len(rows), len(familyBaselines), len(capabilities))
	}
	for index, capability := range capabilities {
		for column, family := range ProfileFamilies() {
			want := dispositions[strings.TrimSpace(rows[index][column+2])]
			if got := family.Baseline(capability); got != want || want == "" {
				t.Errorf("%s, %s (%s): %q, want %q", family, capability, strings.TrimSpace(rows[index][1]), got, want)
			}
		}
	}
}

// Every registered target with an architecture resolves every capability, and
// what its family requires is enabled. The plan carries the same states, and
// they survive being written and read.
// Rules: rules/platform/target_profiles.md — §§ 5, 6, 28, 30, 38.
func TestEveryTargetResolvesItsCapabilities(t *testing.T) {
	const enabled, missing = "supported enabled", "unsupported disabled"
	want := map[ProfileFamily]map[layout.ProfileCapability]string{
		FamilyHosted: {
			layout.CapabilityProcessLifecycle: enabled, layout.CapabilityNativeThreads: enabled, layout.CapabilityTaskScheduler: enabled,
			layout.CapabilityDetachedExecution: enabled, layout.CapabilityInterrupts: missing, layout.CapabilityDeviceAccess: missing,
			layout.CapabilityDynamicLinking: enabled, layout.CapabilityStaticDestruction: enabled,
		},
		// Tasks do not make threads (§ 8).
		FamilyRTOS: {
			layout.CapabilityTasks: enabled, layout.CapabilityTaskScheduler: enabled, layout.CapabilityTaskLocalStorage: enabled,
			layout.CapabilityNativeThreads: missing, layout.CapabilityDetachedExecution: missing, layout.CapabilityProcessLifecycle: missing,
			layout.CapabilityInterrupts: enabled, layout.CapabilityStaticDestruction: missing,
		},
		FamilyBareMetal: {
			layout.CapabilityTasks: "unknown disabled", layout.CapabilityTaskScheduler: "unknown disabled",
			layout.CapabilityNativeThreads: missing, layout.CapabilityDynamicLinking: missing, layout.CapabilityStaticDestruction: missing,
			layout.CapabilityAtomics: enabled, layout.CapabilitySafetySemantics: enabled, layout.CapabilityPanicStrategy: enabled,
		},
	}
	for _, definition := range Definitions() {
		if definition.Arch == "any" {
			continue
		}
		name := definition.OS + "-" + definition.Arch
		profile, err := ResolveTargetProfile(definition, "", "", "")
		if err != nil || !profile.Capabilities.Resolved() {
			t.Fatalf("%s: %+v, %v", name, profile.Capabilities, err)
		}
		plan, err := definition.ScalarPlan()
		if err != nil || plan.Capabilities != profile.Capabilities {
			t.Errorf("%s: the plan has %+v, %v", name, plan.Capabilities, err)
		}
		for capability, text := range want[profile.BaseProfileFamily] {
			state := profile.Capability(capability)
			if got := string(state.Availability) + " " + string(state.Activation); got != text {
				t.Errorf("%s: %s is %s, want %s", name, capability, got, text)
			}
		}
		for _, capability := range layout.ProfileCapabilityList() {
			if profile.BaseProfileFamily.Baseline(capability) == DispositionRequired && !profile.Capability(capability).AllowsUse() {
				t.Errorf("%s: required %s is off", name, capability)
			}
		}
		device := layout.RequirementValid
		if profile.BaseProfileFamily == FamilyHosted || strings.HasPrefix(definition.Arch, "wasm") {
			device = layout.RequirementInvalid
		}
		if got := profile.Capability(layout.CapabilityDeviceAccess).Requirement(); got != device {
			t.Errorf("%s: device access is %s", name, got)
		}
		encoded, err := json.Marshal(profile.Capabilities)
		var read layout.ProfileCapabilities
		if err != nil || json.Unmarshal(encoded, &read) != nil || read != profile.Capabilities {
			t.Errorf("%s: read %+v from %s, %v", name, read, encoded, err)
		}
	}
}

// An RTOS has to schedule tasks; native threads do not stand in for them, and
// what the family leaves to the target has to be chosen. Nothing is guessed.
// Rules: rules/platform/target_profiles.md — §§ 4, 5, 8, 38.
func TestRTOSNeedsATaskScheduler(t *testing.T) {
	definition := targetByOSArch(t, "freertos", "cortex-m4")
	heap := layout.CapabilityState{Availability: layout.CapabilityUnknown, Activation: layout.CapabilityDisabled}
	for _, test := range []struct {
		name, contains string
		change         func(*platformFacilities)
	}{
		{"no tasks", "needs the platform's tasks", func(f *platformFacilities) { f.Available[layout.CapabilityTasks] = layout.CapabilityUnsupported }},
		{"unknown scheduler", "task-scheduler", func(f *platformFacilities) { delete(f.Available, layout.CapabilityTaskScheduler) }},
		{"threads instead", "needs the platform's tasks", func(f *platformFacilities) {
			delete(f.Available, layout.CapabilityTasks)
			f.Available[layout.CapabilityNativeThreads] = layout.CapabilitySupported
			f.TargetDefined[layout.CapabilityNativeThreads] = layout.CapabilityEnabled
		}},
		{"no choice", "native-threads", func(f *platformFacilities) { delete(f.TargetDefined, layout.CapabilityNativeThreads) }},
	} {
		facts := definition.platformFacilities()
		test.change(&facts)
		states, err := resolveCapabilities(FamilyRTOS, facts, heap)
		cause := diagnostics.PlatformCauseOf(err)
		if err == nil || !strings.Contains(err.Error(), test.contains) || cause != diagnostics.MissingRequiredCapability || states != (layout.ProfileCapabilities{}) {
			t.Errorf("%s: %v, %v", test.name, err, cause)
		}
	}
}

// Detached execution needs something that can run detached, a shutdown that
// reaches it and a cancellation it can be given. Tasks alone are not enough.
// Rules: rules/platform/target_profiles.md — §§ 8, 20; rules/compiler/initialization.md — § 31.
func TestDetachedExecutionNeedsShutdownAndCancellation(t *testing.T) {
	definition := targetByOSArch(t, "linux", "amd64")
	heap := layout.CapabilityState{Availability: layout.CapabilityUnknown, Activation: layout.CapabilityDisabled}
	tasks := []layout.ProfileCapability{layout.CapabilityTasks, layout.CapabilityTaskScheduler}
	for _, test := range []struct {
		name   string
		change func(*platformFacilities)
		want   bool
	}{
		{"hosted system", func(*platformFacilities) {}, true},
		{"no shutdown", func(f *platformFacilities) { f.DetachedShutdown = false }, false},
		{"no cancellation", func(f *platformFacilities) { f.DetachedCancellation = false }, false},
		{"threads only", func(f *platformFacilities) {
			for _, capability := range tasks {
				f.Available[capability] = layout.CapabilityUnsupported
			}
		}, true},
		{"nothing runs", func(f *platformFacilities) {
			for _, capability := range append(tasks, layout.CapabilityNativeThreads) {
				f.Available[capability] = layout.CapabilityUnsupported
			}
		}, false},
	} {
		facts := definition.platformFacilities()
		test.change(&facts)
		states, err := resolveCapabilities(FamilyHosted, facts, heap)
		if err != nil || states.State(layout.CapabilityDetachedExecution).AllowsUse() != test.want {
			t.Errorf("%s: %v, %v", test.name, states.State(layout.CapabilityDetachedExecution), err)
		}
	}
	// A target that could enable it still cannot without the contracts.
	facts := targetByOSArch(t, "freertos", "cortex-m4").platformFacilities()
	facts.TargetDefined[layout.CapabilityDetachedExecution] = layout.CapabilityEnabled
	if _, err := resolveCapabilities(FamilyRTOS, facts, heap); err == nil || !strings.Contains(err.Error(), "detached-execution") {
		t.Errorf("detached execution without shutdown: %v", err)
	}
	facts.DetachedShutdown, facts.DetachedCancellation = true, true
	if states, err := resolveCapabilities(FamilyRTOS, facts, heap); err != nil || !states.State(layout.CapabilityDetachedExecution).AllowsUse() {
		t.Errorf("detached execution with its contracts: %v", err)
	}
}

// A profile is composed from one fact per capability. Changing the fact of one
// capability changes that row and the rows that are defined by it, in every
// family, and a second resolution gives the same result. So no component can
// inherit from another or overwrite it later.
// Rules: rules/platform/platform_model.md — § 17; rules/platform/target_profiles.md — §§ 5, 6, 23.
func TestProfileCompositionHasOneOwnerPerFact(t *testing.T) {
	heap := layout.CapabilityState{Availability: layout.CapabilityUnknown, Activation: layout.CapabilityDisabled}
	// Detached execution is the only row that is derived from others.
	derived := map[layout.ProfileCapability][]layout.ProfileCapability{
		layout.CapabilityTasks:         {layout.CapabilityDetachedExecution},
		layout.CapabilityNativeThreads: {layout.CapabilityDetachedExecution},
	}
	for _, definition := range []Definition{targetByOSArch(t, "linux", "amd64"), targetByOSArch(t, "freertos", "cortex-m4"), targetByOSArch(t, "baremetal", "cortex-m4")} {
		family, err := definition.ProfileFamily()
		if err != nil {
			t.Fatal(err)
		}
		before, err := resolveCapabilities(family, definition.platformFacilities(), heap)
		if err != nil {
			t.Fatal(err)
		}
		for range 20 {
			if again, err := resolveCapabilities(family, definition.platformFacilities(), heap); err != nil || again != before {
				t.Fatalf("%s: a second resolution gives %+v, %v", family, again, err)
			}
		}
		for _, changed := range layout.ProfileCapabilityList() {
			for _, availability := range []layout.CapabilityAvailability{layout.CapabilitySupported, layout.CapabilityUnsupported, layout.CapabilityUnknown} {
				facts, own := definition.platformFacilities(), heap
				facts.Available[changed] = availability
				if changed == layout.CapabilityHeapAllocation {
					own.Availability = availability
				}
				after, err := resolveCapabilities(family, facts, own)
				if err != nil {
					if availability == layout.CapabilitySupported {
						t.Errorf("%s: supporting %s fails: %v", family, changed, err)
					}
					continue
				}
				for _, capability := range layout.ProfileCapabilityList() {
					if capability != changed && !slices.Contains(derived[changed], capability) && after.State(capability) != before.State(capability) {
						t.Errorf("%s: %s of %s changed %s", family, availability, changed, capability)
					}
				}
			}
		}
	}
}
