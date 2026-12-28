package governance

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPointPlanningMultiFileRollbackAndGuardedReaders(t *testing.T) {
	for _, operation := range []string{"move", "default"} {
		for _, mode := range []string{"commit", "first install failure", "last install failure", "installed validation failure", "input changed", "inventory changed"} {
			t.Run(operation+mode, func(t *testing.T) {
				ledger := planningFixture(t)
				ctx := lockTestContext(t)
				request := PointPlanningRequest{Operation: "move", Target: "A-000002", Destination: "b.destination"}
				if operation == "default" {
					request = PointPlanningRequest{Operation: "default", Scope: "index", Version: planningVersion("0.6.0")}
				}
				originals := map[string]string{}
				for _, file := range []string{"index.yaml", "a.yaml", "b.yaml", "c.yaml"} {
					originals[file] = readTestFile(t, filepath.Join(ledger, file))
				}
				preview, err := PreviewWorkspacePointPlanning(ctx, ledger, request)
				if err != nil || len(preview.Changes) != 2 {
					t.Fatal(preview, err)
				}
				lease, err := AcquireWorkspaceWrite(ctx, ledger, "planning-matrix", preview.AffectedFiles)
				if err != nil {
					t.Fatal(err)
				}
				stage, result, err := lease.StagePointPlanning(ctx, request)
				if err != nil {
					t.Fatal(err)
				}
				result.Changes[0].Data[0] = '!'
				if len(result.PinnedIDs) > 0 {
					result.PinnedIDs[0] = "changed preview"
				}
				installed := 0
				stage.fault = func(event, file string) error {
					if event == "after:install" {
						installed++
						blocked, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
						defer cancel()
						if _, err := PreviewWorkspacePointPlanning(blocked, ledger, request); !errors.Is(err, context.DeadlineExceeded) {
							t.Fatal("reader observed partial publication", err)
						}
						if mode == "first install failure" && installed == 1 || mode == "last install failure" && installed == 2 {
							return errors.New("planning installation failure")
						}
					}
					if event == "validate:installed" && mode == "installed validation failure" {
						return errors.New("planning installed validation failure")
					}
					return nil
				}
				if mode == "input changed" {
					writeDiscoveryFile(t, ledger, "c.yaml", originals["c.yaml"]+"\n# external mutation\n")
				}
				if mode == "inventory changed" {
					writeDiscoveryFile(t, ledger, "unregistered.yaml", "schema_version: 2\n")
				}
				publication, err := stage.Publish(ctx, PublishOptions{})
				if mode == "commit" {
					if err != nil || !publication.Committed {
						t.Fatal(publication, err)
					}
				} else {
					if err == nil || publication.Committed {
						t.Fatal("failure injection ignored", publication, err)
					}
					if !publication.RolledBack && !publication.RecoveryRequired {
						if err := stage.Abort(); err != nil {
							t.Fatal(err)
						}
					}
				}
				if err := lease.Close(); err != nil {
					t.Fatal(err)
				}
				if mode != "commit" {
					for file, want := range originals {
						if mode == "input changed" && file == "c.yaml" {
							want += "\n# external mutation\n"
						}
						if readTestFile(t, filepath.Join(ledger, file)) != want {
							t.Fatal("partial planning state survived failure", file)
						}
					}
				}
			})
		}
	}
}
func TestPointPlanningRejectsInvalidOrStaleScope(t *testing.T) {
	ledger := planningFixture(t)
	ctx := lockTestContext(t)
	for _, request := range []PointPlanningRequest{
		{Operation: "reschedule", Target: "A-000002"}, {Operation: "reschedule", Target: "A-000002", Inherit: true, Version: planningVersion("0.3.0")},
		{Operation: "reschedule", Target: "A-999999", Version: planningVersion("0.3.0")}, {Operation: "reschedule", Target: "legacy-move", Version: planningVersion("0.3.0")},
		{Operation: "move", Target: "A-000002", Destination: "unknown"}, {Operation: "move", Target: "A-000002", Destination: "a.local", Version: planningVersion("0.3.0")},
		{Operation: "default", Scope: "index", Inherit: true}, {Operation: "default", Scope: "index", Target: "extra", Version: planningVersion("0.3.0")},
		{Operation: "default", Scope: "fragment", Target: "missing.yaml", Inherit: true}, {Operation: "default", Scope: "unknown", Version: planningVersion("0.3.0")},
	} {
		if _, err := PreviewWorkspacePointPlanning(ctx, ledger, request); err == nil {
			t.Fatal("invalid planning request accepted", request)
		}
	}
	request := PointPlanningRequest{Operation: "move", Target: "A-000002", Destination: "b.destination"}
	lease, err := AcquireWorkspaceWrite(ctx, ledger, "wrong-write-set", []string{"governance/a.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := lease.StagePointPlanning(ctx, request); err == nil {
		t.Fatal("missing destination write accepted")
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	// Historical defaults, dates and counter state remain untouched by preview.
	before := planningQuery(t, ledger).data
	if _, err := PreviewWorkspacePointPlanning(ctx, ledger, PointPlanningRequest{Operation: "default", Scope: "fragment", Target: "a.yaml", Inherit: true}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, planningQuery(t, ledger).data) {
		t.Fatal("preview changed workspace")
	}
}
