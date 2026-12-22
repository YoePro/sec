package secmlir

import (
	"fmt"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
)

// verifyExecutableLayout applies the P24-33 layout gate at the emission
// boundary under the emission plan's layout key; owned descriptors join it at
// the schema that carries resolved layouts (P24-48).
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 33.
func verifyExecutableLayout(module *semantic.Module, plan layout.ResolvedScalarPlan, schema uint32) error {
	key, err := layout.LayoutKeyOf(plan, plan.Alignments)
	if err != nil {
		return fmt.Errorf("layout key of the emission plan: %w", err)
	}
	// Before the layout schema neither a layout record nor a call ABI record is
	// emitted, so a module that has only the plan's identity depends on no plan.
	if schema < layoutSchema && len(module.Layouts) == 0 {
		return nil
	}
	if err := semantic.VerifyExecutableLayout(module, key, schema >= layoutSchema); err != nil {
		if unresolved, ok := err.(*semantic.UnresolvedLayoutError); ok {
			return &UnsupportedLoweringError{Feature: "layout-sensitive emission without a complete layout: " + unresolved.Error()}
		}
		return err
	}
	return nil
}
