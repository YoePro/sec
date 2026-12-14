package semantic

import (
	"fmt"

	"sec/internal/sema"
)

// verifyArenaStorageClassification checks the existing storage vocabulary at
// the logical Arena boundary. A nonempty spelling is not evidence of a stable
// Arena origin or resolved reclamation authority. Fixed addresses also satisfy
// nonrelocation; memory space and address stability remain independent facts.
// This validates a represented contract, not provider execution or qualification.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§9–10,18,126;
// rules/memory/storage.md — §§9,13–16.
func verifyArenaStorageClassification(op Operation) error {
	b := op.Backing
	if b.Origin != string(sema.StorageOriginArena) ||
		b.Stability != string(sema.AddressStabilityStable) && b.Stability != string(sema.AddressStabilityFixed) ||
		!validAddressSpace(AddressSpace(b.Space)) {
		return fmt.Errorf("%s requires canonical storage classification: Arena origin, nonrelocating backing and a resolved memory space", op.Kind)
	}
	switch sema.ReclamationAuthority(b.Authority) {
	case sema.ReclamationEnclosingObject, sema.ReclamationStaticDomain, sema.ReclamationThreadDomain,
		sema.ReclamationArena, sema.ReclamationOwningValue, sema.ReclamationExternalOwner,
		sema.ReclamationPlatform, sema.ReclamationNone:
	default:
		return fmt.Errorf("%s requires canonical storage classification: resolved reclamation authority", op.Kind)
	}
	if op.Arena.BackingKind == "none" && b.Authority != string(sema.ReclamationNone) {
		return fmt.Errorf("%s with no backing has no backing reclamation authority", op.Kind)
	}
	return nil
}
