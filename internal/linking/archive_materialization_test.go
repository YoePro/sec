package linking

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// archiveGroupFixture models A -> B -> A member dependencies independently of
// declaration order. The unused container needs no physical materialization.
// Rules: rules/compiler/linking.md — §§26-29.
func archiveGroupFixture(t *testing.T) (ArchiveSelectionRequest, []ArchiveArtifact) {
	t.Helper()
	a1, a2, b1, unused := archiveTestSymbol(t, "a1"), archiveTestSymbol(t, "a2"), archiveTestSymbol(t, "b1"), archiveTestSymbol(t, "unused")
	request := ArchiveSelectionRequest{Inputs: []ArchiveLinkUnit{{ID: "main", References: []ArchiveSymbol{a1}}}, Archives: []StaticArchive{
		{ID: "a", Members: []ArchiveLinkUnit{{ID: "a1", Definitions: []ArchiveSymbol{a1}, References: []ArchiveSymbol{b1}}, {ID: "a2", Definitions: []ArchiveSymbol{a2}}}},
		{ID: "b", Members: []ArchiveLinkUnit{{ID: "b1", Definitions: []ArchiveSymbol{b1}, References: []ArchiveSymbol{a2}}}},
		{ID: "unused", Members: []ArchiveLinkUnit{{ID: "unused", Definitions: []ArchiveSymbol{unused}}}},
	}}
	directory := t.TempDir()
	return request, []ArchiveArtifact{
		{Environment: "fixture-environment", Archive: "b", Path: filepath.Join(directory, "b with spaces.a")},
		{Environment: "fixture-environment", Archive: "a", Path: filepath.Join(directory, "a with spaces.a")},
	}
}

// TestArchiveGroupMaterialization retains the canonical closure while choosing
// concrete GNU group transport independently of archive/artifact registration.
// Rules: rules/compiler/linking.md — §§27-29,59.
func TestArchiveGroupMaterialization(t *testing.T) {
	request, artifacts := archiveGroupFixture(t)
	materializer, err := NewArchiveMaterializer("fixture-environment", "qualified-fixture-toolchain", GNUDriverArchiveGroup, NativeCyclesSupported)
	if err != nil {
		t.Fatal(err)
	}
	policy := resolutionTestPolicy(t, OutputExecutable, false)
	result, err := materializer.Materialize(policy, request, nil, artifacts)
	want := []string{"-Wl,--start-group", artifacts[1].Path, artifacts[0].Path, "-Wl,--end-group"}
	if err != nil || !reflect.DeepEqual(result.Arguments, want) || len(result.Archives) != 2 || len(result.Resolution.Selection.Members) != 3 || result.Environment != "fixture-environment" || result.Toolchain != "qualified-fixture-toolchain" || result.Strategy != GNUDriverArchiveGroup {
		t.Fatal(result, err)
	}
	request.Archives[0], request.Archives[1] = request.Archives[1], request.Archives[0]
	artifacts[0], artifacts[1] = artifacts[1], artifacts[0]
	again, err := materializer.Materialize(policy, request, nil, artifacts)
	if err != nil || !reflect.DeepEqual(result, again) {
		t.Fatal("registration order became native library precedence", again, err)
	}
	result.Arguments[1] = "mutated"
	result.Archives[0].Path = "mutated"
	fresh, err := materializer.Materialize(policy, request, nil, artifacts)
	if err != nil || !reflect.DeepEqual(fresh, again) {
		t.Fatal("output aliases materialization input", fresh, err)
	}
	request.Inputs = nil
	empty, err := materializer.Materialize(policy, request, nil, nil)
	if err != nil || len(empty.Arguments) != 0 || len(empty.Archives) != 0 || len(empty.Resolution.Selection.Members) != 0 {
		t.Fatal("unused containers were materialized", empty, err)
	}
}

