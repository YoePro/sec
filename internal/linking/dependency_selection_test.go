package linking

import (
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sec/internal/diagnostics"
)

// TestNativeDependencySelectionUnique merges repeated facts for one qualified
// realization, preserving every origin without treating repeated discovery as
// another provider or relying on search-path order.
// Rules: rules/compiler/linking.md — §§6-7,54-55.
func TestNativeDependencySelectionUnique(t *testing.T) {
	request := NativeDependencySelectionRequest{Environment: "environment", Dependency: "dependency", Candidates: []NativeDependencyCandidate{
		{ID: "candidate", Provider: "provider", Origins: []string{"target-sdk", "package"}},
		{ID: "candidate", Provider: "provider", Origins: []string{"project", "package"}},
	}}
	result, err := ResolveNativeDependency(request)
	if err != nil || len(result.Candidates) != 1 || result.Environment != request.Environment || result.Dependency != request.Dependency || result.Rule != "" || result.Selected.ID != "candidate" || !reflect.DeepEqual(result.Selected.Origins, []string{"package", "project", "target-sdk"}) {
		t.Fatal(result, err)
	}
	result.Selected.Origins[0] = "changed selected view"
	if result.Candidates[0].Origins[0] != "package" || request.Candidates[0].Origins[0] != "target-sdk" {
		t.Fatal("selected evidence aliases another view/input")
	}
	result.Candidates[0].Origins[0] = "changed candidate view"
	fresh, err := ResolveNativeDependency(request)
	if err != nil || fresh.Selected.Origins[0] != "package" {
		t.Fatal("output changed subsequent selection", fresh, err)
	}
}

// TestNativeDependencySelectionAmbiguity rejects every multi-realization set
// without an owning choice, including distinct candidates of one provider.
// Diagnostics preserve all providers/origins in order-independent form.
// Rules: rules/compiler/linking.md — §§55,63-64.2.
func TestNativeDependencySelectionAmbiguity(t *testing.T) {
	request := NativeDependencySelectionRequest{Environment: "environment", Dependency: "compression", Candidates: []NativeDependencyCandidate{
		{ID: "sdk-realization", Provider: "library-a", Origins: []string{"sdk-search", "target"}},
		{ID: "package-realization", Provider: "library-a", Origins: []string{"package-lock"}},
		{ID: "build-realization", Provider: "library-b", Origins: []string{"explicit-build"}},
	}}
	var expected *NativeDependencyResolutionError
	result, err := ResolveNativeDependency(request)
	if !errors.As(err, &expected) || len(expected.Candidates) != 3 || !reflect.DeepEqual(result, NativeDependencySelection{}) {
		t.Fatal("ambiguous dependency selected a winner", result, err)
	}
	definition, ok := diagnostics.Lookup(expected.DiagnosticID())
	if !ok || definition.ID != diagnostics.LinkResolution || expected.Help() == "" {
		t.Fatal("unregistered dependency failure", expected)
	}
	for _, text := range []string{"compression", "environment", "sdk-realization", "package-realization", "build-realization", "library-a", "library-b", "sdk-search", "target", "package-lock", "explicit-build"} {
		if !strings.Contains(expected.Error(), text) {
			t.Fatalf("lost dependency evidence %q: %v", text, expected)
		}
	}
	rng := rand.New(rand.NewSource(55))
	for i := 0; i < 60; i++ {
		rng.Shuffle(len(request.Candidates), func(i, j int) {
			request.Candidates[i], request.Candidates[j] = request.Candidates[j], request.Candidates[i]
		})
		for _, candidate := range request.Candidates {
			rng.Shuffle(len(candidate.Origins), func(i, j int) {
				candidate.Origins[i], candidate.Origins[j] = candidate.Origins[j], candidate.Origins[i]
			})
		}
		var actual *NativeDependencyResolutionError
		if _, err := ResolveNativeDependency(request); !errors.As(err, &actual) || !reflect.DeepEqual(expected, actual) || actual.Error() != expected.Error() {
			t.Fatal("search/registration order changed ambiguity", err)
		}
	}
	request.Candidates = nil
	var missing *NativeDependencyResolutionError
	if _, err := ResolveNativeDependency(request); !errors.As(err, &missing) || len(missing.Candidates) != 0 || !strings.Contains(missing.Error(), "no qualified candidate") {
		t.Fatal("missing dependency confused with ambiguous providers", err)
	}
}

