package target

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"sec/internal/diagnostics"
)

// IdentityResolutionFailure separates a missing definition from a conflicting
// registry identity; neither is evidence of missing target hardware support.
// Rules: rules/platform/platform_model.md §§16,21.
type IdentityResolutionFailure string

const (
	UnknownTargetIdentity   IdentityResolutionFailure = "unknown-target-identity"
	AmbiguousTargetIdentity IdentityResolutionFailure = "ambiguous-target-identity"
)

// IdentityResolutionError retains the requested spelling, normalized identity
// and stable candidate descriptions for tooling. It contains no host fallback.
// Rules: rules/platform/platform_model.md §§16,21,28.
type IdentityResolutionError struct {
	Kind       IdentityResolutionFailure
	Requested  Target
	Canonical  Target
	Candidates []string
}

// Error explains the resolution failure independently of registry insertion order.
// Rules: rules/platform/platform_model.md §§16,21,28.
func (e *IdentityResolutionError) Error() string {
	if e.Kind == AmbiguousTargetIdentity {
		return fmt.Sprintf("ambiguous target identity %q (canonical %q): %s", e.Requested.String(), e.Canonical.String(), strings.Join(e.Candidates, ", "))
	}
	return fmt.Sprintf("unknown target identity %q (canonical OS %q, architecture %q)", e.Requested.String(), e.Canonical.OS, e.Canonical.Arch)
}

// PlatformCause tells a name that no target has from two known names that no
// target combines, and both from a registry with two definitions of one target.
// Rules: rules/platform/platform_model.md — §§ 16, 24.
func (e *IdentityResolutionError) PlatformCause() diagnostics.PlatformCause {
	if e.Kind == AmbiguousTargetIdentity {
		return diagnostics.RegistryDefinitionError
	}
	if slices.ContainsFunc(definitions, func(definition Definition) bool { return definition.OS == e.Canonical.OS }) &&
		slices.ContainsFunc(definitions, func(definition Definition) bool { return definition.Arch == e.Canonical.Arch }) {
		return diagnostics.UnsupportedCombination
	}
	return diagnostics.UnknownDefinition
}

// ResolveIdentity normalizes the defined input aliases at the registry boundary
// and requires exactly one registered OS/architecture identity. Unknown names,
// unsupported combinations and duplicate definitions cannot become canonical
// compiler inputs through lexical normalization or registry order. Compiler
// emission/link support is checked separately after identity resolution.
// Rules: rules/platform/platform_model.md §§15-16,21.
func ResolveIdentity(request Target) (Definition, error) {
	return resolveIdentity(definitions, request)
}

// resolveIdentity resolves against an explicit definition set. All candidates
// are considered, including identical duplicate entries: choosing the first is
// never a resolution policy. No caller-owned definition is changed.
// Rules: rules/platform/platform_model.md §§16-18,21,28.
func resolveIdentity(registry []Definition, request Target) (Definition, error) {
	canonical := Target{OS: NormalizeOS(request.OS), Arch: NormalizeArch(request.Arch)}
	var candidates []string
	var selected Definition
	if canonical.OS != "" && canonical.Arch != "" {
		for _, definition := range registry {
			if definition.OS == canonical.OS && definition.Arch == canonical.Arch {
				selected = definition
				candidates = append(candidates, fmt.Sprintf("%s (%s; ABI %s)", canonical.String(), definition.LLVMTriple, definition.ABI))
			}
		}
	}
	if len(candidates) == 1 {
		return selected, nil
	}
	sort.Strings(candidates)
	kind := UnknownTargetIdentity
	if len(candidates) > 1 {
		kind = AmbiguousTargetIdentity
	}
	return Definition{}, &IdentityResolutionError{Kind: kind, Requested: request, Canonical: canonical, Candidates: candidates}
}

// parseTargetSpelling considers every separator before selecting a registered
// identity, so hyphenated OS/architecture spellings and aliases cannot make
// registry order select an interpretation. With no registered interpretation,
// it retains a syntactically valid spelling for the caller's unknown-target
// diagnostic; parsing alone never qualifies an identity (ResolveIdentity does).
// Rules: rules/platform/platform_model.md §§16,21,28.
func parseTargetSpelling(registry []Definition, value string) (Target, bool) {
	var selected Target
	found := false
	for separator := 1; separator < len(value)-1; separator++ {
		if value[separator] != '-' {
			continue
		}
		definition, err := resolveIdentity(registry, Target{OS: value[:separator], Arch: value[separator+1:]})
		if err != nil {
			if err.(*IdentityResolutionError).Kind == AmbiguousTargetIdentity {
				return Target{}, false
			}
			continue
		}
		candidate := Target{OS: definition.OS, Arch: definition.Arch}
		if found && selected != candidate {
			return Target{}, false
		}
		selected, found = candidate, true
	}
	if found {
		return selected, true
	}
	separator := strings.LastIndex(value, "-")
	if separator <= 0 || separator == len(value)-1 {
		return Target{}, false
	}
	return Target{OS: NormalizeOS(value[:separator]), Arch: NormalizeArch(value[separator+1:])}, true
}
