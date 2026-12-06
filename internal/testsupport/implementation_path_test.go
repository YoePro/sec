package testsupport

import "testing"

func TestImplementationPathContract(t *testing.T) {
	expected := ImplementationPathExpectation{RequiredPath: "canonical", RequiredStages: []string{"lower", "translate", "object"}, ForbiddenPaths: []string{"legacy"}, ForbidFallback: true}
	event := func(path, stage string) ImplementationPathEvent {
		return ImplementationPathEvent{Path: path, Stage: stage, Status: ImplementationStageCompleted}
	}
	control := []ImplementationPathEvent{event("canonical", "lower"), event("canonical", "translate"), event("canonical", "object")}
	if err := CheckImplementationPath(expected, control); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		events []ImplementationPathEvent
	}{
		{"empty", nil},
		{"old-backend-only", []ImplementationPathEvent{event("legacy", "lower"), event("legacy", "translate"), event("legacy", "object")}},
		{"missing-checkpoint", control[:2]},
		{"wrong-order", []ImplementationPathEvent{control[1], control[0], control[2]}},
		{"fallback-after-required", append(append([]ImplementationPathEvent{}, control...), event("other", "object"))},
		{"fallback-flag-same-name", []ImplementationPathEvent{{Path: "canonical", Stage: "lower", Status: ImplementationStageCompleted, Fallback: true}, control[1], control[2]}},
		{"failed-then-reported-success", append([]ImplementationPathEvent{{Path: "canonical", Stage: "lower", Status: ImplementationStageFailed}}, control...)},
		{"attempt-only", []ImplementationPathEvent{{Path: "canonical", Stage: "lower", Status: "started"}}},
		{"missing-identity", []ImplementationPathEvent{{Stage: "lower", Status: ImplementationStageCompleted}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if CheckImplementationPath(expected, test.events) == nil {
				t.Fatal("wrong implementation certified")
			}
		})
	}
	// The explicit forbidden-path contract applies even when fallback is permitted.
	relaxed := expected
	relaxed.ForbidFallback = false
	if CheckImplementationPath(relaxed, []ImplementationPathEvent{event("legacy", "lower")}) == nil {
		t.Fatal("forbidden path admitted")
	}
	if err := CheckImplementationPath(relaxed, append([]ImplementationPathEvent{event("auxiliary", "inspect")}, control...)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []ImplementationPathExpectation{
		{}, {RequiredPath: "canonical"}, {RequiredPath: "canonical", RequiredStages: []string{""}},
		{RequiredPath: "canonical", RequiredStages: []string{"lower", "lower"}},
		{RequiredPath: "canonical", RequiredStages: []string{"lower"}, ForbiddenPaths: []string{"canonical"}},
		{RequiredPath: "canonical", RequiredStages: []string{"lower"}, ForbiddenPaths: []string{"legacy", "legacy"}},
	} {
		if CheckImplementationPath(want, control) == nil {
			t.Fatal("invalid path metadata admitted")
		}
	}
}
