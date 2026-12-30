package layout

// OwnershipBookkeepingPolicy says whether the compiler may introduce dynamic
// ownership state.
// Rules: rules/platform/target_profiles.md §41C; rules/memory/destruction.md §11.2.
type OwnershipBookkeepingPolicy string

const (
	OwnershipBookkeepingAllowed   OwnershipBookkeepingPolicy = "allowed"
	OwnershipBookkeepingForbidden OwnershipBookkeepingPolicy = "forbidden"
)

// OwnershipBookkeepingFacts is the frozen policy and its source: the default,
// a mandatory target/platform constraint, or a selecting manifest scope.
// Rules: rules/platform/target_profiles.md §41C(2)-(3).
type OwnershipBookkeepingFacts struct {
	Policy     OwnershipBookkeepingPolicy
	Provenance string
}

// WithDefault interprets a plan that carries no policy as the default.
// Rules: rules/platform/target_profiles.md §41C(2).
func (facts OwnershipBookkeepingFacts) WithDefault() OwnershipBookkeepingFacts {
	if facts == (OwnershipBookkeepingFacts{}) {
		return OwnershipBookkeepingFacts{Policy: OwnershipBookkeepingAllowed, Provenance: "default"}
	}
	return facts
}
