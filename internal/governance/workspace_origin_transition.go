package governance

import (
	"context"
	"fmt"
)

// ValidateOriginTransition compares two independently validated snapshots.
// Renamed registrations are matched by permanent prefix; moved/reopened points
// by canonical ID, never by description or container. Origins/counters cannot
// be dropped automatically, counters cannot decrease even with no live points,
// and newly appearing IDs below the previous counter cannot reuse removed IDs
// or gaps. Existing legacy aliases follow their surviving canonical points.
// This does not infer operation intent, rewrite IDs, allocate numbers, prove
// unseen history or coordinate separate checkouts. Mutation commands must use
// the comparison under their transaction lock with their own operation checks.
// Contract: governance/governance-schema-v2.md §§3.1,4.3,10.
func ValidateOriginTransition(ctx context.Context, before, after *WorkspaceOriginIndex) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if before == nil || after == nil || before.identities == nil || after.identities == nil {
		return ErrOriginCoverage
	}
	for _, previous := range before.data.Origins {
		if err := ctx.Err(); err != nil {
			return err
		}
		position, exists := after.byPrefix[previous.Fragment.PointPrefix]
		if !exists {
			return originError(previous.CounterLocation, fmt.Sprintf("previous origin %s and its counter must be retained; removal/retirement requires an explicit policy change, including after point movement or deletion", previous.Fragment.PointPrefix))
		}
		current := after.data.Origins[position]
		if compareDecimalNumbers(current.Fragment.NextPointID.String(), previous.Fragment.NextPointID.String()) < 0 {
			return originError(current.CounterLocation, fmt.Sprintf("next_point_id for origin %s cannot decrease from %s to %s (previous index.yaml:%d)", current.Fragment.PointPrefix, previous.Fragment.NextPointID, current.Fragment.NextPointID, previous.CounterLocation.Line))
		}
	}
	for _, point := range after.identities.index.data.Points {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, existing := before.identities.Point(point.ID); existing {
			continue
		}
		prefix, number := pointOriginNumber(point.ID)
		if position, known := before.byPrefix[prefix]; known {
			previous := before.data.Origins[position]
			if compareDecimalNumbers(number, previous.Fragment.NextPointID.String()) < 0 {
				return originError(point.Location, fmt.Sprintf("newly appearing point %s reuses a number below previous next_point_id %s for origin %s; removed IDs and gaps cannot be reissued", point.ID, previous.Fragment.NextPointID, prefix))
			}
		}
	}
	for _, legacy := range after.identities.index.data.LegacyIDs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if previous, exists := before.identities.index.legacy[legacy.ID]; exists && previous.PointID != legacy.PointID {
			return identityConflict(legacy.Location, "permanent legacy ID cannot be reassigned to a different canonical point", previous.Location)
		}
	}
	for _, legacy := range before.identities.index.data.LegacyIDs {
		if err := ctx.Err(); err != nil {
			return err
		}
		point, exists := after.identities.Point(legacy.PointID)
		if !exists {
			continue
		} // Removal policy belongs to the mutation operation.
		current, retained := after.identities.index.legacy[legacy.ID]
		if !retained || current.PointID != legacy.PointID {
			return identityConflict(point, "surviving canonical point must retain its permanent legacy ID "+legacy.ID, legacy.Location)
		}
	}
	return ctx.Err()
}
