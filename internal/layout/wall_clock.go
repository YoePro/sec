package layout

// UTCWallClock is the plan's UTCWallClock capability: whether the target
// provides the UTC wall-clock read of the core-only _now value. The hosted
// profile runs on an operating system whose clock every program may read. A
// freestanding or rtos plan names no clock provider, so its capability stays
// unknown and unresolved: never inferred from the CPU or the compiler's host.
//
// Whether the compiler can lower the read for the selected target is a
// separate question (platform_model.md § 15).
//
// Rules:
//   - rules/platform/platform_model.md — §§ 14.1, 15
//   - rules/types/temporal.md — § 3
func (p ResolvedScalarPlan) UTCWallClock() CapabilityState {
	if p.Profile == "hosted" && p.TargetOS != "" && p.TargetOS != "unknown" && p.TargetOS != "baremetal" {
		return CapabilityState{Availability: CapabilitySupported, Activation: CapabilityEnabled}
	}
	return CapabilityState{Availability: CapabilityUnknown, Activation: CapabilityUnresolved}
}
