package main

import (
	"strings"
	"testing"

	"sec/internal/linking"
	"sec/internal/sema"
)

// A planned runtime facility becomes a link requirement when a component
// provides it. One that nothing provides stops the link: Sema should have
// rejected the program, so it is never dropped in silence.
// Rules: rules/compiler/linking.md — §§ 17, 38–39; rules/compiler/initialization.md — §§ 8–16.
func TestPlannedRuntimeFacilitiesAreLinkRequirements(t *testing.T) {
	environment, err := linking.ResolveLinkEnvironment("x86_64-pc-linux-gnu")
	if err != nil {
		t.Fatal(err)
	}
	job := linkJob{startup: &sema.ProgramInitializationPlan{Runtime: []sema.RuntimeRequirement{{Facility: sema.RuntimeAllocator, Reason: "a list in main"}}}}
	requirements, err := linkRequirements(job, environment)
	if err != nil || len(requirements) != 1 {
		t.Fatal(requirements, err)
	}
	if got := requirements[0]; got.Kind != linking.LinkRootRuntime || got.Facility != environment.CLibrary || got.Reason != "a list in main" {
		t.Fatal(got)
	}
	job.startup.Runtime = append(job.startup.Runtime, sema.RuntimeRequirement{Facility: sema.RuntimeTaskScheduler, Reason: "a task spawned in main"})
	if _, err = linkRequirements(job, environment); err == nil || !strings.Contains(err.Error(), "TaskScheduler") || !strings.Contains(err.Error(), "a task spawned in main") {
		t.Fatal(err)
	}
}
