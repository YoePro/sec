package diagnostics

import (
	"errors"
	"fmt"
	"testing"
)

type unsupportedStage struct{}

func (unsupportedStage) Error() string { return "stage" }
func (unsupportedStage) ImplementationCapability() ImplementationCapability {
	return ImplementationCapability{Feature: "linking"}
}

// The producer names the cause. It survives wrapping, and is never read from
// the text of an error.
// Rules: rules/platform/platform_model.md — §§ 15, 24.
func TestPlatformCause(t *testing.T) {
	disabled := PlatformErrorf(DisabledCapability, "unknown target: %w", errors.ErrUnsupported)
	for _, test := range []struct {
		err  error
		want PlatformCause
	}{
		{disabled, DisabledCapability},
		{fmt.Errorf("Variant a: %w", disabled), DisabledCapability},
		{errors.Join(errors.New("first"), disabled), DisabledCapability},
		{fmt.Errorf("build: %w", unsupportedStage{}), MissingCompilerSupport},
		{errors.New("unknown target"), ""},
		{nil, ""},
	} {
		if got := PlatformCauseOf(test.err); got != test.want {
			t.Errorf("%v: cause %q, want %q", test.err, got, test.want)
		}
	}
	if !errors.Is(disabled, errors.ErrUnsupported) || disabled.Error() != "unknown target: unsupported operation" {
		t.Errorf("the error lost its own cause: %v", disabled)
	}
	for id, want := range map[string]PlatformCause{
		NoActiveVariant: MissingPlatformImplementation, WallClockCapability: MissingRequiredCapability,
		LinkToolchainInvocation: MissingToolchainSupport, CompilerCapabilityUnavailable: MissingCompilerSupport,
		ParserSyntaxError: "", "": "",
	} {
		if got := DefaultPlatformCause(id); got != want {
			t.Errorf("%s: cause %q, want %q", id, got, want)
		}
	}
	given := map[string]string{"type": "int"}
	extended := WithPlatformCause(given, UnknownDefinition)
	if len(given) != 1 || extended["type"] != "int" || extended[PlatformCauseArgument] != string(UnknownDefinition) {
		t.Errorf("%v became %v", given, extended)
	}
	if again := WithPlatformCause(extended, DisabledCapability); again[PlatformCauseArgument] != string(UnknownDefinition) {
		t.Errorf("a default replaced the producer's cause: %v", again)
	}
}
