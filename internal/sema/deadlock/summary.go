package deadlock

import (
	"fmt"
	"sort"
)

// ExecutionEffect keeps canonical progress/execution facts, without interpreting
// runtime APIs, source names or foreign contracts. Target is an opaque canonical
// execution/completion/callable identity; Resource may be absent. Unknown detail
// stays localized in Uncertainty. This is not a new source/import contract.
// Rules: rules/analysis/deadlock_analysis.md §§35–39,43,46,49,60.
type ExecutionEffect struct {
	ID, Kind, Target string
	Resource         NodeID
	Uncertainty      []string
}

// SummaryInput contains body-independent normalized resource transfers. Return
// blocks are explicit: a terminal block may instead panic or never return.
// EffectsComplete is an explicit producer fact; false means incomplete effects,
// even when the represented list is empty. No whole-program coverage is issued.
// Rules: rules/analysis/deadlock_analysis.md §§18,38–43,46,59.
type SummaryInput struct {
	Callable        string
	Flow            ResourceFlow
	Resources       []SymbolicResource
	ReturnBlocks    []FlowBlockID
	Execution       []ExecutionEffect
	EffectsComplete bool
	Uncertainty     []string
}

// SummaryDetails exposes detached transfers, acquisitions/releases/waits, entry
// requirements and normal-return state. Keeping the finite event CFG (not source
// AST) preserves path ordering and releases for later alias instantiation.
// Rules: rules/analysis/deadlock_analysis.md §§38–43,59,82.
type SummaryDetails struct {
	Input        SummaryInput
	Flow         ResourceFlowResult
	HeldOnReturn ResourceState
}

// FunctionSummary is issued only after validation; its zero value is unavailable.
// It is reusable without retaining or reparsing the callee source body.
// Rules: rules/analysis/deadlock_analysis.md §§38–43.
type FunctionSummary struct{ input SummaryInput }

// SummarizeFunction validates and freezes canonical symbolic resource transfers
// and execution facts. It derives held/wait/order state with the existing flow
// solver and joins only explicitly designated reachable normal-return blocks.
// Rules: rules/analysis/deadlock_analysis.md §§12–20,38–43,47,82,90.
func SummarizeFunction(input SummaryInput) (FunctionSummary, error) {
	if input.Callable == "" {
		return FunctionSummary{}, fmt.Errorf("summary requires a canonical callable identity")
	}
	p, err := prepareResourceFlow(input.Flow)
	if err != nil {
		return FunctionSummary{}, err
	}
	input.Resources, err = canonicalSummaryOrigins(input.Flow, input.Resources)
	if err != nil {
		return FunctionSummary{}, err
	}
	input.Flow.Blocks = p.blocks
	input.Flow.Resources = append([]NodeID{}, input.Flow.Resources...)
	sort.Slice(input.Flow.Resources, func(i, j int) bool { return input.Flow.Resources[i] < input.Flow.Resources[j] })
	input.Flow.InitialHeld = snapshotResourceState(p.initial).Held
	input.Flow.InitialWaits = snapshotResourceState(p.initial).PossibleWaits
	input.ReturnBlocks = append([]FlowBlockID{}, input.ReturnBlocks...)
	sort.Slice(input.ReturnBlocks, func(i, j int) bool { return input.ReturnBlocks[i] < input.ReturnBlocks[j] })
	for i, id := range input.ReturnBlocks {
		block, ok := p.index[id]
		if !ok || (i > 0 && input.ReturnBlocks[i-1] == id) || len(p.blocks[block].Successors) != 0 {
			return FunctionSummary{}, fmt.Errorf("invalid or duplicate normal-return block %q", id)
		}
	}
	input.Uncertainty, err = canonicalSummaryUncertainty(input.Uncertainty)
	if err != nil {
		return FunctionSummary{}, err
	}
	input.Execution = append([]ExecutionEffect{}, input.Execution...)
	sort.Slice(input.Execution, func(i, j int) bool { return input.Execution[i].ID < input.Execution[j].ID })
	known := map[NodeID]bool{}
	for _, id := range input.Flow.Resources {
		known[id] = true
	}
	for i := range input.Execution {
		e := &input.Execution[i]
		if e.ID == "" || e.Kind == "" || (i > 0 && input.Execution[i-1].ID == e.ID) || (e.Resource != "" && !known[e.Resource]) {
			return FunctionSummary{}, fmt.Errorf("invalid or duplicate execution effect %q", e.ID)
		}
		e.Uncertainty, err = canonicalSummaryUncertainty(e.Uncertainty)
		if err != nil {
			return FunctionSummary{}, err
		}
	}
	return FunctionSummary{input: input}, nil
}

// Details replays the frozen transfers and returns independent snapshots.
// An unreachable return is not confused with an empty reachable return state.
// Rules: rules/analysis/deadlock_analysis.md §§12,19,38,59,82.
func (s FunctionSummary) Details() (SummaryDetails, error) {
	if s.input.Callable == "" {
		return SummaryDetails{}, fmt.Errorf("unavailable function summary")
	}
	// The normalizing constructor also deep-copies every nested input slice.
	copy, err := SummarizeFunction(s.input)
	if err != nil {
		return SummaryDetails{}, err
	}
	flow, err := AnalyzeResourceFlow(copy.input.Flow)
	if err != nil {
		return SummaryDetails{}, err
	}
	return SummaryDetails{Input: copy.input, Flow: flow, HeldOnReturn: summaryReturnState(flow, copy.input.ReturnBlocks)}, nil
}

// summaryReturnState joins only designated reachable normal exits, preserving
// possibly-held resources and distinguishing non-returning paths.
// Rules: rules/analysis/deadlock_analysis.md §§12,19,38,42.
func summaryReturnState(flow ResourceFlowResult, returnBlocks []FlowBlockID) ResourceState {
	returns := map[FlowBlockID]bool{}
	for _, id := range returnBlocks {
		returns[id] = true
	}
	joined := resourceFlowState{}
	for _, block := range flow.Blocks {
		if !returns[block.Block] || !block.Exit.Reachable {
			continue
		}
		state := resourceFlowState{reachable: true, held: map[NodeID]HeldCertainty{}, waits: map[NodeID]bool{}}
		for _, held := range block.Exit.Held {
			state.held[held.Resource] = held.Certainty
		}
		for _, wait := range block.Exit.PossibleWaits {
			state.waits[wait] = true
		}
		joined = joinResourceState(joined, state)
	}
	return snapshotResourceState(joined)
}

// canonicalSummaryUncertainty normalizes localized causes without treating an
// empty list as proof of complete information.
// Rules: rules/analysis/deadlock_analysis.md §§38,46(6),60,82.
func canonicalSummaryUncertainty(in []string) ([]string, error) {
	out := append([]string{}, in...)
	sort.Strings(out)
	unique := out[:0]
	for _, value := range out {
		if value == "" {
			return nil, fmt.Errorf("empty summary uncertainty cause")
		}
		if len(unique) == 0 || unique[len(unique)-1] != value {
			unique = append(unique, value)
		}
	}
	return unique, nil
}
