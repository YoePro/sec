package secmlir

import (
	"fmt"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
)

// verifyExecutableLayout applies the P24-33 layout gate at the emission
// boundary under the emission plan's layout key.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 33.
func verifyExecutableLayout(module *semantic.Module, plan layout.ResolvedScalarPlan) error {
	key, err := layout.LayoutKeyOf(plan, plan.Alignments)
	if err != nil {
		return fmt.Errorf("layout key of the emission plan: %w", err)
	}
	if err := semantic.VerifyExecutableLayout(module, key); err != nil {
		if unresolved, ok := err.(*semantic.UnresolvedLayoutError); ok {
			return &UnsupportedLoweringError{Feature: "layout-sensitive emission without a complete layout: " + unresolved.Error()}
		}
		return err
	}
	return nil
}
