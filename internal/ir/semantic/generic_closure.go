package semantic

import "fmt"

// VerifyGenericClosure checks executable generic closure using the canonical
// type, signature, value, selected-operation, storage and cleanup validators.
// No inference, conformance or overload choice is reconstructed here. Concrete
// aggregates must also have resolved copy classification, and callable scalar
// and pack specialization metadata must agree with their concrete signatures.
// Retained templates are not executable module entries. Physical layout, ABI
// realization and machine symbols remain separate lowering obligations.
// Rules: rules/compiler/monomorphization.md — §§13.1–13.6;
// rules/compiler/generics_lowering.md — §§4–5,7–8.
func VerifyGenericClosure(module *Module) error {
	// Preserve established schema and ordinary IR diagnostic precedence. Both
	// phases still run before any representation-dependent lowering.
	if err := verifyModule(module); err != nil {
		return err
	}
	for _, definition := range module.Structs {
		if definition.CopyClassification == "conditional" {
			return fmt.Errorf("generic closure: struct %s has unresolved copy classification", definition.Name)
		}
	}
	for _, definition := range module.Unions {
		if definition.CopyClassification == "conditional" {
			return fmt.Errorf("generic closure: union %s has unresolved copy classification", definition.Name)
		}
	}
	for _, fn := range module.Functions {
		if err := verifySpecializationOrigin(fn); err != nil {
			return err
		}
		if err := verifySpecializationFacts(module, fn); err != nil {
			return err
		}
		if err := verifyTypePackFacts(module, fn); err != nil {
			return err
		}
	}
	return nil
}