// TestArchiveGroupMaterializationValidation refuses unsupported/cross-target
// strategies, unqualified physical paths and policy failures before invoking a
// concrete linker. There is no fallback to source/library ordering semantics.
// Rules: rules/compiler/linking.md — §§20-22,27-29,52-55,66.
func TestArchiveGroupMaterializationValidation(t *testing.T) {
	request, artifacts := archiveGroupFixture(t)
	for _, test := range []struct {
		environment, toolchain string
		strategy               ArchiveMaterializationStrategy
	}{{"", "tool", GNUDriverArchiveGroup}, {"env", "", GNUDriverArchiveGroup}, {"env", "tool", ""}, {"env", "tool", "single-left-to-right-scan"}} {
		if materializer, err := NewArchiveMaterializer(test.environment, test.toolchain, test.strategy, NativeCyclesSupported); err == nil || materializer != (ArchiveMaterializer{}) {
			t.Fatal("unsupported materializer issued", materializer, err)
		}
	}
	materializer, err := NewArchiveMaterializer("fixture-environment", "fixture-toolchain", GNUDriverArchiveGroup, NativeCyclesSupported)
	if err != nil {
		t.Fatal(err)
	}
	policy := resolutionTestPolicy(t, OutputExecutable, false)
	if _, err := (ArchiveMaterializer{}).Materialize(policy, request, nil, artifacts); err == nil {
		t.Fatal("zero materializer accepted")
	}
	other, err := NewSymbolResolutionPolicy("another-environment", OutputExecutable, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := materializer.Materialize(other, request, nil, artifacts); err == nil {
		t.Fatal("cross-environment artifacts accepted")
	}
	if _, err := materializer.Materialize(resolutionTestPolicy(t, OutputStaticLibrary, true), request, nil, artifacts); err == nil {
		t.Fatal("linker groups confused with static container construction")
	}
	for name, changed := range map[string][]ArchiveArtifact{
		"missing selected mapping": artifacts[:1],
		"duplicate mapping":        {artifacts[0], artifacts[0], artifacts[1]},
		"unknown archive":          {{Environment: policy.environment, Archive: "absent", Path: artifacts[0].Path}},
		"other environment":        {{Environment: "another", Archive: "b", Path: artifacts[0].Path}, artifacts[1]},
		"relative path":            {{Environment: policy.environment, Archive: "b", Path: "cwd-library.a"}, artifacts[1]},
		"nul path":                 {{Environment: policy.environment, Archive: "b", Path: artifacts[0].Path + "\x00"}, artifacts[1]},
	} {
		t.Run(name, func(t *testing.T) {
			if result, err := materializer.Materialize(policy, request, nil, changed); err == nil || !reflect.DeepEqual(result, ArchiveInvocation{}) {
				t.Fatal("invalid mapping accepted", result, err)
			}
		})
	}
	missing := archiveTestSymbol(t, "missing")
	request.Roots = []ArchiveSymbol{missing}
	var failure *ArtifactSymbolResolutionError
	if _, err := materializer.Materialize(policy, request, nil, artifacts); !errors.As(err, &failure) || len(failure.Missing) != 1 || failure.Missing[0].Symbol != missing {
		t.Fatal("materialization bypassed mandatory resolution", err)
	}
}

// TestArchiveGroupClang materializes a real A -> B -> A archive fixed point.
// Ordinary A,B scanning fails; canonical grouping links and executes through
// direct argv and GNU response transport. Fixtures qualify no registered Sec
// target and do not claim source/ABI/root-producer or LinkPlan integration.
// Rules: rules/compiler/linking.md — §§27-29,58-59.
func TestArchiveGroupClang(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("real fixture explicitly selects a GNU-compatible Linux linker")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed")
	}
	ar, err := exec.LookPath("ar")
	if err != nil {
		t.Skip("ar not installed")
	}
	request, artifacts := archiveGroupFixture(t)
	directory := t.TempDir()
	names := map[string]string{}
	for _, key := range []string{"a1", "a2", "b1"} {
		mangled, err := MangleNativeSymbol(archiveTestSymbol(t, key).Native)
		if err != nil {
			t.Fatal(err)
		}
		names[key] = mangled.String()
	}
	objects := map[string]string{}
	for _, file := range []struct{ name, code string }{
		{"a1", "extern int " + names["b1"] + "(void); int " + names["a1"] + "(void) { return " + names["b1"] + "(); }"},
		{"a2", "int " + names["a2"] + "(void) { return 7; }"},
		{"b1", "extern int " + names["a2"] + "(void); int " + names["b1"] + "(void) { return " + names["a2"] + "(); }"},
		{"main", "extern int " + names["a1"] + "(void); int main(void) { return " + names["a1"] + "() == 7 ? 0 : 1; }"},
	} {
		source := filepath.Join(directory, file.name+".c")
		object := filepath.Join(directory, file.name+".o")
		if err := os.WriteFile(source, []byte(file.code), 0600); err != nil {
			t.Fatal(err)
		}
		if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: object, Arguments: []string{"-c", source}}); err != nil {
			t.Fatal(err)
		}
		objects[file.name] = object
	}
	for _, archive := range []struct {
		path    string
		members []string
	}{{artifacts[1].Path, []string{objects["a1"], objects["a2"]}}, {artifacts[0].Path, []string{objects["b1"]}}} {
		arguments := append([]string{"rcs", archive.path}, archive.members...)
		if output, err := exec.Command(ar, arguments...).CombinedOutput(); err != nil {
			t.Fatalf("archive fixture: %v: %s", err, output)
		}
	}
	output := filepath.Join(directory, "program")
	previous := []byte("previous artifact")
	if err := os.WriteFile(output, previous, 0600); err != nil {
		t.Fatal(err)
	}
	var failure *Failure
	if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: output, Arguments: []string{objects["main"], artifacts[1].Path, artifacts[0].Path}}); !errors.As(err, &failure) || failure.Class != LinkResolutionFailure {
		t.Fatal("fixture did not require archive rescanning", err)
	}
	if data, err := os.ReadFile(output); err != nil || string(data) != string(previous) {
		t.Fatal("failed baseline replaced old artifact", err)
	}
	// Group syntax is available in this real tool, but availability alone is
	// not a selected-environment capability. Reject before invoking it when
	// the cycle contract is unknown or explicitly unsupported.
	for _, capability := range []NativeCycleCapability{NativeCyclesUnknown, NativeCyclesUnsupported} {
		limited, err := NewArchiveMaterializer("fixture-environment", "fixture-gnu-driver", GNUDriverArchiveGroup, capability)
		if err != nil {
			t.Fatal(err)
		}
		var cycleFailure *ArchiveCycleError
		if invocation, err := limited.Materialize(resolutionTestPolicy(t, OutputExecutable, false), request, nil, artifacts); !errors.As(err, &cycleFailure) || len(invocation.Arguments) != 0 || len(cycleFailure.Cycle) != 2 {
			t.Fatal("real cyclic plan bypassed environment capability", invocation, err)
		}
		if data, err := os.ReadFile(output); err != nil || string(data) != string(previous) {
			t.Fatal("rejected plan changed previous artifact", err)
		}
	}
	materializer, err := NewArchiveMaterializer("fixture-environment", "fixture-gnu-driver", GNUDriverArchiveGroup, NativeCyclesSupported)
	if err != nil {
		t.Fatal(err)
	}
	invocation, err := materializer.Materialize(resolutionTestPolicy(t, OutputExecutable, false), request, nil, artifacts)
	if err != nil || len(invocation.Resolution.Selection.Members) != 3 || len(invocation.Cycle) != 2 {
		t.Fatal(invocation, err)
	}
	for _, transport := range []ResponseFileStyle{"", GNUResponseFile} {
		arguments := append([]string{objects["main"]}, invocation.Arguments...)
		if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: output, Arguments: arguments, ResponseFile: transport}); err != nil {
			t.Fatal("canonical archive group failed", transport, err)
		}
		if err := exec.Command(output).Run(); err != nil {
			t.Fatal("group-linked program failed", transport, err)
		}
	}
}
