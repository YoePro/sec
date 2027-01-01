package target

import (
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// familyBaselines is the Sec 0.1 baseline matrix, one column per family.
// Rules: rules/platform/target_profiles.md — § 6.
var familyBaselines = map[layout.ProfileCapability]struct{ Hosted, RTOS, BareMetal ProfileDisposition }{
	layout.CapabilityProcessLifecycle:   {DispositionRequired, DispositionDisabled, DispositionDisabled},
	layout.CapabilityHeapAllocation:     {DispositionEnabledIfSupported, DispositionDisabled, DispositionDisabled},
	layout.CapabilityNativeThreads:      {DispositionEnabledIfSupported, DispositionTargetDefined, DispositionDisabled},
	layout.CapabilityTasks:              {DispositionEnabledIfSupported, DispositionRequired, DispositionDisabled},
	layout.CapabilityTaskScheduler:      {DispositionEnabledIfSupported, DispositionRequired, DispositionDisabled},
	layout.CapabilityDetachedExecution:  {DispositionEnabledIfSupported, DispositionTargetDefined, DispositionDisabled},
	layout.CapabilityThreadLocalStorage: {DispositionEnabledIfSupported, DispositionTargetDefined, DispositionDisabled},
	layout.CapabilityTaskLocalStorage:   {DispositionEnabledIfSupported, DispositionEnabledIfSupported, DispositionDisabled},
	layout.CapabilitySynchronization:    {DispositionEnabledIfSupported, DispositionEnabledIfSupported, DispositionEnabledIfSupported},
	layout.CapabilityAtomics:            {DispositionEnabledIfSupported, DispositionEnabledIfSupported, DispositionEnabledIfSupported},
	layout.CapabilityInterrupts:         {DispositionDisabled, DispositionEnabledIfSupported, DispositionEnabledIfSupported},
	layout.CapabilityDeviceAccess:       {DispositionDisabled, DispositionEnabledIfSupported, DispositionEnabledIfSupported},
	layout.CapabilityDynamicLinking:     {DispositionEnabledIfSupported, DispositionDisabled, DispositionDisabled},
	layout.CapabilityStaticDestruction:  {DispositionEnabledIfSupported, DispositionTargetDefined, DispositionDisabled},
	layout.CapabilitySafetySemantics:    {DispositionRequired, DispositionRequired, DispositionRequired},
	layout.CapabilityPanicStrategy:      {DispositionRequired, DispositionRequired, DispositionRequired},
}

// Baseline is the family's disposition of a capability, empty for an unknown
// family or capability.
// Rules: rules/platform/target_profiles.md — §§ 5, 6.
func (family ProfileFamily) Baseline(capability layout.ProfileCapability) ProfileDisposition {
	row := familyBaselines[capability]
	switch family {
	case FamilyHosted:
		return row.Hosted
	case FamilyRTOS:
		return row.RTOS
	case FamilyBareMetal:
		return row.BareMetal
	}
	return ""
}

// platformFacilities says what a platform can provide, whatever the profile
// permits and whatever this compiler can lower. A capability that is missing
// from Available is Unknown.
// Rules: rules/platform/platform_model.md — §§ 14, 15.
type platformFacilities struct {
	Available map[layout.ProfileCapability]layout.CapabilityAvailability
	// TargetDefined is the platform's own choice for the capabilities that its
	// family leaves to the target. A missing choice stops the resolution.
	TargetDefined map[layout.ProfileCapability]layout.CapabilityActivation
	// Detached execution needs both: a shutdown that reaches the detached work,
	// and a cancellation request that it can be given.
	DetachedShutdown, DetachedCancellation bool
}

// hostedSystems are the operating systems whose processes, threads, thread-local
// storage and shared libraries a hosted Sec program runs on.
// Rules: rules/platform/target_profiles.md — §§ 4, 6, 11.
var hostedSystems = map[string]bool{"linux": true, "macos": true, "windows": true, "freebsd": true, "openbsd": true, "netbsd": true}

// platformFacilities gives the facts of a registered target. The compiler
// itself supplies the safety semantics and a defined panic on every target.
// Every registered architecture has single-copy atomic loads and stores and can
// build synchronization on them or on a critical section; whether one atomic
// operation is proven stays with the atomic capability service.
// Rules: rules/platform/target_profiles.md — §§ 4, 8-13; rules/platform/platform_model.md — § 15;
// rules/concurrency/atomics.md — § 37A(9).
func (definition Definition) platformFacilities() platformFacilities {
	const yes, no = layout.CapabilitySupported, layout.CapabilityUnsupported
	facts := platformFacilities{Available: map[layout.ProfileCapability]layout.CapabilityAvailability{
		layout.CapabilitySafetySemantics: yes, layout.CapabilityPanicStrategy: yes,
		layout.CapabilitySynchronization: yes, layout.CapabilityAtomics: yes,
	}}
	set := func(availability layout.CapabilityAvailability, capabilities ...layout.ProfileCapability) {
		for _, capability := range capabilities {
			facts.Available[capability] = availability
		}
	}
	// An operating system keeps interrupts and devices to itself, and a
	// WebAssembly module has neither.
	processor := !hostedSystems[definition.OS] && !strings.HasPrefix(definition.Arch, "wasm")
	device := no
	if processor {
		device = yes
	}
	set(device, layout.CapabilityInterrupts, layout.CapabilityDeviceAccess)
	switch {
	case hostedSystems[definition.OS]:
		// The system supplies threads and memory for a task scheduler, and a
		// normal exit that can first request cancellation and wait.
		set(yes, layout.CapabilityProcessLifecycle, layout.CapabilityNativeThreads, layout.CapabilityTasks,
			layout.CapabilityTaskScheduler, layout.CapabilityThreadLocalStorage, layout.CapabilityTaskLocalStorage,
			layout.CapabilityDynamicLinking, layout.CapabilityStaticDestruction)
		facts.DetachedShutdown, facts.DetachedCancellation = true, true
	case definition.OS == "freertos":
		// The kernel schedules tasks with their own storage. It has no threads
		// beside them, and no program end that waits for detached work or
		// destroys statics.
		set(yes, layout.CapabilityTasks, layout.CapabilityTaskScheduler, layout.CapabilityTaskLocalStorage)
		set(no, layout.CapabilityProcessLifecycle, layout.CapabilityNativeThreads, layout.CapabilityThreadLocalStorage,
			layout.CapabilityDynamicLinking, layout.CapabilityStaticDestruction)
		facts.TargetDefined = map[layout.ProfileCapability]layout.CapabilityActivation{
			layout.CapabilityNativeThreads: layout.CapabilityDisabled, layout.CapabilityDetachedExecution: layout.CapabilityDisabled,
			layout.CapabilityThreadLocalStorage: layout.CapabilityDisabled, layout.CapabilityStaticDestruction: layout.CapabilityDisabled,
		}
	case definition.Profile == "freestanding":
		set(no, layout.CapabilityProcessLifecycle, layout.CapabilityNativeThreads, layout.CapabilityThreadLocalStorage,
			layout.CapabilityDynamicLinking, layout.CapabilityStaticDestruction)
	}
	return facts
}

// resolveCapabilities applies a family's baseline to what the platform can
// provide. Heap allocation is resolved with its provider and passed in. A
// Required capability without support, or a target-defined one without the
// target's choice, is a configuration error and never becomes a guess.
// Rules: rules/platform/target_profiles.md — §§ 5-8, 23, 38.
func resolveCapabilities(family ProfileFamily, facts platformFacilities, heap layout.CapabilityState) (layout.ProfileCapabilities, error) {
	resolved := layout.ProfileCapabilities{}
	for _, capability := range layout.ProfileCapabilityList() {
		if capability == layout.CapabilityHeapAllocation {
			resolved = resolved.With(capability, heap)
			continue
		}
		availability := facts.Available[capability]
		if capability == layout.CapabilityDetachedExecution {
			// The matrix lists tasks and threads first, so they are resolved.
			availability = facts.detachedExecution(resolved)
		}
		if availability == "" {
			availability = layout.CapabilityUnknown
		}
		disposition, activation := family.Baseline(capability), layout.CapabilityUnresolved
		if disposition == DispositionTargetDefined {
			activation = facts.TargetDefined[capability]
		}
		state, err := disposition.Resolve(availability, activation)
		if err != nil {
			return layout.ProfileCapabilities{}, diagnostics.PlatformErrorf(diagnostics.MissingRequiredCapability, "profile family %s needs the platform's %s: %w", family, capability, err)
		}
		resolved = resolved.With(capability, state)
	}
	return resolved, nil
}

// detachedExecution is supported when something can run detached and the
// platform can both request its cancellation and wait for its cleanup. That
// tasks exist is not enough.
// Rules: rules/platform/target_profiles.md — §§ 8, 20; rules/compiler/initialization.md — §§ 30, 31.
func (facts platformFacilities) detachedExecution(resolved layout.ProfileCapabilities) layout.CapabilityAvailability {
	runs := resolved.State(layout.CapabilityTasks).AllowsUse() || resolved.State(layout.CapabilityNativeThreads).AllowsUse()
	if runs && facts.DetachedShutdown && facts.DetachedCancellation {
		return layout.CapabilitySupported
	}
	return layout.CapabilityUnsupported
}

// Capability answers a query for one capability of the profile.
// Rules: rules/platform/target_profiles.md — § 30.
func (profile ResolvedTargetProfile) Capability(capability layout.ProfileCapability) layout.CapabilityState {
	return profile.Capabilities.State(capability)
}
