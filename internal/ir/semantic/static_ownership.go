package semantic

import "fmt"

// verifyStaticOwnership rejects ordinary extraction of a static owner or owned
// projection. References and copied values form independent roots; a cause string
// or conditional cleanup flag does not grant static lifecycle authority. Static
// replacement is a separate operation and remains legal.
// Rules: rules/compiler/semantic_ir.md § 28(7); rules/declarations/static.md § 5A;
// rules/corrections/applied/MD-130-static-storage-ownership-correction-2026-11-30-20261130.md §§ 2, 4, 6(4).
func verifyStaticOwnership(fn *Function, definitions map[ValueID]Operation) error {
	if fn.StaticTeardown {
		return verifyStaticTeardown(fn, definitions)
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind != OpOwnMoveFromPlace && op.Kind != OpOwnDestroyPlace {
				continue
			}
			if len(op.Operands) == 0 {
				continue
			} // The local operation verifier checks arity.
			place := op.Operands[0]
			for {
				definition, found := definitions[place]
				if !found {
					break
				}
				switch definition.Kind {
				case OpPlaceStaticRoot:
					return fmt.Errorf("%s cannot extract or discard an owned value from static storage @%d", op.Kind, definition.Static)
				case OpPlaceField, OpPlaceUnionPayload, OpPlaceArrayElement:
					place = definition.Operands[0]
				default:
					// A dereference grants no move authority, but it is not itself proof
					// that the holder's storage owns the referent (MD-130 § 2(3)).
					goto nextOperation
				}
			}
		nextOperation:
		}
	}
	return nil
}
