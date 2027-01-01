package layout

import "fmt"

// ProfileCapability is one row of the target-profile baseline matrix. It says
// what a platform can provide and a profile permits, never that a particular
// operation is proven or that the compiler can already lower it.
// Rules: rules/platform/target_profiles.md — §§ 3, 6; rules/platform/platform_model.md — § 15.
type ProfileCapability uint8

const (
	CapabilityProcessLifecycle ProfileCapability = iota
	CapabilityHeapAllocation
	CapabilityNativeThreads
	CapabilityTasks
	CapabilityTaskScheduler
	CapabilityDetachedExecution
	CapabilityThreadLocalStorage
	CapabilityTaskLocalStorage
	CapabilitySynchronization
	CapabilityAtomics
	CapabilityInterrupts
	CapabilityDeviceAccess
	CapabilityDynamicLinking
	CapabilityStaticDestruction
	CapabilitySafetySemantics
	CapabilityPanicStrategy
	profileCapabilityCount
)

var profileCapabilityNames = [profileCapabilityCount]string{
	"process-lifecycle", "heap-allocation", "native-threads", "tasks", "task-scheduler",
	"detached-execution", "thread-local-storage", "task-local-storage", "synchronization",
	"atomics", "interrupts", "device-access", "dynamic-linking", "static-destruction",
	"safety-semantics", "panic-strategy",
}

// ProfileCapabilityList returns the capabilities in the order of the matrix.
// Rules: rules/platform/target_profiles.md — § 6.
func ProfileCapabilityList() []ProfileCapability {
	list := make([]ProfileCapability, profileCapabilityCount)
	for index := range list {
		list[index] = ProfileCapability(index)
	}
	return list
}

// String is the stable name of the capability.
// Rules: rules/platform/target_profiles.md — § 6.
func (c ProfileCapability) String() string {
	if c >= profileCapabilityCount {
		return fmt.Sprintf("capability(%d)", uint8(c))
	}
	return profileCapabilityNames[c]
}

// ProfileCapabilities holds the resolved state of every capability of one
// profile. It is a value, so a holder cannot change a frozen plan. The zero
// value is a plan without a resolved profile and proves nothing.
// Rules: rules/platform/target_profiles.md — §§ 5, 22, 38.
type ProfileCapabilities struct {
	ProcessLifecycle   CapabilityState
	HeapAllocation     CapabilityState
	NativeThreads      CapabilityState
	Tasks              CapabilityState
	TaskScheduler      CapabilityState
	DetachedExecution  CapabilityState
	ThreadLocalStorage CapabilityState
	TaskLocalStorage   CapabilityState
	Synchronization    CapabilityState
	Atomics            CapabilityState
	Interrupts         CapabilityState
	DeviceAccess       CapabilityState
	DynamicLinking     CapabilityState
	StaticDestruction  CapabilityState
	SafetySemantics    CapabilityState
	PanicStrategy      CapabilityState
}

// states lists the fields in the order of the matrix.
// Rules: rules/platform/target_profiles.md — § 6.
func (c *ProfileCapabilities) states() [profileCapabilityCount]*CapabilityState {
	return [profileCapabilityCount]*CapabilityState{
		&c.ProcessLifecycle, &c.HeapAllocation, &c.NativeThreads, &c.Tasks, &c.TaskScheduler,
		&c.DetachedExecution, &c.ThreadLocalStorage, &c.TaskLocalStorage, &c.Synchronization,
		&c.Atomics, &c.Interrupts, &c.DeviceAccess, &c.DynamicLinking, &c.StaticDestruction,
		&c.SafetySemantics, &c.PanicStrategy,
	}
}

// Resolved reports whether every capability has an explicit state.
// Rules: rules/platform/target_profiles.md — §§ 5, 38.
func (c ProfileCapabilities) Resolved() bool {
	for _, state := range c.states() {
		if !state.Availability.Valid() || !state.Activation.Resolved() {
			return false
		}
	}
	return true
}

// State answers a query for one capability. Without a resolved profile, or
// for an unknown capability, the answer is Unknown.
// Rules: rules/platform/target_profiles.md — §§ 29, 30.
func (c ProfileCapabilities) State(capability ProfileCapability) CapabilityState {
	if capability < profileCapabilityCount {
		if state := c.states()[capability]; state.Availability.Valid() {
			return *state
		}
	}
	return CapabilityState{Availability: CapabilityUnknown}
}

// With returns the capabilities with one state set.
// Rules: rules/platform/target_profiles.md — §§ 5, 23.
func (c ProfileCapabilities) With(capability ProfileCapability, state CapabilityState) ProfileCapabilities {
	*c.states()[capability] = state
	return c
}
