package semantic

import "fmt"

// VerifyOwnershipPolicy checks a module whose plan forbids ownership
// bookkeeping: no operation may ask the running program whether a Place still
// holds its value. Sema has rejected such source, so a finding is a compiler
// fault, never a reason to keep the state. The lowering checks conditional
// destruction, where it can tell a flag that control flow decides from one that
// must stay.
// Rules: rules/memory/destruction.md — § 11.2(3)–(5); rules/platform/target_profiles.md — § 41C(3).
func VerifyOwnershipPolicy(module *Module) error {
	for _, fn := range module.Functions {
		if err := verifyOwnershipPolicyBlocks(module, fn.ID, fn.Blocks); err != nil {
			return err
		}
	}
	return nil
}

// verifyOwnershipPolicyBlocks checks blocks and the deferred bodies in them.
// Rules: rules/memory/destruction.md — § 11.2(5).
func verifyOwnershipPolicyBlocks(module *Module, function FunctionID, blocks []*Block) error {
	for _, block := range blocks {
		for _, op := range block.Operations {
			if op.Kind == OpOwnIsAvailable {
				return fmt.Errorf("%s in %s at line %d needs ownership state at run time, which %s forbids", op.Kind, function, op.Location.Line, module.Ownership.Provenance)
			}
			if op.Region != nil {
				if err := verifyOwnershipPolicyBlocks(module, function, op.Region.Blocks); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
