package testsupport

import (
	"fmt"
	"strings"
)

// ImplementationPathExpectation declares the compiler path and ordered completed
// checkpoints a test must exercise. ForbiddenPaths and ForbidFallback are explicit
// metadata, not guesses based on successful output or backend text formatting.
// This is an in-memory test contract, not a persistent metadata format.
// Rules: rules/compiler/compiler_testing.md §§20,23,47,53–54.
type ImplementationPathExpectation struct {
	RequiredPath   string
	RequiredStages []string
	ForbiddenPaths []string
	ForbidFallback bool
}

type ImplementationStageStatus string

const (
	ImplementationStageCompleted ImplementationStageStatus = "completed"
	ImplementationStageFailed    ImplementationStageStatus = "failed"
)

// ImplementationPathEvent is an actual observed tool/pass completion in one test
// attempt. The producer must observe execution, not synthesize events from the
// expected path or a produced artifact. Fallback describes alternative execution,
// independently of the spelling of its path. No stage is inferred from filenames.
// Rules: rules/compiler/compiler_testing.md §§47(1)–(5),54.
type ImplementationPathEvent struct {
	Path     string
	Stage    string
	Status   ImplementationStageStatus
	Fallback bool
}

// CheckImplementationPath rejects results produced through a forbidden or missing
// route. A failed stage, attempt-only record, empty trace or out-of-order required
// checkpoints cannot certify the replacement implementation. Tests retain their
// independent semantic/output oracle: path evidence alone never proves correctness.
// Rules: rules/compiler/compiler_testing.md §§20,23,47,53–54;
// codex.md — One compilation track (MD-101).
func CheckImplementationPath(want ImplementationPathExpectation, events []ImplementationPathEvent) error {
	if strings.TrimSpace(want.RequiredPath) == "" || len(want.RequiredStages) == 0 {
		return fmt.Errorf("implementation path needs an explicit path and required stages")
	}
	if len(want.RequiredStages) > 128 || len(events) > 4096 {
		return fmt.Errorf("implementation path evidence exceeds bounded stage/event limits")
	}
	required := map[string]bool{}
	for _, stage := range want.RequiredStages {
		if strings.TrimSpace(stage) == "" || required[stage] {
			return fmt.Errorf("required implementation stages must be nonempty and unique")
		}
		required[stage] = true
	}
	forbidden := map[string]bool{}
	for _, path := range want.ForbiddenPaths {
		if strings.TrimSpace(path) == "" || forbidden[path] || path == want.RequiredPath {
			return fmt.Errorf("forbidden implementation paths must be unique, nonempty and distinct from the required path")
		}
		forbidden[path] = true
	}
	next := 0
	for index, event := range events {
		if strings.TrimSpace(event.Path) == "" || strings.TrimSpace(event.Stage) == "" {
			return fmt.Errorf("implementation event %d lacks actual path or stage", index)
		}
		if event.Status != ImplementationStageCompleted && event.Status != ImplementationStageFailed {
			return fmt.Errorf("implementation event %d has unknown completion status %q", index, event.Status)
		}
		if forbidden[event.Path] {
			return fmt.Errorf("forbidden implementation path %q executed", event.Path)
		}
		if want.ForbidFallback && (event.Fallback || event.Path != want.RequiredPath) {
			return fmt.Errorf("fallback/alternative implementation path %q executed", event.Path)
		}
		if event.Path != want.RequiredPath {
			continue
		}
		if event.Status != ImplementationStageCompleted {
			return fmt.Errorf("required implementation path %q failed at %q", event.Path, event.Stage)
		}
		if next < len(want.RequiredStages) && event.Stage == want.RequiredStages[next] {
			next++
			continue
		}
		// Earlier repeated checkpoints are harmless; a later checkpoint before its
		// prerequisite cannot be repaired by appending an unrelated successful trace.
		for later := next + 1; later < len(want.RequiredStages); later++ {
			if event.Stage == want.RequiredStages[later] {
				return fmt.Errorf("required implementation checkpoint %q executed before %q", event.Stage, want.RequiredStages[next])
			}
		}
	}
	if next != len(want.RequiredStages) {
		return fmt.Errorf("missing completed checkpoint %q on required path %q", want.RequiredStages[next], want.RequiredPath)
	}
	return nil
}
