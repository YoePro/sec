package deadlock

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

type concreteResourceState struct{ held, waiting uint8 }
type concreteResourceLocation struct {
	block int
	state concreteResourceState
}

// concreteResourceOracle enumerates finite concrete sets independently of the
// implementation's may/must lattice or worklist joins. Three resources give at
// most64 held/wait combinations per CFG block, including loops and uncertain
// release alternatives. It is a test oracle, never production path expansion.
func concreteResourceOracle(flow ResourceFlow) map[FlowEventID][]concreteResourceState {
	index := map[FlowBlockID]int{}
	resource := map[NodeID]uint{}
	for i, b := range flow.Blocks {
		index[b.ID] = i
	}
	for i, id := range flow.Resources {
		resource[id] = uint(i)
	}
	seeds := []concreteResourceState{{}}
	for _, initial := range flow.InitialHeld {
		bit := uint8(1 << resource[initial.Resource])
		count := len(seeds)
		for i := 0; i < count; i++ {
			if initial.Certainty == PossiblyHeld {
				seeds = append(seeds, seeds[i])
				seeds[len(seeds)-1].held |= bit
			} else {
				seeds[i].held |= bit
			}
		}
	}
	queue := []concreteResourceLocation{}
	for _, seed := range seeds {
		queue = append(queue, concreteResourceLocation{index[flow.Entry], seed})
	}
	seen := map[concreteResourceLocation]bool{}
	at := map[FlowEventID][]concreteResourceState{}
	for head := 0; head < len(queue); head++ {
		item := queue[head]
		if seen[item] {
			continue
		}
		seen[item] = true
		states := []concreteResourceState{item.state}
		for _, event := range flow.Blocks[item.block].Events {
			at[event.ID] = append(at[event.ID], states...)
			next := []concreteResourceState{}
			bit := uint8(1 << resource[event.Resource])
			for _, state := range states {
				switch event.Kind {
				case AcquireWait:
					state.waiting |= bit
				case AcquireSucceeded:
					state.waiting &^= bit
					state.held |= bit
				case AcquireFailed:
					state.waiting &^= bit
				case HoldEnded:
					state.held &^= bit
				case HoldMayEnd:
					next = append(next, state)
					state.held &^= bit
				}
				next = append(next, state)
			}
			states = next
		}
		for _, successor := range flow.Blocks[item.block].Successors {
			for _, state := range states {
				queue = append(queue, concreteResourceLocation{index[successor], state})
			}
		}
	}
	return at
}

func TestResourceFlowConcreteReachabilityOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(64191))
	for iteration := 0; iteration < 160; iteration++ {
		flow := ResourceFlow{Scope: fmt.Sprintf("oracle-%d", iteration), Resources: []NodeID{"A", "B", "C"}, Entry: "b0"}
		for _, id := range flow.Resources {
			if value := rng.Intn(3); value != 0 {
				flow.InitialHeld = append(flow.InitialHeld, HeldResource{id, HeldCertainty(value)})
			}
		}
		for i := 0; i < 6; i++ {
			block := ResourceBlock{ID: FlowBlockID(fmt.Sprintf("b%d", i))}
			for j := 0; j < rng.Intn(4); j++ {
				block.Events = append(block.Events, ResourceEvent{ID: FlowEventID(fmt.Sprintf("e%d-%d", i, j)), Kind: ResourceEventKind(1 + rng.Intn(5)), Resource: flow.Resources[rng.Intn(3)]})
			}
			for j := 0; j < 6; j++ {
				if rng.Intn(5) == 0 {
					block.Successors = append(block.Successors, FlowBlockID(fmt.Sprintf("b%d", j)))
				}
			}
			flow.Blocks = append(flow.Blocks, block)
		}
		expected := concreteResourceOracle(flow)
		actual := resourceTestRun(t, flow)
		type orderKey struct {
			at       FlowEventID
			from, to NodeID
		}
		orders := map[orderKey]HeldCertainty{}
		for _, block := range flow.Blocks {
			for _, event := range block.Events {
				if event.Kind != AcquireSucceeded {
					continue
				}
				states := expected[event.ID]
				for i, resource := range flow.Resources {
					held := 0
					for _, state := range states {
						if state.held&(1<<i) != 0 {
							held++
						}
					}
					if held == 0 {
						continue
					}
					certainty := PossiblyHeld
					if held == len(states) {
						certainty = DefinitelyHeld
					}
					orders[orderKey{event.ID, resource, event.Resource}] = certainty
				}
			}
		}
		if len(orders) != len(actual.Orders) {
			t.Fatal("acquisition relation count differs", iteration, len(orders), len(actual.Orders))
		}
		for _, order := range actual.Orders {
			key := orderKey{order.At, order.From, order.To}
			if orders[key] != order.PredecessorHeld {
				t.Fatal("acquisition relation differs", iteration, order)
			}
			delete(orders, key)
		}
		if len(orders) != 0 {
			t.Fatal("missing acquisition relationships", iteration)
		}

		for _, block := range actual.Blocks {
			for _, point := range block.Points {
				states := expected[point.Event]
				if point.Before.Reachable != (len(states) > 0) {
					t.Fatal("reachability differs", iteration, point.Event)
				}
				waits := []NodeID{}
				for i, resource := range flow.Resources {
					held, waiting := 0, 0
					for _, state := range states {
						if state.held&(1<<i) != 0 {
							held++
						}
						if state.waiting&(1<<i) != 0 {
							waiting++
						}
					}
					certainty := NotHeld
					if held > 0 {
						certainty = PossiblyHeld
						if held == len(states) {
							certainty = DefinitelyHeld
						}
					}
					if got := resourceTestHeld(point.Before, resource); got != certainty {
						t.Fatal("concrete oracle differs", iteration, point.Event, resource, got, certainty)
					}
					if waiting > 0 {
						waits = append(waits, resource)
					}
				}
				if !reflect.DeepEqual(point.Before.PossibleWaits, waits) {
					t.Fatal("waiting union differs", iteration, point.Event)
				}
			}
		}
	}
}
