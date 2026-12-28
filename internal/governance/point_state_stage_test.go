package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPointStatePublicationGuardsAndRollback(t *testing.T) {
	for _, mode := range []string{"commit", "abort", "other input changed", "index changed", "inventory changed", "install failure", "installed validation failure"} {
		t.Run(mode, func(t *testing.T) {
			ledger := pointStateFixture(t)
			ctx := lockTestContext(t)
			source := readTestFile(t, filepath.Join(ledger, "a.yaml"))
			index := readTestFile(t, filepath.Join(ledger, "index.yaml"))
			request := PointChangeRequest{Operation: "mark-done", Target: "A-000002", Evidence: &VerificationInput{Result: "PASS: real point check"}, Successful: true, Now: claimTestNow}
			lease, err := AcquireWorkspaceWrite(ctx, ledger, "state-test", []string{"governance/a.yaml"})
			if err != nil {
				t.Fatal(err)
			}
			stage, preview, err := lease.StagePointChange(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			preview.Changes[0].Data[0] = '!'
			preview.Verification.Result = "changed transport result"
			if mode == "abort" {
				if err := stage.Abort(); err != nil {
					t.Fatal(err)
				}
				if err := lease.Close(); err != nil {
					t.Fatal(err)
				}
				if readTestFile(t, filepath.Join(ledger, "a.yaml")) != source {
					t.Fatal("abort changed source")
				}
				return
			}
			switch mode {
			case "other input changed":
				file := filepath.Join(ledger, "b.yaml")
				writeDiscoveryFile(t, ledger, "b.yaml", readTestFile(t, file)+"\n# external edit\n")
			case "index changed":
				writeDiscoveryFile(t, ledger, "index.yaml", index+"\n# external counter edit\n")
			case "inventory changed":
				writeDiscoveryFile(t, ledger, "unregistered.yaml", "schema_version: 2\n")
			case "install failure":
				stage.fault = func(event, file string) error {
					if event == "after:install" {
						return errors.New("installed failure")
					}
					return nil
				}
			case "installed validation failure":
				stage.fault = func(event, file string) error {
					if event == "validate:installed" {
						return errors.New("validation failure")
					}
					return nil
				}
			}
			result, err := stage.Publish(ctx, PublishOptions{})
			if mode == "commit" {
				if err != nil || !result.Committed {
					t.Fatal(result, err)
				}
			} else {
				if err == nil || result.Committed {
					t.Fatal("mutation must fail", result, err)
				}
				if !result.RolledBack && !result.RecoveryRequired {
					if err := stage.Abort(); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			if mode != "commit" && readTestFile(t, filepath.Join(ledger, "a.yaml")) != source {
				t.Fatal("failed mutation changed target")
			}
			if mode != "index changed" && readTestFile(t, filepath.Join(ledger, "index.yaml")) != index {
				t.Fatal("counter changed")
			}
		})
	}
}
func TestPointStateReadLeaseScopeAndDependencies(t *testing.T) {
	ledger := pointStateFixture(t)
	ctx := lockTestContext(t)
	request := PointChangeRequest{Operation: "mark-partial", Target: "A-000004", Now: claimTestNow}
	lease, err := AcquireWorkspaceWrite(ctx, ledger, "wrong-write-set", []string{"governance/b.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := lease.StagePointChange(ctx, request); err == nil {
		t.Fatal("wrong write set accepted")
	}
	blocked, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := PreviewWorkspacePointChange(blocked, ledger, request); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	// A hard dependency remains the same ID across completion and reopening.
	before, err := ReadWorkspaceReadiness(ctx, ledger, VersionFilter{}, CompilerStatistics, claimTestNow)
	if err != nil {
		t.Fatal(err)
	}
	ready := func(report ReadinessReport) bool {
		for _, point := range report.Points {
			if point.ID == "A-000003" {
				return point.Ready
			}
		}
		return false
	}
	if ready(before) {
		t.Fatal("unsatisfied dependency ready")
	}
	publishPointState(t, ledger, PointChangeRequest{Operation: "mark-done", Target: "A-000002", Evidence: &VerificationInput{Result: "PASS: current actual result"}, Successful: true, Now: claimTestNow})
	after, err := ReadWorkspaceReadiness(ctx, ledger, VersionFilter{}, CompilerStatistics, claimTestNow)
	if err != nil || !ready(after) {
		t.Fatal(after, err)
	}
	publishPointState(t, ledger, PointChangeRequest{Operation: "reopen", Target: "A-000002", Now: claimTestNow})
	after, err = ReadWorkspaceReadiness(ctx, ledger, VersionFilter{}, CompilerStatistics, claimTestNow)
	if err != nil || ready(after) {
		t.Fatal(after, err)
	}
	// Full validation precedes lookup, even for an unrelated library fragment.
	file := filepath.Join(ledger, "b.yaml")
	data, _ := os.ReadFile(file)
	writeDiscoveryFile(t, ledger, "b.yaml", strings.Replace(string(data), "B-000001", "A-000002", 1))
	if _, err := PreviewWorkspacePointChange(ctx, ledger, request); err == nil {
		t.Fatal("unrelated invalid source hidden")
	}
}
