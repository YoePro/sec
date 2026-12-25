package testsupport

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// TestFaultInjectionDomains verifies occurrence selection, single-shot failure,
// independent fresh runs, detached evidence and all supported adapter domains.
// Rules: rules/compiler/compiler_testing.md §§26,53–54.
func TestFaultInjectionDomains(t *testing.T) {
	for _, domain := range []string{"allocation", "process", "ipc", "io", "resource", "mapping", "peer", "other"} {
		t.Run(domain, func(t *testing.T) {
			t.Parallel()
			point := FaultPoint{domain, "acquire"}
			other := FaultPoint{domain, "other-operation"}
			plan := FaultPlan{point, 2}
			visits := 0
			var controllers []*FaultInjector
			observe := func(ctx context.Context, injector *FaultInjector) (CompilerObservation, error) {
				controllers = append(controllers, injector)
				failures := 0
				for index, hook := range []FaultPoint{point, other, point, point} {
					if err := injector.Check(hook); err != nil {
						var fault *InjectedFault
						if index != 2 || !errors.As(err, &fault) || fault.Plan != plan || err.Error() == "" {
							return CompilerObservation{}, errors.New("wrong injected error")
						}
						failures++
					}
				}
				visits++
				outcome := "success"
				if failures == 1 {
					outcome = "rolled-back"
				} else if failures > 1 {
					outcome = "multiple-failures"
				}
				return CompilerObservation{Completed: true, Facts: []CompilerFact{{"value", outcome}}}, nil
			}
			evidence, err := RunFaultInjection(context.Background(), plan, faultWant("success"), faultWant("rolled-back"), observe)
			if err != nil || visits != 2 || evidence.Plan != plan || len(evidence.ControlTrace) != 4 || !reflect.DeepEqual(evidence.ControlTrace, evidence.FaultTrace) {
				t.Fatalf("evidence=%+v visits=%d err=%v", evidence, visits, err)
			}
			if err := controllers[0].Check(point); err == nil {
				t.Fatal("finished controller can be reused")
			}
			evidence.ControlTrace[0].Site = "changed"
			if controllers[0].trace[0] != point {
				t.Fatal("evidence aliases the controller")
			}
		})
	}
}

// TestFaultInjectionSelfTests deliberately breaks observers and oracles. No
// missed hook, ignored infrastructure error or fabricated semantic success can
// silently become successful fault evidence.
// Rules: rules/compiler/compiler_testing.md §§26(4–5),53–54.
func TestFaultInjectionSelfTests(t *testing.T) {
	for mode, reason := range map[string]string{
		"missed-control": "not reached", "missed-fault": "did not fire", "drift": "diverged",
		"invalid-hook": "invalid fault point", "trace-limit": "trace limit", "incomplete": "incomplete",
		"observer-error": "observer failed", "panic": "observer panicked", "cancel": "context canceled",
		"bad-control": "required fact", "bad-fault": "required fact", "mutated-oracle": "required fact",
	} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			point := FaultPoint{"allocation", "new-buffer"}
			control, fault := faultWant("success"), faultWant("rolled-back")
			calls := 0
			_, err := RunFaultInjection(ctx, FaultPlan{point, 1}, control, fault,
				func(ctx context.Context, injector *FaultInjector) (CompilerObservation, error) {
					calls++
					outcome := "success"
					if mode == "missed-control" || mode == "missed-fault" && calls == 2 {
						result := "success"
						if calls == 2 {
							result = "rolled-back"
						}
						return CompilerObservation{Completed: true, Facts: []CompilerFact{{"value", result}}}, nil
					}
					if mode == "observer-error" {
						return CompilerObservation{}, errors.New("observer failed")
					}
					if mode == "panic" {
						panic("observer failed")
					}
					if mode == "cancel" {
						cancel()
					}
					if mode == "invalid-hook" {
						_ = injector.Check(FaultPoint{"typo", "new-buffer"})
					}
					if mode == "trace-limit" {
						for range 4097 {
							_ = injector.Check(point)
						}
					}
					if mode == "drift" && calls == 2 {
						_ = injector.Check(FaultPoint{"io", "unrelated"})
					}
					if injector.Check(point) != nil {
						outcome = "rolled-back"
					}
					if mode == "bad-control" || mode == "bad-fault" && calls == 2 {
						outcome = "wrong"
					}
					if mode == "mutated-oracle" && calls == 2 {
						fault.Required[0].Value = "wrong"
						outcome = "wrong"
					}
					return CompilerObservation{Completed: mode != "incomplete", Facts: []CompilerFact{{"value", outcome}}}, nil
				})
			if err == nil || calls == 0 || !strings.Contains(err.Error(), reason) {
				t.Fatalf("broken observation not exercised/rejected: calls=%d err=%v", calls, err)
			}
		})
	}
}

// TestFaultInjectionMetadata rejects malformed requests before observation.
// Rules: rules/compiler/compiler_testing.md §§26(4–5),53(3–4).
func TestFaultInjectionMetadata(t *testing.T) {
	point := FaultPoint{"io", "write"}
	for _, plan := range []FaultPlan{{}, {point, 0}, {point, -1}, {point, 4097}, {FaultPoint{"unknown", "write"}, 1}, {FaultPoint{"io", ""}, 1}, {FaultPoint{"io", "\xff"}, 1}} {
		_, err := RunFaultInjection(context.Background(), plan, faultWant("success"), faultWant("rolled-back"), func(context.Context, *FaultInjector) (CompilerObservation, error) {
			t.Fatal("malformed request reached observer")
			return CompilerObservation{}, nil
		})
		if err == nil {
			t.Fatal("invalid plan accepted", plan)
		}
	}
	for _, want := range []FactExpectation[CompilerFact]{{}, {Mode: "unknown", Required: []CompilerFact{{"value", "success"}}}, {Mode: FactsContain}, {Mode: FactsExactly, Required: []CompilerFact{{"value", "success"}}, Forbidden: []CompilerFact{{"value", "success"}}}} {
		_, err := RunFaultInjection(context.Background(), FaultPlan{point, 1}, want, faultWant("rolled-back"), func(context.Context, *FaultInjector) (CompilerObservation, error) {
			t.Fatal("invalid oracle reached observer")
			return CompilerObservation{}, nil
		})
		if err == nil {
			t.Fatal("invalid oracle accepted")
		}
	}
}

// faultWant supplies independent explicit outcomes for injector self-tests.
// Rules: rules/compiler/compiler_testing.md §§26(4–5),54.
func faultWant(outcome string) FactExpectation[CompilerFact] {
	return FactExpectation[CompilerFact]{Mode: FactsExactly, Required: []CompilerFact{{"value", outcome}}}
}
