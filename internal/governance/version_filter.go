package governance

import "fmt"

type VersionFilterMode string

const (
	AllVersions        VersionFilterMode = "all"
	ExactVersion       VersionFilterMode = "exact"
	CumulativeVersions VersionFilterMode = "cumulative"
)

// VersionFilter is a query parameter, never persisted point state. A zero filter
// means all versions. Exact uses full version identity; cumulative uses SemVer
// precedence and includes equal-precedence builds/prereleases at the boundary.
// Contract: governance/governance-schema-v2.md §§2.1,6.2.
type VersionFilter struct {
	Mode    VersionFilterMode
	Version *Version
}

func (filter VersionFilter) normalized() (VersionFilter, error) {
	if filter.Mode == "" {
		filter.Mode = AllVersions
	}
	switch filter.Mode {
	case AllVersions:
		if filter.Version != nil {
			return VersionFilter{}, &Diagnostic{Field: "filter.version", Message: "all-versions selection does not accept a version"}
		}
	case ExactVersion, CumulativeVersions:
		if filter.Version == nil {
			return VersionFilter{}, &Diagnostic{Field: "filter.version", Message: "exact/cumulative selection requires a version"}
		}
		if _, err := ParseVersion(filter.Version.String()); err != nil {
			return VersionFilter{}, &Diagnostic{Field: "filter.version", Message: err.Error()}
		}
	default:
		return VersionFilter{}, &Diagnostic{Field: "filter.mode", Message: fmt.Sprintf("unknown version filter %q", filter.Mode)}
	}
	filter.Version = clonePointer(filter.Version)
	return filter, nil
}

// Matches validates both filter and target before matching. In a workspace query
// the shared resolver supplies the effective target, never implemented_in.
// Contract: governance/governance-schema-v2.md §§6.1–6.2.
func (filter VersionFilter) Matches(target Version) (bool, error) {
	normalized, err := filter.normalized()
	if err != nil {
		return false, err
	}
	if _, err := ParseVersion(target.String()); err != nil {
		return false, err
	}
	return normalized.matchesKnownTarget(target), nil
}

func (filter VersionFilter) matchesKnownTarget(target Version) bool {
	switch filter.Mode {
	case AllVersions:
		return true
	case ExactVersion:
		return target.String() == filter.Version.String()
	default:
		return compareKnownVersionPrecedence(target, *filter.Version) <= 0
	}
}
