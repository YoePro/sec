package diagnostics

// DiagnosticClass describes responsibility, independently of severity, policy
// category and Valid/Invalid/Unproven. Unclassified preserves migration gaps;
// compiler work exhaustion is neither source invalidity nor an ICE.
// Rules: rules/compiler/compiler.md §§73,80–81,94(14);
// rules/compiler/compiler_pipeline.md §§2(8–9),32; rules/tooling/diagnostics.md §§4,8.
type DiagnosticClass string

const (
	ClassUnclassified       DiagnosticClass = "unclassified"
	ClassConfiguration      DiagnosticClass = "configuration"
	ClassSource             DiagnosticClass = "source"
	ClassTarget             DiagnosticClass = "target"
	ClassCompilerCapability DiagnosticClass = "compiler-capability"
	ClassCompilerResource   DiagnosticClass = "compiler-resource"
	ClassToolchain          DiagnosticClass = "toolchain"
	ClassLink               DiagnosticClass = "link"
	ClassICE                DiagnosticClass = "internal-compiler-error"
)

// Classify returns registry-owned responsibility, never a guess from rendered
// text, severity or a stage name. Registered source findings may be advisory or
// unproven: this classification is not a semantic-invalidity assertion.
// Rules: rules/compiler/compiler.md §§73(3–4),80–81; rules/tooling/diagnostics.md §§5,8,16;
// rules/compiler/compile_time_evaluation.md §§56–57; rules/concurrency/atomics.md §48(4).
func Classify(id string) DiagnosticClass {
	d, ok := registry[id]
	if !ok {
		return ClassUnclassified
	}
	if d.Family == "configuration" || d.Family == "projects" {
		return ClassConfiguration
	}
	if d.Family == "compiler-capability" || id == SemanticCompileTimeExecutionUnavailable {
		return ClassCompilerCapability
	}
	if d.Family == "compiler-resource" || id == CompileTimeResourceLimit {
		return ClassCompilerResource
	}
	switch id {
	case CompileTimeCompilerInvariantFailure:
		return ClassICE
	case LinkToolchainInvocation:
		return ClassToolchain
	case LinkResolution, LinkArtifactVerification:
		return ClassLink
	case MLIRTarget, AsmUnavailableInstruction, WallClockCapability, MutexTargetCapability, PhysicalThreadCapability, FloatTargetCapability,
		AtomicTargetCapability, AtomicCapabilityUnverified, AtomicLayoutIncomplete,
		ProgramRuntimeUnsupported, ProgramStaticDestructionUnsupported, ProgramTerminationUnsupported:
		return ClassTarget
	case UnknownConfigParameter, OverlappingTargetVariants, NoActiveVariant, ImpossibleTargetSelection:
		return ClassConfiguration
	}
	return ClassSource
}
