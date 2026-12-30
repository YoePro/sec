package target

// FactOrigin is the kind of source that decided a plan fact.
// Rules: rules/platform/platform_model.md — §§ 20, 24.
type FactOrigin string

const (
	OriginCompilerDefault FactOrigin = "compiler-default"
	OriginRegistry        FactOrigin = "target-registry"
	OriginTargetProfile   FactOrigin = "target-profile"
	OriginProject         FactOrigin = "project"
	OriginBuildProfile    FactOrigin = "build-profile"
	OriginVariant         FactOrigin = "variant"
	OriginTarget          FactOrigin = "target"
	OriginTargetVariant   FactOrigin = "target-variant"
	OriginCommandLine     FactOrigin = "command-line"
	// OriginConstraint is a rule of the platform that no scope can change.
	OriginConstraint FactOrigin = "target-constraint"
)

// FactMutability says who may change a plan fact.
// Rules: rules/platform/target_profiles.md — § 27.
type FactMutability string

const (
	// MutableOverridable is a value that a project or an invocation selects
	// among those the target supports.
	MutableOverridable FactMutability = "overridable"
	// MutableFixedByTarget is a property of the target. A scope may name it,
	// but only with the target's own value.
	MutableFixedByTarget FactMutability = "fixed-by-target"
	// MutableDerived follows from other facts and has no key of its own.
	MutableDerived FactMutability = "derived"
)

// FactProvenance explains why one resolved plan fact has its value: the fact,
// its canonical value, the kind of source that decided it, that source and who
// may change it. The source is a manifest scope, an option or a registry entry. It explains only and is never
// part of a fingerprint.
// Rules: rules/platform/platform_model.md — §§ 20, 23, 24;
// rules/platform/target_profiles.md — §§ 21, 27.
type FactProvenance struct {
	Fact   string     `json:"fact"`
	Value  string     `json:"value"`
	Origin FactOrigin `json:"origin"`
	Source string     `json:"source"`
	// Mutability says whether a selection may change the value.
	Mutability FactMutability `json:"mutability"`
}
