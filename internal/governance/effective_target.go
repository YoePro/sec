package governance

import "errors"

// InitialMigrationTargetVersion is the approved migration baseline, not a
// toolchain default or a substitute for an absent ordinary index/target.
// Contract: governance/governance-schema-v2.md §§3.1,6.1,11–13.
const InitialMigrationTargetVersion = "0.1.1"

var ErrTargetUnavailable = errors.New("effective target is unknown without an explicit target or a validated index default")

type TargetSource string

const (
	TargetFromPoint            TargetSource = "point"
	TargetFromIntegration      TargetSource = "integration"
	TargetFromFragment         TargetSource = "fragment"
	TargetFromIndex            TargetSource = "index"
	TargetFromMigrationDefault TargetSource = "migration-default"
)

// EffectiveTarget is a detached derived value and its winning scope. It is not
// persisted, an implementation version, or a claim of global query validation.
type EffectiveTarget struct {
	Version Version
	Source  TargetSource
}

// ResolveEffectiveTarget applies the canonical precedence to the existing typed
// models. Only authored fragment TargetVersion participates; its cached derived
// EffectiveTargetVersion is deliberately not another default. A nil index means
// standalone context. Missing targets stay unknown, never default to migration
// policy. ImplementedIn is historical and never consulted, inferred or changed.
// This resolves targets only; callers still validate records/workspace scope.
// Contract: governance/governance-schema-v2.md §§3.3,4.2,6.1,9.
func ResolveEffectiveTarget(point WorkPoint, integration Integration, fragment FragmentHeader, index *Index) (EffectiveTarget, error) {
	var fallback *Version
	if index != nil {
		if index.data.SchemaVersion != SchemaV2 || index.data.DefaultTargetVersion.String() == "" {
			return EffectiveTarget{}, &Diagnostic{Field: "index.default_target_version", Message: "effective target requires a locally validated v2 index context"}
		}
		fallback = &index.data.DefaultTargetVersion
	}
	return resolveEffectiveTarget(point, integration, fragment, fallback, TargetFromIndex)
}

// ResolveMigrationTarget is an explicit migration-only entry point using the
// owner-approved initial default beneath authored point/integration/fragment
// targets. It shares ordinary precedence and validation; no index, source field
// or historical implemented_in value is synthesized or changed. The actual
// converter/production migration remains a separate V2-09/V2-10 operation.
// Contract: governance/governance-schema-v2.md §§3.1,6.1,11–13.
func ResolveMigrationTarget(point WorkPoint, integration Integration, fragment FragmentHeader) (EffectiveTarget, error) {
	initial := Version{text: InitialMigrationTargetVersion}
	return resolveEffectiveTarget(point, integration, fragment, &initial, TargetFromMigrationDefault)
}

func resolveEffectiveTarget(point WorkPoint, integration Integration, fragment FragmentHeader, fallback *Version, fallbackSource TargetSource) (EffectiveTarget, error) {
	candidates := []struct {
		source TargetSource
		value  *Version
	}{
		{TargetFromPoint, point.TargetVersion}, {TargetFromIntegration, integration.TargetVersion}, {TargetFromFragment, fragment.TargetVersion}, {fallbackSource, fallback},
	}
	var result EffectiveTarget
	for _, candidate := range candidates {
		if candidate.value == nil {
			continue
		}
		// Even an overridden explicit value must be valid; a zero Version is not
		// an absent optional field and cannot be silently ignored or repaired.
		if _, err := ParseVersion(candidate.value.String()); err != nil {
			field := string(candidate.source) + ".target_version"
			if candidate.source == TargetFromIndex {
				field = "index.default_target_version"
			}
			return EffectiveTarget{}, &Diagnostic{Field: field, Message: err.Error()}
		}
		if result.Source == "" {
			result = EffectiveTarget{Version: *candidate.value, Source: candidate.source}
		}
	}
	if result.Source == "" {
		return EffectiveTarget{}, ErrTargetUnavailable
	}
	return result, nil
}
