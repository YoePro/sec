package sema

import (
	"sec/internal/lexer"
	"testing"
)

// TestLoopAvailabilityUsesReachableExits distinguishes zero iterations, normal
// exit, continue and break; body return/termination is not a continuation edge.
// Rules: rules/control-flow/flowcontrol_while.md §§19–20,28–29;
// rules/memory/ownership.md §§20–23; destruction.md §§11–12.
func TestLoopAvailabilityUsesReachableExits(t *testing.T) {
	token := lexer.Token{Line: 1, Column: 1}
	moved := map[string]lexer.Token{"value": token}
	reasons := placeAvailabilityStates{"value": unavailableState("discarded")}
	ended := loopEdgeState{moved: moved, availabilityStates: reasons}
	for _, tc := range []struct {
		name                   string
		zero, condition, falls bool
		frame                  loopBreakFrame
		want                   placeAvailability
	}{
		{"possibly zero", true, true, true, loopBreakFrame{}, availabilityConditional},
		{"body returns", true, true, false, loopBreakFrame{}, availabilityAvailable},
		{"always runs and breaks consumed", false, false, false, loopBreakFrame{breaks: []loopEdgeState{ended}}, availabilityUnavailable},
		{"continue can reach false condition", true, true, false, loopBreakFrame{continues: []loopEdgeState{ended}}, availabilityConditional},
		{"continue cannot leave true loop", false, false, false, loopBreakFrame{continues: []loopEdgeState{ended}, breaks: []loopEdgeState{{}}}, availabilityAvailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, states := mergeLoopMoveState(nil, nil, moved, reasons, tc.frame, tc.zero, tc.condition, tc.falls)
			got := availabilityAvailable
			if _, exists := result["value"]; exists {
				got = states["value"].Availability
			}
			if got != tc.want {
				t.Fatalf("availability=%v want %v", got, tc.want)
			}
		})
	}
	_, header := loopBackedgeMoveState(nil, nil, moved, reasons, loopBreakFrame{}, true)
	if header["value"].Availability != availabilityConditional {
		t.Fatal("header lost initial owner", header)
	}
}
