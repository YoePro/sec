package governance

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// LegacyEditRequest adapts integration-oriented CLI edits without creating a
// second point/identity/state model. IDs here always name integrations.
// Contract: governance/governance-schema-v2.md §§4,9–10.
type LegacyEditRequest struct {
	Operation, ID, Field, Value, Selector, Destination string
	Fragment, Status, Summary                          string
	Position                                           int
	Files                                              []string
	Paths                                              map[string]string
	Now                                                time.Time
}
type LegacyEditPreview struct {
	Operation          string
	AffectedFiles      []string
	Changes, Originals []WorkspaceChange
}

// planLegacyEdit delegates identity issuance, state and planning to their
// existing authoritative planners, resolving positional selectors under the
// caller's reader or writer lease. Legacy evidence cannot imply completion.
// Contract: governance/governance-schema-v2.md §§4.2–4.4,6,9–10.
func planLegacyEdit(ctx context.Context, ledgerDir string, before *WorkspaceDiscovery, request LegacyEditRequest) (LegacyEditPreview, error) {
	query, err := FilterWorkspaceVersions(ctx, before, VersionFilter{})
	if err != nil {
		return LegacyEditPreview{}, err
	}
	name := filepath.Base(ledgerDir)
	result := LegacyEditPreview{Operation: request.Operation}
	finish := func(changes, originals []WorkspaceChange) (LegacyEditPreview, error) {
		result.Changes, result.Originals = changes, originals
		for _, change := range changes {
			result.AffectedFiles = append(result.AffectedFiles, change.Path)
		}
		if len(result.AffectedFiles) == 0 {
			result.AffectedFiles = []string{filepath.ToSlash(filepath.Join(name, "index.yaml"))}
		}
		sortLegacyPreview(&result)
		return result, nil
	}
	var location IdentityLocation
	var model *Integration
	if request.Operation != "fmt" && request.Operation != "new" && request.Operation != "repath" {
		var found bool
		location, found = query.integrity.origins.identities.Integration(request.ID)
		if !found {
			return result, fmt.Errorf("unknown integration %q; legacy editing IDs name integrations; use point commands for point IDs", request.ID)
		}
		for _, fragment := range query.data.Fragments {
			for _, integration := range fragment.Unfiltered.Integrations {
				if integration.ID == request.ID {
					value := integration
					model = &value
				}
			}
		}
	}
	if request.Operation == "add" && request.Field == "remaining" {
		for _, point := range model.Remaining {
			if point.Description == request.Value {
				return result, fmt.Errorf("remaining already contains this description; use point edit for an existing point")
			}
		}
		plan, err := planPointAllocationSnapshot(ctx, ledgerDir, PointAllocationRequest{Fragment: location.File, IntegrationID: request.ID, Description: request.Value, Position: request.Position, Clock: func() time.Time { return request.Now }})
		if err != nil {
			return result, err
		}
		if err := plan.validate(ctx, CandidateWorkspace{files: plan.expected}); err != nil {
			return result, err
		}
		return finish(plan.preview.Changes, plan.preview.Originals)
	}
	if request.Operation == "set" && request.Field == "target_version" {
		version, err := ParseVersion(request.Value)
		if err != nil {
			return result, err
		}
		preview, err := planPointPlanning(ctx, before, PointPlanningRequest{Operation: "default", Scope: "integration", Target: request.ID, Version: &version})
		if err != nil {
			return result, err
		}
		preview = qualifyPlanningPreview(name, preview)
		return finish(preview.Changes, preview.Originals)
	}
	pointRequest := PointChangeRequest{Now: request.Now}
	if request.Operation == "verify" {
		pointRequest.Operation, pointRequest.Target, pointRequest.Integration = "verify", request.ID, true
		pointRequest.Evidence = &VerificationInput{Result: request.Value}
		if request.Field != "" {
			value := request.Field
			pointRequest.Evidence.Command = &value
		}
	} else if (request.Operation == "remove" || request.Operation == "move") && legacyPointState(request.Field) {
		list := *statePointList(model, request.Field)
		index, err := legacySelector(len(list), request.Selector, func(i int) bool {
			return list[i].Description == request.Selector || list[i].ID.String() == request.Selector
		})
		if err != nil {
			return result, fmt.Errorf("%s.%s: %w", request.ID, request.Field, err)
		}
		pointRequest.Target = list[index].ID.String()
		if request.Operation == "remove" {
			pointRequest.Operation = "remove"
		} else {
			if request.Field == request.Destination {
				return result, fmt.Errorf("source and destination are both %q", request.Field)
			}
			pointRequest.Operation = map[string]string{"remaining": "reopen", "partial": "mark-partial"}[request.Destination]
			if request.Destination == "implemented" {
				return result, fmt.Errorf("completion needs fresh evidence: use point mark-done -result TEXT -success %s", pointRequest.Target)
			}
			if pointRequest.Operation == "" {
				return result, fmt.Errorf("point state destination must be remaining, partial or implemented; use point move for a different integration")
			}
		}
	}
	if pointRequest.Operation != "" {
		preview, err := previewPointChange(ctx, before, pointRequest)
		if err != nil {
			return result, err
		}
		preview = qualifyPointPreview(name, preview)
		return finish(preview.Changes, preview.Originals)
	}
	preview, err := planLegacyDocuments(ctx, before, query, request, name)
	if err != nil {
		return result, err
	}
	return finish(preview.Changes, preview.Originals)
}
func legacyPointState(field string) bool {
	return field == "implemented" || field == "partial" || field == "remaining"
}
func legacySelector(length int, selector string, match func(int) bool) (int, error) {
	if n, err := strconv.Atoi(selector); err == nil {
		if n < 1 || n > length {
			return 0, fmt.Errorf("position %d is outside 1..%d", n, length)
		}
		return n - 1, nil
	}
	found := -1
	for i := 0; i < length; i++ {
		if match(i) {
			if found >= 0 {
				return 0, fmt.Errorf("ambiguous selector; use a canonical ID or position")
			}
			found = i
		}
	}
	if found < 0 {
		return 0, fmt.Errorf("no item matches %q", selector)
	}
	return found, nil
}
func legacyFieldError(field string) error {
	return fmt.Errorf("v2 integration field %q cannot be changed by this legacy command; status is derived; use point new/edit/comment/note/verify/mark-done/reschedule for controlled point data", strings.TrimSpace(field))
}
