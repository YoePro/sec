package governance

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"reflect"
)

// checkOriginalSnapshots prevents replacement inputs from changing between the
// locked discovery and staging's own file snapshots. Later conflict checks retain
// staging's full identity, mode, time and byte fingerprints through publication.
// Contract: governance/governance-schema-v2.md §10(1)–(3).
func (plan *pointAllocationPlan) checkOriginalSnapshots(stage *StagedWorkspace) error {
	check := func(name string, expected []byte) error {
		actual, exists := stage.inputs[name]
		if !exists || !actual.exists || !bytes.Equal(actual.data, expected) {
			return fmt.Errorf("%w: allocation discovery snapshot %s", ErrInputChanged, name)
		}
		return nil
	}
	if err := check(path.Join(plan.ledgerName, "index.yaml"), plan.before.data.IndexSource); err != nil {
		return err
	}
	for _, source := range plan.before.data.Fragments {
		if err := check(path.Join(plan.ledgerName, source.Registration.Path), source.Source); err != nil {
			return err
		}
	}
	return nil
}

// validate uses only candidate bytes for semantic checks. Name-only inventory
// checks catch added/unregistered or missing files without reopening old source
// contents. Every unchanged input must equal the locked discovery snapshot.
// Contract: governance/governance-schema-v2.md §§3.1,4.3,10(3)–(5).
func (plan *pointAllocationPlan) validate(ctx context.Context, candidate CandidateWorkspace) error {
	if err := plan.checkInventory(ctx); err != nil {
		return err
	}
	if !reflect.DeepEqual(candidate.Files(), plan.inputs) {
		return fmt.Errorf("allocation candidate inventory changed")
	}
	for _, name := range plan.inputs {
		actual, err := candidate.ReadFile(name)
		if err != nil {
			return err
		}
		if !bytes.Equal(actual, plan.expected[name]) {
			return fmt.Errorf("%w: allocation snapshot %s", ErrInputChanged, name)
		}
	}
	data := cloneRecord(plan.before.data)
	data.IndexSource, _ = candidate.ReadFile(path.Join(plan.ledgerName, "index.yaml"))
	index, err := ParseV2Index("index.yaml", data.IndexSource)
	if err != nil {
		return err
	}
	data.Index = index.Snapshot()
	for i := range data.Fragments {
		source := &data.Fragments[i]
		source.Source, _ = candidate.ReadFile(path.Join(plan.ledgerName, source.Registration.Path))
		for _, registration := range data.Index.Fragments {
			if registration.Path == source.Registration.Path {
				source.Registration = registration
				break
			}
		}
	}
	after := &WorkspaceDiscovery{data: data}
	integrity, err := ValidateWorkspaceIntegrity(ctx, after)
	if err != nil {
		return err
	}
	if err := ValidateOriginTransition(ctx, plan.origins, integrity.origins); err != nil {
		return err
	}
	if err := plan.checkPreservation(after); err != nil {
		return err
	}
	return plan.checkInventory(ctx)
}

func (plan *pointAllocationPlan) checkInventory(ctx context.Context) error {
	return checkWorkspaceInventory(ctx, plan.ledgerDir, plan.ledgerName, plan.expected, plan.before)
}

// checkWorkspaceInventory reuses discovery's name-only policy for mutations.
// Contract: governance/governance-schema-v2.md §§3.1,10.
func checkWorkspaceInventory(ctx context.Context, ledgerDir, ledgerName string, expected map[string][]byte, before *WorkspaceDiscovery) error {
	root, err := os.OpenRoot(ledgerDir)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	walkErr := walkV2Candidates(ctx, root.FS(), func(name string) error {
		if _, known := expected[path.Join(ledgerName, name)]; !known {
			return &Diagnostic{File: name, Field: "registration", Message: "unregistered fragment appeared during workspace mutation"}
		}
		seen[name] = true
		return nil
	})
	closeErr := root.Close()
	if walkErr != nil {
		return walkErr
	}
	if closeErr != nil {
		return closeErr
	}
	for _, source := range before.data.Fragments {
		if !seen[source.Registration.Path] {
			return &Diagnostic{File: source.Registration.Path, Field: "source", Message: "registered fragment disappeared during workspace mutation"}
		}
	}
	return ctx.Err()
}

// checkPreservation verifies the intended semantic delta after serialization:
// only one counter and one inserted minimal point. Existing optional evidence,
// aliases, defaults, historical dates and record order retain their exact values.
// Contract: governance/governance-schema-v2.md §§2.1,4.3–4.4,10.
func (plan *pointAllocationPlan) checkPreservation(after *WorkspaceDiscovery) error {
	adjusted := cloneRecord(after.data.Index)
	for i := range adjusted.Fragments {
		if adjusted.Fragments[i].Path == plan.request.Fragment {
			adjusted.Fragments[i].NextPointID = plan.preview.PreviousCounter
		}
	}
	if !reflect.DeepEqual(adjusted, plan.before.data.Index) {
		return fmt.Errorf("allocation changed unrelated index facts")
	}
	var beforeSource, afterSource []byte
	for _, source := range plan.before.data.Fragments {
		if source.Registration.Path == plan.request.Fragment {
			beforeSource = source.Source
		}
	}
	for _, source := range after.data.Fragments {
		if source.Registration.Path == plan.request.Fragment {
			afterSource = source.Source
		}
	}
	before, err := ParseV2Fragment(plan.request.Fragment, beforeSource, &Index{data: plan.before.data.Index})
	if err != nil {
		return err
	}
	current, err := ParseV2Fragment(plan.request.Fragment, afterSource, &Index{data: after.data.Index})
	if err != nil {
		return err
	}
	model := current.Snapshot()
	found := false
	for i := range model.Integrations {
		integration := &model.Integrations[i]
		if integration.ID != plan.request.IntegrationID {
			continue
		}
		if len(integration.Remaining) == 0 {
			return fmt.Errorf("allocation did not insert its new point")
		}
		last := plan.request.Position - 1
		if plan.request.Position == 0 {
			last = len(integration.Remaining) - 1
		}
		if last < 0 || last >= len(integration.Remaining) {
			return fmt.Errorf("allocation position out of range")
		}
		expected := plan.allocatedPoint()
		if !reflect.DeepEqual(integration.Remaining[last], expected) {
			return fmt.Errorf("allocation new point differs from its generated record")
		}
		integration.Remaining = append(integration.Remaining[:last], integration.Remaining[last+1:]...)
		found = true
	}
	if !found || !reflect.DeepEqual(model, before.Snapshot()) {
		return fmt.Errorf("allocation changed preexisting fragment facts")
	}
	return nil
}
