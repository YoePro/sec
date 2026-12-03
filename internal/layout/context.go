package layout

import "fmt"

// ContextID is a compiler-known invocation category shared by target profiles,
// capability requirements and their consumers. It is not a task/thread identity,
// function name, interrupt vector or physical worker. The zero value means that
// the execution category remains unresolved; it never defaults to Ordinary.
// Rules: rules/platform/target_profiles.md §19; rules/concurrency/atomics.md §37A(8).
type ContextID string

const (
	ContextOrdinary  ContextID = "Ordinary"
	ContextTask      ContextID = "Task"
	ContextThread    ContextID = "Thread"
	ContextInterrupt ContextID = "Interrupt"
	ContextStartup   ContextID = "Startup"
	ContextShutdown  ContextID = "Shutdown"
)

// ExecutionContexts returns the canonical categories in a stable compiler order.
// The returned array is detached: consumers cannot change the vocabulary or the
// order used by another analysis. Listing a category establishes no reachability,
// capability, permission or target support for that category.
// Rules: rules/platform/target_profiles.md §§19,36.
func ExecutionContexts() [6]ContextID {
	return [6]ContextID{ContextOrdinary, ContextTask, ContextThread, ContextInterrupt, ContextStartup, ContextShutdown}
}

// IsCanonical recognizes only the six compiler-known categories. Unknown or
// caller-invented names do not acquire Ordinary semantics or become new contexts.
// Rules: rules/platform/target_profiles.md §19; rules/concurrency/atomics.md §37A(8).
func (context ContextID) IsCanonical() bool {
	for _, category := range ExecutionContexts() {
		if context == category {
			return true
		}
	}
	return false
}

// Validate requires a resolved canonical invocation category. Consumers that
// carry unresolved reachability must retain that open obligation separately;
// neither this check nor a string conversion resolves it.
// Rules: rules/platform/target_profiles.md §§19,29; rules/concurrency/atomics.md §37A(8).
func (context ContextID) Validate() error {
	if !context.IsCanonical() {
		return fmt.Errorf("execution context needs a canonical category (Ordinary, Task, Thread, Interrupt, Startup or Shutdown), got %q", context)
	}
	return nil
}
