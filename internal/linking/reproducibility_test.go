package linking

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
)

// reproducibilityTestFacts supplies explicit fixture qualification, without
// granting registered-target support from an executable name or host triple.
// Rules: rules/compiler/linking.md — §§4,52-53,61.
func reproducibilityTestFacts(t *testing.T, tool string) LinkReproducibilityFacts {
	t.Helper()
	return LinkReproducibilityFacts{Environment: "fixture-environment", Target: "fixture-target", Toolchain: "qualified-fixture-toolchain", Tool: tool, Capability: LinkReproducibilitySupported, Strategy: GNUContentBuildID}
}

// TestReproducibilityPolicy applies supported facilities by default, preserves
// unknown/unsupported states and requires an explicit origin for opting out.
// Effective facts and arguments are detached at invocation preparation.
// Rules: rules/compiler/linking.md — §§4,59-62,65.
func TestReproducibilityPolicy(t *testing.T) {
	request := executionTestRequest(t)
	request.LinkEnvironment = "fixture-environment"
	for _, capability := range []LinkReproducibilityCapability{LinkReproducibilityUnknown, LinkReproducibilityUnsupported, LinkReproducibilitySupported} {
		for _, mode := range []LinkBuildMode{CanonicalLinkBuild, ExplicitToolDefaults} {
			facts := reproducibilityTestFacts(t, request.Tool)
			facts.Capability, facts.Mode = capability, mode
			if capability != LinkReproducibilitySupported {
				facts.Strategy = ""
			}
			if mode == ExplicitToolDefaults {
				facts.OverrideOrigin = "explicit-build-option"
			}
			policy, err := NewLinkReproducibilityPolicy(facts)
			if err != nil {
				t.Fatal(err)
			}
			request.Reproducibility = &policy
			invocation, err := PrepareDriverInvocation(request)
			if err != nil {
				t.Fatal(err)
			}
			effective := invocation.Facts()
			want := append([]string(nil), request.Arguments...)
			if capability == LinkReproducibilitySupported && mode == CanonicalLinkBuild {
				want = append(want, "-Wl,--build-id=sha1")
			}
			if !reflect.DeepEqual(effective.Arguments, want) || effective.Reproducibility != facts {
				t.Fatal("capability/mode did not control concrete strategy", effective.Reproducibility)
			}
			policy = LinkReproducibilityPolicy{}
			effective.Arguments[0] = "mutated"
			effective.Reproducibility.Mode = "mutated"
			if !reflect.DeepEqual(invocation.Facts().Arguments, want) || invocation.Facts().Reproducibility != facts {
				t.Fatal("preparation retained mutable policy or facts")
			}
		}
	}
	// Omitting the contract preserves existing tool-default transport and grants
	// no reproducibility support; ordinary DriverRequest callers remain valid.
	request.Reproducibility = nil
	invocation, err := PrepareDriverInvocation(request)
	if err != nil || invocation.Facts().Reproducibility != (LinkReproducibilityFacts{}) || !reflect.DeepEqual(invocation.Facts().Arguments, request.Arguments) {
		t.Fatal("legacy caller implicitly acquired support", err)
	}
}

// TestReproducibilityValidation rejects unqualified strategies, silent opt-outs
// and cross-target/tool contracts. Raw options/response inputs cannot override
// the active content-build-ID strategy behind the canonical mode's back.
// Rules: rules/compiler/linking.md — §§4,52-53,57-58,61,64.1.
func TestReproducibilityValidation(t *testing.T) {
	request := executionTestRequest(t)
	request.LinkEnvironment = "fixture-environment"
	facts := reproducibilityTestFacts(t, request.Tool)
	for _, change := range []func(*LinkReproducibilityFacts){
		func(f *LinkReproducibilityFacts) { f.Environment = "" },
		func(f *LinkReproducibilityFacts) { f.Target = "" },
		func(f *LinkReproducibilityFacts) { f.Toolchain = "" },
		func(f *LinkReproducibilityFacts) { f.Tool = "ambient-tool" },
		func(f *LinkReproducibilityFacts) { f.Tool += "\x00" },
		func(f *LinkReproducibilityFacts) { f.Capability = "host-default" },
		func(f *LinkReproducibilityFacts) { f.Capability = LinkReproducibilityUnknown },
		func(f *LinkReproducibilityFacts) { f.Capability = LinkReproducibilityUnsupported },
		func(f *LinkReproducibilityFacts) { f.Strategy = "" },
		func(f *LinkReproducibilityFacts) { f.Strategy = "unsupported-strategy" },
		func(f *LinkReproducibilityFacts) { f.Mode = "implicit-disable" },
		func(f *LinkReproducibilityFacts) { f.Mode = ExplicitToolDefaults },
		func(f *LinkReproducibilityFacts) { f.OverrideOrigin = "hidden-disable" },
	} {
		changed := facts
		change(&changed)
		if policy, err := NewLinkReproducibilityPolicy(changed); err == nil || policy != (LinkReproducibilityPolicy{}) {
			t.Fatal("invalid policy issued", changed, err)
		}
	}
	policy, err := NewLinkReproducibilityPolicy(facts)
	if err != nil {
		t.Fatal(err)
	}
	request.Reproducibility = &policy
	for _, change := range []func(*DriverRequest){
		func(r *DriverRequest) { r.LinkEnvironment = "other-environment" },
		func(r *DriverRequest) { r.LinkEnvironment = "" },
		func(r *DriverRequest) { r.Target = "other-target" },
		func(r *DriverRequest) { r.Tool = filepath.Join(t.TempDir(), "other-tool") },
		func(r *DriverRequest) { r.Reproducibility = &LinkReproducibilityPolicy{} },
		func(r *DriverRequest) { r.Arguments = []string{"-Wl,--build-id=uuid"} },
		func(r *DriverRequest) { r.Arguments = []string{"-Wl,--gc-sections,--build-id,uuid"} },
		func(r *DriverRequest) { r.Arguments = []string{"-Xlinker", "--build-id=none"} },
		func(r *DriverRequest) { r.Arguments = []string{"-Xlinker=--build-id=none"} },
		func(r *DriverRequest) { r.Arguments = []string{"@opaque-driver.rsp"} },
		func(r *DriverRequest) { r.Arguments = []string{"-Wl,@opaque-linker.rsp"} },
	} {
		changed := request
		change(&changed)
		invocation, err := PrepareDriverInvocation(changed)
		var failure *Failure
		if !errors.As(err, &failure) || failure.Class != ToolchainInvocationFailure || failure.DiagnosticID() != "S1262" || invocation.issued {
			t.Fatal("unqualified/conflicting invocation prepared", err)
		}
	}
}

