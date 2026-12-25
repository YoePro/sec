package testsupport

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// FaultPoint names a test adapter's operation, never a Sec source API. Names
// must distinguish independently ordered operations; concurrent adapters must
// establish their own deterministic order before calling Check.
// Rules: rules/compiler/compiler_testing.md §26(1–3).
type FaultPoint struct {
	Domain string
	Site   string
}

type FaultPlan struct {
	Point      FaultPoint
	Occurrence int // One-based occurrence at this domain/site, not a global count.
}

type InjectedFault struct{ Plan FaultPlan }

// Error identifies the forced infrastructure operation without a source span.
// Rules: rules/compiler/compiler_testing.md §26(2–3).
func (e *InjectedFault) Error() string {
	return fmt.Sprintf("injected %s failure at %s occurrence %d", e.Plan.Point.Domain, e.Plan.Point.Site, e.Plan.Occurrence)
}

// FaultEvidence retains detached actual observations and hook traces for a
// successful control/injected pair. It is not whole-feature conformance.
// Rules: rules/compiler/compiler_testing.md §§26(4–5),53–54.
type FaultEvidence struct {
	Plan                     FaultPlan
	Control, Injected        []CompilerFact
	ControlTrace, FaultTrace []FaultPoint
}

// FaultInjector is scoped to one observation. Every hook visit is recorded;
// invalid hooks, exhausted bounds and control-prefix drift remain errors even
// if the adapter ignores the returned error. It injects exactly once.
// Rules: rules/compiler/compiler_testing.md §§26,53–54.
type FaultInjector struct {
	mu      sync.Mutex
	ctx     context.Context
	plan    FaultPlan
	prefix  []FaultPoint
	target  int
	trace   []FaultPoint
	fired   bool
	closed  bool
	invalid error
}

// Check forces the selected operation to fail only after its control trace has
// been reproduced. Adapters translate InjectedFault into their real operation's
// failure result; semantic rollback/cleanup expectations are independently
// supplied by the owning test, never inferred from the injection.
// Rules: rules/compiler/compiler_testing.md §26(2–5), §§53–54.
func (i *FaultInjector) Check(point FaultPoint) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return fmt.Errorf("fault observation already closed")
	}
	if i.invalid != nil {
		return i.invalid
	}
	switch {
	case i.ctx.Err() != nil:
		i.invalid = i.ctx.Err()
	case !validFaultPoint(point):
		i.invalid = fmt.Errorf("invalid fault point")
	case len(i.trace) >= 4096:
		i.invalid = fmt.Errorf("fault hook trace limit exceeded")
	}
	if i.invalid != nil {
		return i.invalid
	}
	index := len(i.trace)
	i.trace = append(i.trace, point)
	if i.prefix != nil && !i.fired {
		if index >= len(i.prefix) || point != i.prefix[index] {
			i.invalid = fmt.Errorf("fault control trace diverged at hook %d", index+1)
			return i.invalid
		}
		if index == i.target {
			i.fired = true
			return &InjectedFault{Plan: i.plan}
		}
	}
	return nil
}

// RunFaultInjection runs a fresh control and an injected observation with
// independent structured oracles. An unreachable injection, ignored observer
// error, panic, cancellation, incomplete observation or wrong oracle cannot
// count as passing evidence. Observers receive no expected facts, must reset
// state between calls, honor ctx and join any workers before returning.
// Rules: rules/compiler/compiler_testing.md §§26(4–5),53–54.
func RunFaultInjection(ctx context.Context, plan FaultPlan,
	control, injected FactExpectation[CompilerFact],
	observe func(context.Context, *FaultInjector) (CompilerObservation, error),
) (FaultEvidence, error) {
	var evidence FaultEvidence
	if ctx == nil || observe == nil || !validFaultPoint(plan.Point) || plan.Occurrence < 1 || plan.Occurrence > 4096 {
		return evidence, fmt.Errorf("invalid fault-injection request")
	}
	control.Required, control.Forbidden = slices.Clone(control.Required), slices.Clone(control.Forbidden)
	injected.Required, injected.Forbidden = slices.Clone(injected.Required), slices.Clone(injected.Forbidden)
	for _, want := range []FactExpectation[CompilerFact]{control, injected} {
		if len(want.Required) == 0 || len(want.Required)+len(want.Forbidden) > 1024 {
			return evidence, fmt.Errorf("fault injection needs nonvacuous bounded oracles")
		}
		for _, fact := range append(slices.Clone(want.Required), want.Forbidden...) {
			if !validCompilerFact(fact) {
				return evidence, fmt.Errorf("invalid fault oracle fact")
			}
		}
		if err := CheckFacts(want.Required, want); err != nil {
			return evidence, fmt.Errorf("invalid fault oracle: %w", err)
		}
	}
	evidence.Plan = plan
	baseline := &FaultInjector{ctx: ctx, plan: plan}
	actual, err := observeFault(ctx, baseline, observe, control)
	evidence.Control = actual
	evidence.ControlTrace = slices.Clone(baseline.trace)
	if err != nil {
		return evidence, fmt.Errorf("fault control: %w", err)
	}
	target, count := -1, 0
	for index, point := range baseline.trace {
		if point == plan.Point {
			count++
			if count == plan.Occurrence {
				target = index
				break
			}
		}
	}
	if target < 0 {
		return evidence, fmt.Errorf("fault point/occurrence not reached by control")
	}
	fault := &FaultInjector{ctx: ctx, plan: plan, prefix: slices.Clone(baseline.trace[:target+1]), target: target}
	actual, err = observeFault(ctx, fault, observe, injected)
	evidence.Injected, evidence.FaultTrace = actual, slices.Clone(fault.trace)
	if err != nil {
		return evidence, fmt.Errorf("fault run: %w", err)
	}
	if !fault.fired {
		return evidence, fmt.Errorf("planned fault did not fire")
	}
	return evidence, nil
}

// observeFault separates observer/injector failures from semantic observations,
// verifies the independent oracle and seals the run before returning evidence.
// Rules: rules/compiler/compiler_testing.md §§26(4–5),53–54.
func observeFault(ctx context.Context, injector *FaultInjector,
	observe func(context.Context, *FaultInjector) (CompilerObservation, error), want FactExpectation[CompilerFact],
) (facts []CompilerFact, err error) {
	defer func() {
		injector.mu.Lock()
		defer injector.mu.Unlock()
		injector.closed = true
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("fault observer panicked: %v", recovered)
		}
		if injector.invalid != nil {
			err = injector.invalid
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	actual, err := observe(ctx, injector)
	if err != nil {
		return nil, err
	}
	if !actual.Completed || len(actual.Facts) > 4096 {
		return nil, fmt.Errorf("incomplete or excessive fault observation")
	}
	for _, fact := range actual.Facts {
		if !validCompilerFact(fact) {
			return nil, fmt.Errorf("invalid observed fault fact")
		}
	}
	facts = slices.Clone(actual.Facts)
	return facts, CheckFacts(facts, want)
}

// validFaultPoint closes infrastructure domains while leaving adapter-owned
// site identities extensible; an unknown domain never silently disables a hook.
// Rules: rules/compiler/compiler_testing.md §§26(2–3),53(3–4).
func validFaultPoint(point FaultPoint) bool {
	if strings.TrimSpace(point.Site) != point.Site || point.Site == "" || len(point.Site) > 128 || !utf8.ValidString(point.Site) || strings.ContainsAny(point.Site, "\n\r\x00") {
		return false
	}
	switch point.Domain {
	case "allocation", "process", "ipc", "io", "resource", "mapping", "peer", "other":
		return true
	}
	return false
}
