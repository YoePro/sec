package sema

import (
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Only a hosted program returns to an environment that runs the shutdown
// phases. A freestanding or embedded profile refuses a static whose value
// needs destruction instead of leaving it alive.
// Rules: rules/platform/target_profiles.md — § 11; rules/memory/destruction.md — § 23(3)-(4).
func TestStaticDestructionFollowsTheProfile(t *testing.T) {
	const source = "module main\n\ntype Res struct {\n    Value: int,\n}\n\nimpl Res {\n    free {\n        self.Value = 0\n    }\n}\n\nstatic let Handle := Res { Value: 1 }\n\nfn main() int {\n    return 0\n}\n"
	for _, test := range []struct{ profile, capability string }{
		{"hosted", "supported"}, {"freestanding", ""}, {"embedded", ""}, {"", "unresolved"},
	} {
		a := NewAnalyzer()
		a.AssumeAllocationPolicy(test.profile)
		if errors := a.Analyze(parseTestingRunProgram(t, source)); len(errors) != 0 {
			t.Fatal(errors)
		}
		_, shutdown, errors := a.ProgramPlans(ProgramTargetCommand, "main", lexer.Token{})
		if test.capability == "" {
			if len(errors) != 1 || errors[0].ID != diagnostics.ProgramStaticDestructionUnsupported {
				t.Errorf("%s: errors = %v", test.profile, errors)
			}
			continue
		}
		statics, _ := a.StaticsToDestroy(nil)
		if len(errors) != 0 || facilityCapabilityText(shutdown.StaticDestructionCapability) != test.capability || len(statics) != 1 {
			t.Errorf("%q: %v, %v, %v", test.profile, errors, shutdown, statics)
		}
	}
}
