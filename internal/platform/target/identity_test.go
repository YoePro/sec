package target

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestTargetIdentityResolution exercises the real registry boundary rather than
// treating lexical normalization as proof of membership or compiler support.
// Rules: rules/platform/platform_model.md §§15-16,21.
func TestTargetIdentityResolution(t *testing.T) {
	for _, definition := range Definitions() {
		request := Target{OS: definition.OS, Arch: definition.Arch}
		got, err := ResolveIdentity(request)
		if err != nil || !reflect.DeepEqual(got, definition) {
			t.Fatalf("%v: %+v, %v", request, got, err)
		}
		if definition.OS == "macos" {
			request.OS = "darwin"
			alias, err := ResolveIdentity(request)
			if err != nil || !reflect.DeepEqual(alias, got) {
				t.Fatal("alias produced a different definition", request, err)
			}
			found, ok := Find(request)
			if !ok || !reflect.DeepEqual(found, got) {
				t.Fatal("direct lookup bypassed canonical resolution", request)
			}
			plan, err := alias.ScalarPlan()
			canonical, canonicalErr := got.ScalarPlan()
			if (err == nil) != (canonicalErr == nil) || err == nil && !reflect.DeepEqual(plan, canonical) {
				t.Fatal("alias changed semantic plan", request, err, canonicalErr)
			}
		}
	}
	for _, request := range []Target{{}, {OS: "linux"}, {Arch: "amd64"}, {OS: "LINUX", Arch: "amd64"}, {OS: "linux", Arch: " AMD64"}, {OS: "linux", Arch: "x64"}, {OS: "not-an-os", Arch: "amd64"}} {
		got, err := ResolveIdentity(request)
		var failure *IdentityResolutionError
		if !errors.As(err, &failure) || failure.Kind != UnknownTargetIdentity || !reflect.DeepEqual(got, Definition{}) || failure.Requested != request {
			t.Fatalf("unknown %v: %+v, %v", request, got, err)
		}
		if _, ok := Find(request); ok {
			t.Fatal("unknown identity resolved", request)
		}
	}
}

// TestTargetIdentityAmbiguity rejects duplicate identities, retaining all
// candidates in deterministic order rather than selecting the first definition.
// Rules: rules/platform/platform_model.md §§16-18,21,28.
func TestTargetIdentityAmbiguity(t *testing.T) {
	registry := []Definition{
		{OS: "macos", Arch: "amd64", LLVMTriple: "z-triple", ABI: "z-abi"},
		{OS: "macos", Arch: "amd64", LLVMTriple: "a-triple", ABI: "a-abi"},
	}
	request := Target{OS: "darwin", Arch: "amd64"}
	var message string
	for i := 0; i < 2; i++ {
		got, err := resolveIdentity(registry, request)
		var failure *IdentityResolutionError
		if !errors.As(err, &failure) || failure.Kind != AmbiguousTargetIdentity || !reflect.DeepEqual(got, Definition{}) ||
			failure.Canonical != (Target{OS: "macos", Arch: "amd64"}) || len(failure.Candidates) != 2 || !slices.IsSorted(failure.Candidates) {
			t.Fatalf("ambiguous lookup: %+v, %v", got, err)
		}
		if i == 0 {
			message = err.Error()
		} else if err.Error() != message {
			t.Fatal("diagnostic depends on registry order", message, err)
		}
		if got, ok := parseTargetSpelling(registry, "darwin-amd64"); ok || got != (Target{}) {
			t.Fatal("parser selected ambiguous definition", got)
		}
		slices.Reverse(registry)
	}
	if _, err := resolveIdentity([]Definition{registry[0], registry[0]}, request); err == nil {
		t.Fatal("identical duplicate identities accepted")
	}
}

// TestTargetSpellingAmbiguity considers all hyphen splits and rejects two
// registered interpretations, even when either is encountered first.
// Rules: rules/platform/platform_model.md §§16,21,28.
func TestTargetSpellingAmbiguity(t *testing.T) {
	registry := []Definition{{OS: "board", Arch: "v1-cpu"}, {OS: "board-v1", Arch: "cpu"}}
	for i := 0; i < 2; i++ {
		if got, ok := parseTargetSpelling(registry, "board-v1-cpu"); ok || got != (Target{}) {
			t.Fatal("ambiguous segmentation accepted", got)
		}
		slices.Reverse(registry)
	}
	registry = []Definition{{OS: "rt-os", Arch: "cpu-v1"}, {OS: "rt-os", Arch: "arm32"}}
	for spelling, want := range map[string]Target{"rt-os-cpu-v1": {OS: "rt-os", Arch: "cpu-v1"}, "rt-os-arm": {OS: "rt-os", Arch: "arm32"}} {
		if got, ok := parseTargetSpelling(registry, spelling); !ok || got != want {
			t.Fatalf("%q: %v %v, want %v", spelling, got, ok, want)
		}
	}
	// An unknown spelling can be parsed for a useful error, but cannot resolve.
	unknown, ok := Parse("not-an-os-amd64")
	if !ok || !strings.Contains(unknown.OS, "not-an-os") {
		t.Fatal("lost unknown target spelling for diagnostics", unknown, ok)
	}
	if _, err := ResolveIdentity(unknown); err == nil {
		t.Fatal("syntactic parsing qualified an unknown identity")
	}
}
