package diagnostics

import (
	"errors"
	"fmt"
)

// PlatformCause says what kind of platform problem a diagnostic is about. It
// separates a name that does not exist from a combination that does not work,
// and both from what this compiler or its tools cannot do yet.
// Rules: rules/platform/platform_model.md — § 24.
type PlatformCause string

const (
	UnknownDefinition             PlatformCause = "unknown-definition"
	InvalidConfiguration          PlatformCause = "invalid-configuration"
	UnsupportedCombination        PlatformCause = "unsupported-combination"
	DisabledCapability            PlatformCause = "disabled-capability"
	MissingRequiredCapability     PlatformCause = "missing-required-capability"
	MissingPlatformImplementation PlatformCause = "missing-platform-implementation"
	MissingCompilerSupport        PlatformCause = "missing-compiler-support"
	MissingToolchainSupport       PlatformCause = "missing-toolchain-support"
	RegistryDefinitionError       PlatformCause = "registry-definition-error"
)

// PlatformCauseArgument is the diagnostic argument that holds the cause.
const PlatformCauseArgument = "platform_cause"

// PlatformError is an error with a known platform cause.
// Rules: rules/platform/platform_model.md — § 24.
type PlatformError struct {
	Cause PlatformCause
	Err   error
}

// PlatformErrorf formats an error with a platform cause.
// Rules: rules/platform/platform_model.md — § 24.
func PlatformErrorf(cause PlatformCause, format string, args ...any) error {
	return &PlatformError{Cause: cause, Err: fmt.Errorf(format, args...)}
}

// Error is the message without the cause.
// Rules: rules/platform/platform_model.md — § 24.
func (e *PlatformError) Error() string { return e.Err.Error() }

// PlatformCause is what kind of problem this is.
// Rules: rules/platform/platform_model.md — § 24.
func (e *PlatformError) PlatformCause() PlatformCause { return e.Cause }

// Unwrap keeps the underlying error reachable.
// Rules: rules/platform/platform_model.md — § 24.
func (e *PlatformError) Unwrap() error { return e.Err }

// PlatformCauseOf is the cause that the producer of an error gave it, and
// empty for every other error. Message text is never read.
// Rules: rules/platform/platform_model.md — § 24; rules/tooling/diagnostics.md — § 14(4).
func PlatformCauseOf(err error) PlatformCause {
	if failure := (interface{ PlatformCause() PlatformCause })(nil); errors.As(err, &failure) {
		return failure.PlatformCause()
	}
	if failure := (CapabilityFailure)(nil); errors.As(err, &failure) {
		return MissingCompilerSupport
	}
	return ""
}

// DefaultPlatformCause is the cause of a registered diagnostic that always has
// the same one. A producer that knows more sets the argument itself.
// Rules: rules/platform/platform_model.md — §§ 14, 15, 24.
func DefaultPlatformCause(id string) PlatformCause {
	switch id {
	case NoActiveVariant:
		return MissingPlatformImplementation
	case LinkToolchainInvocation:
		return MissingToolchainSupport
	case WallClockCapability, MutexTargetCapability, PhysicalThreadCapability, FloatTargetCapability,
		AtomicTargetCapability, AtomicCapabilityUnverified, AtomicLayoutIncomplete,
		ProgramRuntimeUnsupported, ProgramStaticDestructionUnsupported, ProgramTerminationUnsupported:
		return MissingRequiredCapability
	}
	if IsImplementationCapability(id) {
		return MissingCompilerSupport
	}
	return ""
}

// WithPlatformCause returns the arguments with the cause of the diagnostic,
// unless its producer already named one. The given map is not changed.
// Rules: rules/platform/platform_model.md — § 24.
func WithPlatformCause(arguments map[string]string, cause PlatformCause) map[string]string {
	if cause == "" || arguments[PlatformCauseArgument] != "" {
		return arguments
	}
	extended := map[string]string{PlatformCauseArgument: string(cause)}
	for name, value := range arguments {
		extended[name] = value
	}
	return extended
}
