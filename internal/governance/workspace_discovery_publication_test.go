//go:build linux

package governance

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestV2DiscoveryPublicationBoundary exercises discovery against actual
// journaled publication, then verifies committed sources and retained backup
// exclusion. A reader must not assemble the new index with old fragment bytes.
func TestV2DiscoveryPublicationBoundary(t *testing.T) {
	root := t.TempDir()
	ledger := filepath.Join(root, "governance")
	indexBefore := discoveryIndex(discoveryRegistration("core.yaml", "CORE", ""))
	coreBefore := discoverySource("2")
	writeDiscoveryFile(t, ledger, "index.yaml", indexBefore)
	writeDiscoveryFile(t, ledger, "core.yaml", coreBefore)
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "discovery-test", []string{"governance/index.yaml", "governance/core.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	stage, err := lease.StageWorkspace(lockTestContext(t), []string{"governance/index.yaml", "governance/core.yaml"},
		[]WorkspaceChange{{Path: "governance/index.yaml", Data: []byte(strings.ReplaceAll(indexBefore, "Before", "After"))}, {Path: "governance/core.yaml", Data: []byte(strings.ReplaceAll(coreBefore, "Before", "After"))}},
		func(_ context.Context, candidate CandidateWorkspace) error {
			indexSource, err := candidate.ReadFile("governance/index.yaml")
			if err != nil {
				return err
			}
			index, err := ParseV2Index("index.yaml", indexSource)
			if err != nil {
				return err
			}
			coreSource, err := candidate.ReadFile("governance/core.yaml")
			if err != nil {
				return err
			}
			_, err = ParseV2Fragment("core.yaml", coreSource, index)
			return err
		})
	if err != nil {
		t.Fatal(err)
	}
	probed := false
	stage.fault = func(point, file string) error {
		if point == "after:install" && file == "governance/index.yaml" {
			probed = true
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			if discovery, err := DiscoverV2Workspace(ctx, ledger); discovery != nil || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("discovery crossed partial publication", discovery, err)
			}
		}
		return nil
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{KeepBackups: true})
	if err != nil || !result.Committed || !probed {
		t.Fatal(result, err)
	}
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	data := discovery.Snapshot()
	if len(data.Fragments) != 1 || *data.Index.Purpose != "After" || !strings.Contains(string(data.Fragments[0].Source), "purpose: After") {
		t.Fatal("did not read the complete committed sources")
	}
}
