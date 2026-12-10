package semantic

import "fmt"

type matchInitializationGuard struct {
	Match MatchID
	Arm   int
}

// verifyFunctionMatchInitialization indexes definitions and guard edges once per
// function, then validates every empty-aware arm without repeated whole-function
// scans. Initialized-only matches do not need this additional index.
// Rules: rules/control-flow/flowcontrol_match.md §§3–4,11,17,34;
// rules/compiler/semantic_ir.md §§23,69–70.
func verifyFunctionMatchInitialization(types *TypeTable, fn *Function, blocks map[BlockID]*Block, values map[ValueID]Value) error {
	needed := false
	for _, match := range fn.Matches {
		needed = needed || match.SubjectStorage != 0
		for _, arm := range match.Arms {
			if match.SubjectStorage == 0 && arm.Initialization != nil {
				return fmt.Errorf("match %d has initialization CFG without a subject Place", match.ID)
			}
		}
	}
	if !needed {
		return nil
	}
	definitions := map[ValueID]Operation{}
	guards := map[matchInitializationGuard][]Operation{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				definitions[result.ID] = op
			}
			if op.MatchStage == "guard" {
				key := matchInitializationGuard{op.MatchID, op.MatchArmIndex}
				guards[key] = append(guards[key], op)
			}
		}
	}
	for _, match := range fn.Matches {
		if err := verifyMatchInitializationCFG(types, fn, match, blocks, values, definitions, guards); err != nil {
			return err
		}
	}
	return nil
}

// verifyMatchInitializationCFG validates the empty-aware source-order chain.
// Each variant view is read from the one subject Place only after a state test;
// empty/catch-all arms carry no pretend value, and guard failure reaches the next
// source arm. verifyEmptyStorageReads separately proves all actual reads safe.
// Rules: rules/control-flow/flowcontrol_match.md §§3–4,11,17,34;
// rules/compiler/semantic_ir.md §§23,69–70.
func verifyMatchInitializationCFG(types *TypeTable, fn *Function, match MatchRecord, blocks map[BlockID]*Block, values map[ValueID]Value, definitions map[ValueID]Operation, guards map[matchInitializationGuard][]Operation) error {
	if match.SubjectStorage == 0 {
		for _, arm := range match.Arms {
			if arm.Initialization != nil {
				return fmt.Errorf("match %d has initialization CFG without a subject Place", match.ID)
			}
		}
		return nil
	}
	var storage Storage
	for _, candidate := range fn.Storages {
		if candidate.ID == match.SubjectStorage {
			storage = candidate
		}
	}
	if match.Subject != 0 || storage.ID == 0 || storage.Type != match.SubjectType || !typeHasKind(types, match.SubjectType, TypeUnion) {
		return fmt.Errorf("match %d has invalid empty-aware subject Place", match.ID)
	}
	for index, arm := range match.Arms {
		expectedNext := func(id BlockID) bool {
			if index+1 < len(match.Arms) {
				return id == match.Arms[index+1].PatternBlock
			}
			block := blocks[id]
			if block == nil || len(block.Operations) == 0 {
				return false
			}
			op := block.Operations[len(block.Operations)-1]
			return op.Kind == OpUnreachable && op.Synthesized && op.Reason == "exhaustive-match-fallthrough" && op.MatchID == match.ID
		}
		if arm.Guarded {
			branches := guards[matchInitializationGuard{match.ID, arm.SourceIndex}]
			if len(branches) != 1 {
				return fmt.Errorf("match %d arm %d requires one guard evaluation", match.ID, arm.SourceIndex)
			}
			op := branches[0]
			if op.Kind != OpCondBranch || len(op.Successors) != 2 || op.Successors[0].Block != arm.BodyBlock || !expectedNext(op.Successors[1].Block) {
				return fmt.Errorf("match %d arm %d guard does not resume source order", match.ID, arm.SourceIndex)
			}
		}

		if arm.PatternKind == "catch-all" {
			if arm.Initialization != nil || arm.Subject != 0 {
				return fmt.Errorf("match %d catch-all must not read an empty-aware subject", match.ID)
			}
			continue
		}
		init := arm.Initialization
		if init == nil || init.TestBlock != arm.PatternBlock {
			return fmt.Errorf("match %d arm %d lacks initialization CFG", match.ID, arm.SourceIndex)
		}
		block := blocks[init.TestBlock]
		if block == nil || len(block.Operations) < 2 {
			return fmt.Errorf("match %d arm %d lacks initialization test", match.ID, arm.SourceIndex)
		}
		test, branch := block.Operations[len(block.Operations)-2], block.Operations[len(block.Operations)-1]
		if test.Kind != OpStorageIsEmpty || test.Storage != match.SubjectStorage || len(test.Results) != 1 || branch.Kind != OpCondBranch || len(branch.Operands) != 1 || branch.Operands[0] != test.Results[0].ID || len(branch.Successors) != 2 {
			return fmt.Errorf("match %d arm %d has invalid initialization split", match.ID, arm.SourceIndex)
		}
		matched := arm.BodyBlock
		if arm.Guarded {
			matched = arm.GuardBlock
		}
		if arm.PatternKind == MatchPatternEmptyState {
			if init.ValueBlock != 0 || arm.Subject != 0 || branch.Successors[0].Block != matched || !expectedNext(branch.Successors[1].Block) {
				return fmt.Errorf("match %d empty arm %d must select only the empty path", match.ID, arm.SourceIndex)
			}
			continue
		}
		if arm.PatternKind != "union-variant" || blocks[init.ValueBlock] == nil || branch.Successors[1].Block != init.ValueBlock || !expectedNext(branch.Successors[0].Block) || values[arm.Subject].Type != match.SubjectType {
			return fmt.Errorf("match %d arm %d has invalid initialized value path", match.ID, arm.SourceIndex)
		}
		read := definitions[arm.Subject]
		fromStorage := read.Kind == OpStorageLoad && read.Storage == match.SubjectStorage
		if read.Kind == OpPlaceRead && read.PlaceReadMode == PlaceReadObserve && len(read.Operands) == 1 {
			root := definitions[read.Operands[0]]
			fromStorage = root.Kind == OpPlaceStorageRoot && root.Storage == match.SubjectStorage
		}
		found := false
		for _, op := range blocks[init.ValueBlock].Operations {
			for _, value := range op.Results {
				if value.ID == arm.Subject {
					found = true
				}
			}
		}
		if !fromStorage || !found {
			return fmt.Errorf("match %d arm %d value does not observe the canonical subject Place", match.ID, arm.SourceIndex)
		}
	}
	return nil
}
