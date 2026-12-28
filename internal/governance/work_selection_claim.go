package governance

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type SelectionClaimRequest struct {
	Selection SelectionRequest
	Claimant  string
	Lease     time.Duration
}
type SelectionClaimPreview struct {
	Selection WorkSelection       `json:"selection"`
	Claim     *ClaimChangePreview `json:"claim"`
}

// previewSelectionClaim selects from the freshly computed eligible set and
// creates an ordinary claim without override. One actual observation clock
// controls readiness, expiry boundaries and the new claim event.
// Contract: governance/governance-schema-v2.md §§6.4,8–10.
func (s *operationalSnapshot) previewSelectionClaim(ctx context.Context, request SelectionClaimRequest) (SelectionClaimPreview, error) {
	if strings.TrimSpace(request.Claimant) == "" || request.Lease < 0 {
		return SelectionClaimPreview{}, fmt.Errorf("selection claim requires an explicit claimant and nonnegative lease (zero defaults to 2h)")
	}
	selected, err := s.selectWork(ctx, request.Selection)
	if err != nil {
		return SelectionClaimPreview{}, err
	}
	report := SelectionClaimPreview{Selection: selected}
	if selected.Empty {
		return report, nil
	}
	now, err := claimTime(selected.ObservedAt)
	if err != nil {
		return SelectionClaimPreview{}, err
	}
	preview, err := s.preview(ClaimChangeRequest{Operation: "claim", PointID: selected.Point.ID, Claimant: request.Claimant, Lease: request.Lease, Now: now})
	if err != nil {
		return SelectionClaimPreview{}, err
	}
	report.Claim = &preview
	return report, nil
}
func PreviewWorkspaceSelectionClaim(ctx context.Context, dir string, request SelectionClaimRequest) (SelectionClaimPreview, error) {
	return operationalRead(ctx, dir, request.Selection.Filter, func(s *operationalSnapshot) (SelectionClaimPreview, error) {
		return s.previewSelectionClaim(ctx, request)
	})
}

// StageSelectionClaim recomputes readiness and makes the choice under the same
// exclusive writer lease that owns staging and publication. A prior read-only
// selection is never accepted as authorization. All captured workspace/decision/
// claim inputs must still match at publication; completed/removed or newly
// blocked/reserved targets cannot be claimed through a stale selection.
// Contract: governance/governance-schema-v2.md §§6.3–6.4,8–10.
func (lease *WorkspaceLease) StageSelectionClaim(ctx context.Context, request SelectionClaimRequest) (*StagedWorkspace, SelectionClaimPreview, error) {
	var report SelectionClaimPreview
	snapshot, preview, err := lease.planOperationalClaim(ctx, request.Selection.Filter, func(s *operationalSnapshot) (ClaimChangePreview, error) {
		var err error
		report, err = s.previewSelectionClaim(ctx, request)
		if err != nil {
			return ClaimChangePreview{}, err
		}
		if report.Claim == nil {
			return ClaimChangePreview{Unchanged: true}, nil
		}
		return *report.Claim, nil
	})
	if err != nil {
		return nil, SelectionClaimPreview{}, err
	}
	if report.Selection.Empty {
		return nil, report, nil
	}
	stage, _, err := lease.stageClaimPreview(ctx, snapshot, preview)
	if err != nil {
		return nil, SelectionClaimPreview{}, err
	}
	return stage, cloneRecord(report), nil
}
