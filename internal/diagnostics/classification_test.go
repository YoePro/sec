package diagnostics

import "testing"

// TestDiagnosticResponsibility keeps identity-based classes independent of prose
// and distinguishes resource exhaustion from a compiler invariant defect.
// Rules: rules/compiler/compiler.md §§73,80–81; rules/tooling/diagnostics.md §§8,16.
func TestDiagnosticResponsibility(t *testing.T) {
	for id, want := range map[string]DiagnosticClass{
		ConfigurationStackInvalidTable: ClassConfiguration, ProjectInvalidVersion: ClassConfiguration,
		UnknownConfigParameter: ClassConfiguration, ParserSyntaxError: ClassSource,
		UseAfterDiscard: ClassSource, RequiredProofUnavailable: ClassSource,
		MutexTargetCapability: ClassTarget, AtomicCapabilityUnverified: ClassTarget,
		AtomicLayoutIncomplete: ClassTarget, FloatTargetCapability: ClassTarget,
		CompilerCapabilityUnavailable: ClassCompilerCapability, SemanticCompileTimeExecutionUnavailable: ClassCompilerCapability,
		CompileTimeResourceLimit: ClassCompilerResource, SpecializationResourceLimit: ClassCompilerResource,
		CompileTimeCompilerInvariantFailure: ClassICE, LinkToolchainInvocation: ClassToolchain,
		LinkResolution: ClassLink, LinkArtifactVerification: ClassLink,
		"": ClassUnclassified, "compiler unsupported internal error": ClassUnclassified,
	} {
		if got := Classify(id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	for _, d := range All() {
		if Classify(d.ID) == ClassUnclassified {
			t.Error("registered identity lost classification", d.ID)
		}
	}
}
