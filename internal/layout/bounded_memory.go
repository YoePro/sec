package layout

// BoundedMemoryPolicy selects the proof obligations for allocation demand.
// Rules: rules/platform/target_profiles.md §41B.
type BoundedMemoryPolicy string

const (
	BoundedMemoryPermissive BoundedMemoryPolicy = "permissive"
	BoundedMemoryStrict     BoundedMemoryPolicy = "strict"
)

// BoundedMemoryFacts is the frozen policy and its source: the default,
// a mandatory target/platform constraint, or a selecting manifest scope.
// Rules: rules/platform/target_profiles.md §41B(2)-(4).
type BoundedMemoryFacts struct {
	Policy     BoundedMemoryPolicy
	Provenance string
}

// WithDefault interprets legacy plans that carry no policy as the permissive
// default. A selected policy retains its exact provenance.
// Rules: rules/platform/target_profiles.md §41B(2)-(3).
func (facts BoundedMemoryFacts) WithDefault() BoundedMemoryFacts {
	if facts == (BoundedMemoryFacts{}) {
		return BoundedMemoryFacts{Policy: BoundedMemoryPermissive, Provenance: "default"}
	}
	return facts
}