// TestNativeDependencySelectionChoice consumes a scoped owner decision while
// preventing malformed/cross-environment choices from authorizing selection.
// Rules: rules/compiler/linking.md — §§4,55.
func TestNativeDependencySelectionChoice(t *testing.T) {
	request := NativeDependencySelectionRequest{Environment: "environment", Dependency: "dependency", Candidates: []NativeDependencyCandidate{
		{ID: "a", Provider: "one", Origins: []string{"sdk"}},
		{ID: "b", Provider: "two", Origins: []string{"project"}},
	}, Choice: NativeDependencyChoice{Environment: "environment", Dependency: "dependency", Candidate: "b", Rule: "package-provider-lock"}}
	baseline, err := ResolveNativeDependency(request)
	if err != nil || baseline.Selected.ID != "b" || baseline.Rule != request.Choice.Rule || len(baseline.Candidates) != 2 {
		t.Fatal(baseline, err)
	}
	request.Candidates[0], request.Candidates[1] = request.Candidates[1], request.Candidates[0]
	actual, err := ResolveNativeDependency(request)
	if err != nil || !reflect.DeepEqual(baseline, actual) {
		t.Fatal("owning choice depended on list position", actual, err)
	}
	for _, choice := range []NativeDependencyChoice{
		{Environment: "other", Dependency: "dependency", Candidate: "b", Rule: "rule"},
		{Environment: "environment", Dependency: "other", Candidate: "b", Rule: "rule"},
		{Environment: "environment", Dependency: "dependency", Candidate: "absent", Rule: "rule"},
		{Environment: "environment", Dependency: "dependency", Candidate: "b"},
		{Environment: "environment", Dependency: "dependency", Rule: "rule"},
	} {
		request.Choice = choice
		result, err := ResolveNativeDependency(request)
		var failure *NativeDependencyResolutionError
		if err == nil || errors.As(err, &failure) || !reflect.DeepEqual(result, NativeDependencySelection{}) {
			t.Fatal("invalid choice accepted/misclassified", choice, result, err)
		}
	}
}

// TestNativeDependencySelectionMetadata keeps contradictory/unqualified facts
// distinct from legitimate resolution failures, including unused candidates.
// Rules: rules/compiler/linking.md — §§6-7,55.
func TestNativeDependencySelectionMetadata(t *testing.T) {
	valid := NativeDependencyCandidate{ID: "candidate", Provider: "provider", Origins: []string{"project"}}
	for _, request := range []NativeDependencySelectionRequest{
		{Dependency: "dependency", Candidates: []NativeDependencyCandidate{valid}},
		{Environment: "environment", Candidates: []NativeDependencyCandidate{valid}},
		{Environment: "environment", Dependency: "dependency", Candidates: []NativeDependencyCandidate{{Provider: "provider", Origins: []string{"project"}}}},
		{Environment: "environment", Dependency: "dependency", Candidates: []NativeDependencyCandidate{{ID: "candidate", Origins: []string{"project"}}}},
		{Environment: "environment", Dependency: "dependency", Candidates: []NativeDependencyCandidate{{ID: "candidate", Provider: "provider"}}},
		{Environment: "environment", Dependency: "dependency", Candidates: []NativeDependencyCandidate{{ID: "candidate", Provider: "provider", Origins: []string{""}}}},
		{Environment: "environment", Dependency: "dependency", Candidates: []NativeDependencyCandidate{valid, {ID: "candidate", Provider: "different", Origins: []string{"sdk"}}}},
	} {
		result, err := ResolveNativeDependency(request)
		var failure *NativeDependencyResolutionError
		if err == nil || errors.As(err, &failure) || !reflect.DeepEqual(result, NativeDependencySelection{}) {
			t.Fatal("invalid dependency facts accepted/misclassified", result, err)
		}
	}
}

// TestNativeDependencySelectionArchiveConsumer uses a scoped owner decision
// before archive/symbol resolution, so archive ordering cannot pick the logical
// provider. Physical dependency discovery/LinkPlan production remain separate.
// Rules: rules/compiler/linking.md — §§6,27,55.
func TestNativeDependencySelectionArchiveConsumer(t *testing.T) {
	symbol := archiveTestSymbol(t, "dependency-function")
	archives := []StaticArchive{
		{ID: "archive-a", Members: []ArchiveLinkUnit{{ID: "unit-a", Definitions: []ArchiveSymbol{symbol}}}},
		{ID: "archive-b", Members: []ArchiveLinkUnit{{ID: "unit-b", Definitions: []ArchiveSymbol{symbol}}}},
	}
	request := NativeDependencySelectionRequest{Environment: "fixture-environment", Dependency: "logical-library", Candidates: []NativeDependencyCandidate{
		{ID: "archive-a", Provider: "provider-a", Origins: []string{"sdk"}},
		{ID: "archive-b", Provider: "provider-b", Origins: []string{"package"}},
	}, Choice: NativeDependencyChoice{Environment: "fixture-environment", Dependency: "logical-library", Candidate: "archive-b", Rule: "package-provider-lock"}}
	baseline, err := ResolveNativeDependency(request)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			selection, err := ResolveNativeDependency(request)
			if err != nil || !reflect.DeepEqual(baseline, selection) {
				t.Error(selection, err)
			}
		}()
	}
	group.Wait()
	var selected []StaticArchive
	for _, archive := range archives {
		if NativeDependencyCandidateIdentity(archive.ID) == baseline.Selected.ID {
			selected = append(selected, archive)
		}
	}
	result, err := ResolveArtifactSymbols(resolutionTestPolicy(t, OutputExecutable, false), ArchiveSelectionRequest{Roots: []ArchiveSymbol{symbol}, Archives: selected}, nil)
	if err != nil || len(result.Selection.Members) != 1 || result.Selection.Members[0].Archive != "archive-b" {
		t.Fatal("owner-selected provider not preserved by archive closure", result, err)
	}
}
