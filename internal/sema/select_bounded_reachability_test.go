package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestSelectBoundedDurationReachability uses canonical interval conversion
// facts without assuming a runtime quantity's value. It preserves zero-inclusive
// and mixed-sign domains, and does not turn an exact-zero bound into erasure.
// Rules: rules/concurrency/select.md — §§30–34;
// rules/types/temporal.md — §5; rules/types/types.md — Range bounds.
func TestSelectBoundedDurationReachability(t *testing.T) {
	for _, tc := range []struct {
		name, declarations, params string
		count                      int
		message                    string
	}{
		{name: "positive", declarations: "type Delay int8 range 1..10 default 1\n", params: "count: Delay<selecttick>", count: 1, message: "timeout branch is unreachable"},
		{name: "zero", declarations: "type Zero int8 range 0..0\n", params: "count: Zero<selecttick>", count: 1, message: "default branch is unreachable"},
		{name: "unsigned_including_zero", params: "count: uint8<selecttick>"},
		{name: "mixed_sign", params: "count: int8<selecttick>"},
		{name: "nonpositive", declarations: "type Nonpositive int8 range -10..0\n", params: "count: Nonpositive<selecttick>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\n" + tc.declarations + "fn Probe(" + tc.params + ") void {\nselect { after duration(count) => {}\n default => {} }\n}"
			a, statements, errors := analyzeSelectPlans(t, source)
			if len(errors) != tc.count {
				t.Fatalf("want %d errors, got %+v", tc.count, errors)
			}
			conversion, ok := a.DurationConversionPlanOf(statements[0].Branches[0].Value)
			if !ok || conversion.Proof != DurationConversionBoundedDomain {
				t.Fatalf("fixture did not exercise a bounded conversion: %+v", conversion)
			}
			for _, err := range errors {
				if err.ID != diagnostics.UnreachableArm || !strings.Contains(err.Message, tc.message) || err.Help == "" || err.PreviousLine == 0 {
					t.Fatalf("wrong reachability diagnostic: %+v", err)
				}
			}
			plan, planned := a.ResolvedSelectOf(statements[0])
			if planned != (tc.count == 0) {
				t.Fatalf("wrong plan publication: %v %+v", planned, plan)
			}
			if planned && plan.Candidates[0].ZeroDuration {
				t.Fatal("bounded runtime evaluation became a pure constant")
			}
		})
	}
}

// TestSelectBoundedZeroDoesNotErasePreparation separates readiness from
// constant/pure operands. Even a statically zero result may have runtime
// evaluation; ordinary waiting calls in its preparation remain blocking.
// Rules: rules/concurrency/select.md — §§7,31,35,42;
// rules/concurrency/blocking.md — §3; rules/foundations/attributes.md — @noBlock.
func TestSelectBoundedZeroDoesNotErasePreparation(t *testing.T) {
	for _, blocking := range []bool{false, true} {
		params, operand, declarations := "count: Zero<selecttick>", "duration(count)", ""
		if blocking {
			params = "observer: ProcessObserver"
			operand = "duration(Count(observer))"
			declarations = "fn Count(observer: ProcessObserver) Zero<selecttick> { discard observer.Wait()\n return 0<selecttick> }\n"
		}
		source := "module main\ntype Zero int8 range 0..0\n" + declarations + "@noBlock\nfn Probe(" + params + ") void { select { after " + operand + " => {} } }"
		a, statements, errors := analyzeSelectPlans(t, source)
		if blocking {
			if len(errors) != 1 || errors[0].ID != "S1116" || !strings.Contains(errors[0].Message, "ProcessObserver.Wait") {
				t.Fatalf("lost ordinary preparation blocking: %+v", errors)
			}
			continue
		}
		assertSemaErrors(t, errors, nil)
		plan, ok := a.ResolvedSelectOf(statements[0])
		if !ok || plan.MayWait || plan.Candidates[0].ZeroDuration {
			t.Fatalf("readiness became erasure or waiting: %+v", plan)
		}
	}
}
