package governance

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const WorkspaceOriginsOnly Coverage = "workspace-origins-only"

var ErrOriginCoverage = errors.New("validated before and after origin snapshots are required")

// OriginRegistration associates a permanent prefix/counter with its current
// registration, not with the current containers of points from that origin.
// HighestIssued is the largest canonical ID present in this snapshot; missing
// history is never inferred from gaps, metadata/legacy IDs or a low point count.
// Contract: governance/governance-schema-v2.md §§3.1,4.3.
type OriginRegistration struct {
	Fragment        FragmentRegistration
	CounterLocation IdentityLocation
	HighestIssued   *PointIdentity
	CurrentPoints   int
}

type OriginSnapshot struct{ Origins []OriginRegistration }

// WorkspaceOriginIndex certifies local records, global identity uniqueness,
// registered point origins and counters strictly above all present suffixes.
// History requires an explicit before/after comparison. Dependency validation,
// allocation, readiness and external registers have separate stages.
// Contract: governance/governance-schema-v2.md §§3.1,4.3,9.
type WorkspaceOriginIndex struct {
	identities *WorkspaceIdentityIndex
	data       OriginSnapshot
	byPrefix   map[string]int
}

func (index *WorkspaceOriginIndex) Coverage() Coverage {
	if index == nil || index.identities == nil {
		return ""
	}
	return WorkspaceOriginsOnly
}

func (index *WorkspaceOriginIndex) Snapshot() OriginSnapshot { return cloneRecord(index.data) }

// Origin returns a detached registration only for an existing canonical point.
// Its file may differ from the registration's path after point movement.
func (index *WorkspaceOriginIndex) Origin(id PointID) (OriginRegistration, bool) {
	if _, known := index.identities.Point(id); !known {
		return OriginRegistration{}, false
	}
	prefix, _ := pointOriginNumber(id)
	return cloneRecord(index.data.Origins[index.byPrefix[prefix]]), true
}

// pointOriginNumber splits an already validated opaque canonical ID and removes
// its required padding for exact decimal comparison, with no machine-word bound.
// Contract: governance/governance-schema-v2.md §4.3.
func pointOriginNumber(id PointID) (string, string) {
	prefix, number, _ := strings.Cut(id.String(), "-")
	return prefix, strings.TrimLeft(number, "0")
}

// ValidateWorkspaceOrigins uses complete identity validation, then examines every
// canonical point from every registered scope/state by its permanent prefix.
// It never derives an origin from the containing file or repairs a counter.
// Counter diagnostics identify the index field and maximum point's source.
// Contract: governance/governance-schema-v2.md §§2.2,3.1,4.3,9.
func ValidateWorkspaceOrigins(ctx context.Context, discovery *WorkspaceDiscovery) (*WorkspaceOriginIndex, error) {
	identities, err := ValidateWorkspaceIdentities(ctx, discovery)
	if err != nil {
		return nil, err
	}
	return validateWorkspaceOrigins(ctx, discovery, identities)
}

// validateWorkspaceOrigins consumes the shared validated identities when checks
// are composed; public origin-only validation retains its narrower coverage.
// Contract: governance/governance-schema-v2.md §§3.1,4.3,9.
func validateWorkspaceOrigins(ctx context.Context, discovery *WorkspaceDiscovery, identities *WorkspaceIdentityIndex) (*WorkspaceOriginIndex, error) {
	syntax, err := ParseYAML("index.yaml", discovery.data.IndexSource)
	if err != nil {
		return nil, err
	}
	registrations := mappingNodeValue(syntax.Root, "fragments")
	result := &WorkspaceOriginIndex{identities: identities, byPrefix: map[string]int{}, data: OriginSnapshot{Origins: []OriginRegistration{}}}
	for i, registration := range discovery.data.Index.Fragments {
		node := mappingNodeValue(registrations.Content[i], "next_point_id")
		location := IdentityLocation{File: "index.yaml", Line: node.Line, Field: fmt.Sprintf("fragments[%d].next_point_id", i+1)}
		result.byPrefix[registration.PointPrefix] = i
		result.data.Origins = append(result.data.Origins, OriginRegistration{Fragment: registration, CounterLocation: location})
	}
	for _, point := range identities.index.data.Points {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		prefix, number := pointOriginNumber(point.ID)
		position, known := result.byPrefix[prefix]
		if !known {
			return nil, originError(point.Location, fmt.Sprintf("canonical point %s has unregistered origin prefix %s; current file location does not establish an origin", point.ID, prefix))
		}
		origin := &result.data.Origins[position]
		origin.CurrentPoints++
		if origin.HighestIssued != nil {
			_, highest := pointOriginNumber(origin.HighestIssued.ID)
			if compareDecimalNumbers(number, highest) <= 0 {
				continue
			}
		}
		copy := point
		origin.HighestIssued = &copy
	}
	for _, origin := range result.data.Origins {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if origin.HighestIssued == nil {
			continue
		}
		_, highest := pointOriginNumber(origin.HighestIssued.ID)
		if compareDecimalNumbers(origin.Fragment.NextPointID.String(), highest) <= 0 {
			point := origin.HighestIssued
			return nil, originError(origin.CounterLocation, fmt.Sprintf("next_point_id %s for origin %s must be strictly greater than issued %s at %s:%d (%s)", origin.Fragment.NextPointID, origin.Fragment.PointPrefix, point.ID, point.Location.File, point.Location.Line, point.Location.Field))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func originError(location IdentityLocation, message string) error {
	return &Diagnostic{File: location.File, Line: location.Line, Field: location.Field, Message: message}
}
