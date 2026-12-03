package layout

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestExecutionContextVocabulary checks canonical identities against the
// normative list, transport spelling and legacy atomic API type compatibility.
// Rules: rules/platform/target_profiles.md §19; rules/concurrency/atomics.md §37A(8).
func TestExecutionContextVocabulary(t *testing.T) {
	want := [6]ContextID{"Ordinary", "Task", "Thread", "Interrupt", "Startup", "Shutdown"}
	if got := ExecutionContexts(); got != want {
		t.Fatalf("categories = %v, want %v", got, want)
	}
	legacy := [6]AtomicContext{AtomicContextOrdinary, AtomicContextTask, AtomicContextThread, AtomicContextInterrupt, AtomicContextStartup, AtomicContextShutdown}
	if legacy != want || reflect.TypeFor[AtomicContext]() != reflect.TypeFor[ContextID]() {
		t.Fatal("atomic API created a separate vocabulary")
	}
	for _, category := range want {
		if !category.IsCanonical() || category.Validate() != nil {
			t.Fatal("canonical category rejected", category)
		}
		data, err := json.Marshal(category)
		if err != nil || string(data) != `"`+string(category)+`"` {
			t.Fatal("changed transport identity", category, string(data), err)
		}
		var restored ContextID
		if err := json.Unmarshal(data, &restored); err != nil || restored != category {
			t.Fatal("lost category in transport", restored, err)
		}
	}
	detached := ExecutionContexts()
	detached[0] = "caller-invented"
	if ExecutionContexts() != want {
		t.Fatal("caller changed compiler categories")
	}
}

// TestUnresolvedExecutionContext rejects arbitrary names and absent reachability
// without normalizing either into Ordinary or inferring a category from an ID.
// Rules: rules/platform/target_profiles.md §19.
func TestUnresolvedExecutionContext(t *testing.T) {
	for _, category := range []ContextID{"", "ordinary", " Ordinary", "Task ", "thread::main", "IRQ0", "worker-1", "main", "Unknown"} {
		if category.IsCanonical() || category.Validate() == nil {
			t.Fatalf("noncanonical category accepted: %q", category)
		}
		if category == ContextOrdinary {
			t.Fatal("unresolved category became Ordinary")
		}
	}
}
