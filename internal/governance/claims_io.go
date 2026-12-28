package governance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"time"
)

type operationalSnapshot struct {
	ledgerDir, ledgerName string
	discovery             *WorkspaceDiscovery
	query                 *WorkspaceVersionQuery
	registers             *DecisionRegisters
	claims                *ClaimState
	originals             map[string]fileSnapshot
}

// readOperationalSnapshot captures the registered workspace, paired decisions
// and claim file under the caller's single shared/exclusive lease. It never
// creates an operational directory in a read/preview operation.
// Contract: governance/governance-schema-v2.md §§6.3,8–10.
func readOperationalSnapshot(ctx context.Context, lease *WorkspaceLease, filter VersionFilter) (result *operationalSnapshot, err error) {
	ledgerDir := filepath.Dir(lease.dir)
	ledgerName := filepath.Base(ledgerDir)
	ledger, err := os.OpenRoot(ledgerDir)
	if err != nil {
		return nil, err
	}
	discovery, readErr := discoverV2Root(ctx, ledger)
	if err := errors.Join(readErr, ledger.Close()); err != nil {
		return nil, err
	}
	query, err := FilterWorkspaceVersions(ctx, discovery, filter)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(ledgerDir))
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			result = nil
			err = errors.Join(err, closeErr)
		}
	}()
	registers, originals, err := readDecisionRegisters(ctx, root)
	if err != nil {
		return nil, err
	}
	contents := map[string][]byte{path.Join(ledgerName, "index.yaml"): discovery.data.IndexSource}
	for _, fragment := range discovery.data.Fragments {
		contents[path.Join(ledgerName, fragment.Registration.Path)] = fragment.Source
	}
	for name, want := range contents {
		snapshot, err := snapshotFile(ctx, root, name)
		if err != nil {
			return nil, err
		}
		if !snapshot.exists || !bytes.Equal(snapshot.data, want) {
			return nil, fmt.Errorf("%w: %s", ErrInputChanged, name)
		}
		originals[name] = snapshot
	}
	claimsName := path.Join(ledgerName, ClaimsRelativePath)
	var source fileSnapshot
	info, err := root.Lstat(path.Dir(claimsName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("claim store requires a real directory")
		}
		source, err = snapshotFile(ctx, root, claimsName)
		if err != nil {
			return nil, err
		}
	}
	claims, err := ParseClaims(claimsName, source.data, source.exists)
	if err != nil {
		return nil, err
	}
	originals[claimsName] = source
	return &operationalSnapshot{ledgerDir, ledgerName, discovery, query, registers, claims, originals}, nil
}
func operationalRead[T any](ctx context.Context, dir string, filter VersionFilter, read func(*operationalSnapshot) (T, error)) (result T, err error) {
	lease, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		return result, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			var empty T
			result = empty
			err = errors.Join(err, closeErr)
		}
	}()
	snapshot, err := readOperationalSnapshot(ctx, lease, filter)
	if err != nil {
		return result, err
	}
	return read(snapshot)
}

// ReadWorkspaceReadiness makes one coherent fail-closed read; it does not select,
// claim or mutate points. Queries on legacy or incomplete workspaces are refused.
// Contract: governance/governance-schema-v2.md §§6.3,8–10.
func ReadWorkspaceReadiness(ctx context.Context, dir string, filter VersionFilter, scope StatisticsScope, now time.Time) (ReadinessReport, error) {
	return operationalRead(ctx, dir, filter, func(s *operationalSnapshot) (ReadinessReport, error) {
		return ComputeReadiness(ctx, s.query, s.registers, s.claims, now, scope)
	})
}

type ClaimListing struct {
	SchemaVersion int           `json:"schema_version"`
	ObservedAt    string        `json:"observed_at"`
	ActiveOnly    bool          `json:"active_only"`
	Claims        []ListedClaim `json:"claims"`
}
type ListedClaim struct {
	Claim
	Active           bool   `json:"active"`
	Expired          bool   `json:"expired"`
	ClockBeforeClaim bool   `json:"clock_before_claim"`
	TargetState      string `json:"target_state"`
}

// ListWorkspaceClaims includes stale targets explicitly. Active means time-live,
// even if a human has since removed/completed the point; expiry alone never
// rewrites the original timestamps. Claims cannot reserve another checkout.
// Contract: governance/governance-schema-v2.md §8.
func ListWorkspaceClaims(ctx context.Context, dir string, now time.Time, activeOnly bool) (ClaimListing, error) {
	if err := validClaimClock(now); err != nil {
		return ClaimListing{}, err
	}
	return operationalRead(ctx, dir, VersionFilter{}, func(s *operationalSnapshot) (ClaimListing, error) {
		report := ClaimListing{SchemaVersion: 1, ObservedAt: now.UTC().Format(time.RFC3339Nano), ActiveOnly: activeOnly, Claims: []ListedClaim{}}
		points := readinessPoints(s.query)
		for _, c := range s.claims.records {
			active := claimActive(c, now)
			if activeOnly && !active {
				continue
			}
			state := "missing"
			if point, ok := points[c.PointID]; ok {
				state = point.state
			}
			start, _ := claimTime(c.ClaimedAt)
			report.Claims = append(report.Claims, ListedClaim{c, active, !active, now.Before(start), state})
		}
		return report, nil
	})
}
func (s *operationalSnapshot) preview(request ClaimChangeRequest) (ClaimChangePreview, error) {
	preview, err := previewClaimChange(s.claims, readinessPoints(s.query), request)
	if err != nil || preview.Unchanged {
		return preview, err
	}
	data, err := encodeClaims(preview.After)
	if err != nil {
		return ClaimChangePreview{}, err
	}
	name := path.Join(s.ledgerName, ClaimsRelativePath)
	if _, err := ParseClaims(name, data, true); err != nil {
		return ClaimChangePreview{}, err
	}
	preview.Changes = []WorkspaceChange{{Path: name, Data: data}}
	if before := s.originals[name]; before.exists {
		preview.Originals = []WorkspaceChange{{Path: name, Data: bytes.Clone(before.data)}}
	}
	return preview, nil
}
func PreviewWorkspaceClaim(ctx context.Context, dir string, request ClaimChangeRequest) (ClaimChangePreview, error) {
	return operationalRead(ctx, dir, VersionFilter{}, func(s *operationalSnapshot) (ClaimChangePreview, error) { return s.preview(request) })
}
