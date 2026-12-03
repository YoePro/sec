package target

import (
	"reflect"
	"testing"

	"sec/internal/layout"
)

// TestProfileExecutionContexts ensures profile producers and capability
// consumers use one type and exact identities, including startup/shutdown.
// Rules: rules/platform/target_profiles.md §19.
func TestProfileExecutionContexts(t *testing.T) {
	contexts := [6]ContextID{ContextOrdinary, ContextTask, ContextThread, ContextInterrupt, ContextStartup, ContextShutdown}
	if contexts != layout.ExecutionContexts() || reflect.TypeFor[ContextID]() != reflect.TypeFor[layout.AtomicContext]() {
		t.Fatal("profile and capability context vocabularies differ")
	}
	for _, context := range contexts {
		key := layout.AtomicCapabilityKey{Context: context}
		if err := key.Context.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	if err := ContextID("").Validate(); err == nil {
		t.Fatal("profile producer defaulted unresolved reachability to Ordinary")
	}
}

// TestProfileContextRestrictionVocabulary prevents target producers from using a
// second context-policy vocabulary that could re-enable disabled facilities.
// Rules: rules/platform/target_profiles.md §19.
func TestProfileContextRestrictionVocabulary(t *testing.T) {
	var policy ContextCapabilityPolicy = layout.ContextDisableCapability
	if reflect.TypeFor[ContextCapabilityPolicy]() != reflect.TypeFor[layout.ContextCapabilityPolicy]() {
		t.Fatal("profile and capability restriction vocabularies differ")
	}
	global := layout.CapabilityState{Availability: layout.CapabilitySupported, Activation: layout.CapabilityEnabled}
	for _, context := range layout.ExecutionContexts() {
		local, err := global.ForContext(context, policy)
		if err != nil || local.Availability != global.Availability || local.AllowsUse() {
			t.Fatal("context restriction erased support or enabled use", local, err)
		}
		inherited, err := local.ForContext(context, ContextInheritCapability)
		if err != nil || inherited != local {
			t.Fatal("inheritance broadened disabled permission", inherited, err)
		}
	}
}