// observedBuildID reads emitted GNU build-ID notes independently of the policy.
// A build ID is non-semantic artifact metadata, not BinarySymbolIdentity.
// Rules: rules/compiler/linking.md — §§50-51,61.
func observedBuildID(t *testing.T, path string) []byte {
	t.Helper()
	image, err := elf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	section := image.Section(".note.gnu.build-id")
	if section == nil {
		t.Fatal("fixture did not emit its declared build-ID facility")
	}
	data, err := section.Data()
	if err != nil || len(data) == 0 {
		t.Fatal("missing build-ID note data", err)
	}
	return data
}

// TestReproducibleOutputClang proves that explicit supported canonical mode
// removes random build-ID variation in a real ELF fixture. An explicit build
// mode can retain UUID metadata; both programs preserve the same behavior.
// This qualifies component transport only, not registered targets or Sec ABI.
// Rules: rules/compiler/linking.md — §§58,61.
func TestReproducibleOutputClang(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture explicitly selects GNU-compatible ELF build IDs")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "fixture.c")
	if err := os.WriteFile(source, []byte("int main(void) { return 0; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	facts := reproducibilityTestFacts(t, clang)
	policy, err := NewLinkReproducibilityPolicy(facts)
	if err != nil {
		t.Fatal(err)
	}
	var prepared []DriverInvocation
	for i, transport := range []ResponseFileStyle{"", GNUResponseFile} {
		output := filepath.Join(directory, []string{"canonical-one", "canonical-two"}[i])
		invocation, err := PrepareDriverInvocation(DriverRequest{Tool: clang, Target: facts.Target, Output: output, Arguments: []string{source}, ResponseFile: transport, LinkEnvironment: facts.Environment, Reproducibility: &policy})
		if err != nil || !slices.Contains(invocation.Facts().Arguments, "-Wl,--build-id=sha1") {
			t.Fatal("supported strategy not materialized", err)
		}
		prepared = append(prepared, invocation)
	}
	policy = LinkReproducibilityPolicy{}
	var canonical, canonicalID []byte
	for _, invocation := range prepared {
		if err := RunPreparedDriver(context.Background(), invocation); err != nil {
			t.Fatal(err)
		}
		path := invocation.Facts().Output
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		id := observedBuildID(t, path)
		if canonical != nil && (!bytes.Equal(data, canonical) || !bytes.Equal(id, canonicalID)) {
			t.Fatal("canonical direct/response output changed with staging/output path")
		}
		canonical, canonicalID = data, id
		if err := exec.Command(path).Run(); err != nil {
			t.Fatal("canonical program failed", err)
		}
	}
	facts.Mode, facts.OverrideOrigin = ExplicitToolDefaults, "explicit-build-mode"
	policy, err = NewLinkReproducibilityPolicy(facts)
	if err != nil {
		t.Fatal(err)
	}
	var previousID []byte
	for i := 0; i < 2; i++ {
		path := filepath.Join(directory, []string{"uuid-one", "uuid-two"}[i])
		if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: facts.Target, Output: path, Arguments: []string{source, "-Wl,--build-id=uuid"}, LinkEnvironment: facts.Environment, Reproducibility: &policy}); err != nil {
			t.Fatal(err)
		}
		id := observedBuildID(t, path)
		if bytes.Equal(id, canonicalID) || previousID != nil && bytes.Equal(id, previousID) {
			t.Fatal("explicit random metadata mode was overridden")
		}
		previousID = id
		if err := exec.Command(path).Run(); err != nil {
			t.Fatal("metadata changed program behavior", err)
		}
	}
}
