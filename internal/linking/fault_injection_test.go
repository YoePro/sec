package linking_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sec/internal/linking"
	"sec/internal/testsupport"
)

// TestLinkPublicationFaultInjection runs the real linker driver with an actual
// subprocess test double. A selected process-start failure or partial-output
// refusal must preserve prior output and clean staging; the control must really
// publish new bytes. The injector cannot approve a deliberately broken oracle.
// Rules: rules/compiler/compiler_testing.md §§26,53–54;
// rules/compiler/linking.md §§50–51,64.
func TestLinkPublicationFaultInjection(t *testing.T) {
	for _, domain := range []string{"process", "io"} {
		t.Run(domain, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			point := testsupport.FaultPoint{Domain: domain, Site: "link-driver"}
			want := func(outcome, publication string) testsupport.FactExpectation[testsupport.CompilerFact] {
				return testsupport.FactExpectation[testsupport.CompilerFact]{Mode: testsupport.FactsExactly, Required: []testsupport.CompilerFact{{Kind: "value", Value: "outcome=" + outcome}, {Kind: "value", Value: "publication=" + publication}, {Kind: "invariant", Value: "staging=clean"}}}
			}
			observe := func(ctx context.Context, injector *testsupport.FaultInjector) (testsupport.CompilerObservation, error) {
				root := t.TempDir()
				output := filepath.Join(root, "program")
				if err := os.WriteFile(output, []byte("previous artifact"), 0600); err != nil {
					return testsupport.CompilerObservation{}, err
				}
				tool, mode := os.Args[0], "success"
				if err := injector.Check(point); err != nil {
					var injected *testsupport.InjectedFault
					if !errors.As(err, &injected) {
						return testsupport.CompilerObservation{}, err
					}
					if domain == "process" {
						tool = filepath.Join(root, "missing-driver")
					} else {
						mode = "failure" // Writes a partial candidate, then refuses it.
					}
				}
				err := linking.RunDriver(ctx, linking.DriverRequest{Tool: tool, Output: output, Target: "fixture", Arguments: []string{"-test.run=^TestLinkDriverProcess$", "--", mode}})
				outcome := "success"
				if err != nil {
					var failure *linking.Failure
					if !errors.As(err, &failure) {
						return testsupport.CompilerObservation{}, err
					}
					outcome = string(failure.Class)
				}
				data, err := os.ReadFile(output)
				if err != nil {
					return testsupport.CompilerObservation{}, err
				}
				entries, err := filepath.Glob(filepath.Join(root, ".sec-link-*"))
				if err != nil {
					return testsupport.CompilerObservation{}, err
				}
				staging := "clean"
				if len(entries) != 0 {
					staging = "leaked"
				}
				return testsupport.CompilerObservation{Completed: true, Facts: []testsupport.CompilerFact{{Kind: "value", Value: "outcome=" + outcome}, {Kind: "value", Value: "publication=" + string(data)}, {Kind: "invariant", Value: "staging=" + staging}}}, nil
			}
			failure := linking.LinkResolutionFailure
			if domain == "process" {
				failure = linking.ToolchainInvocationFailure
			}
			if _, err := testsupport.RunFaultInjection(ctx, testsupport.FaultPlan{Point: point, Occurrence: 1}, want("success", "linked fixture"), want(string(failure), "previous artifact"), observe); err != nil {
				t.Fatal(err)
			}
			if _, err := testsupport.RunFaultInjection(ctx, testsupport.FaultPlan{Point: point, Occurrence: 1}, want("success", "linked fixture"), want(string(failure), "partial artifact"), observe); err == nil {
				t.Fatal("wrong rollback oracle certified")
			}
		})
	}
}
