package layout

import "testing"

// TestUTCWallClockCapability grants the clock to hosted plans only and leaves
// every other plan unresolved.
//
// Rules:
//   - rules/platform/platform_model.md — § 14.1
func TestUTCWallClockCapability(t *testing.T) {
	for _, test := range []struct {
		os, profile string
		allowed     bool
	}{
		{"linux", "hosted", true},
		{"windows", "hosted", true},
		{"baremetal", "freestanding", false},
		{"unknown", "freestanding", false},
		{"unknown", "hosted", false},
		{"freertos", "rtos", false},
		{"linux", "", false},
		{"", "hosted", false},
	} {
		state := ResolvedScalarPlan{TargetOS: test.os, Profile: test.profile}.UTCWallClock()
		if !state.Availability.Valid() || state.AllowsUse() != test.allowed {
			t.Errorf("%s/%s: %+v", test.os, test.profile, state)
		}
	}
}
