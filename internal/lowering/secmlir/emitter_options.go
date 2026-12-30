package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
)

// EmitOptions selects a high-level schema within the single compilation
// track. Zero retains schema 11 until P16 source production is usable.
// Explicit schema 12 admits represented slice operations, never physical layout.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §87;
// rules/mlir/dialect-versions/sec_mlir_dialect_v12.md — §1.
type EmitOptions struct {
	DialectVersion uint32
	// ExportSymbols gives every defined Sec function the module-independent
	// symbol of its FunctionID, as an imported module's object needs so that
	// other objects' imported declarations resolve to it (linking.md §§ 9,
	// 15, 19). The entry module keeps its local symbols.
	ExportSymbols bool
}

// emissionSchema admits the current emitter and explicit P16 schema only.
// Older schemas remain readable regression inputs, not output downgrade modes.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §87;
// rules/mlir/dialect-versions/sec_mlir_dialect_v12.md — §1.
// rules/mlir/packages/sec-mlir-dialect_package17.md — §86;
// rules/mlir/dialect-versions/sec_mlir_dialect_v17.md — §§1, 13 (explicit
// schema 17; the default stays until P21 acceptance);
// rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — § 1 (explicit
// schema 18 with the P22 named-contract operations; default unchanged);
// rules/mlir/dialect-versions/sec_mlir_dialect_v19.md — § 1 (explicit
// schema 19 for the P23 string family; default unchanged);
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 1 (explicit
// schema 20 with the P24 layout table and #sec.layout refs; default unchanged);
// rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — § 1 (explicit
// schema 21 with the P25 call ABI table; default unchanged);
// rules/mlir/dialect-versions/sec_mlir_dialect_v24.md — § 1 (explicit
// schema 24 with the P29 interface views; default unchanged);
// rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 1 (explicit
// schema 25 with function values; default unchanged).
func emissionSchema(version uint32) (uint32, error) {
	if version == 0 {
		return dialectSchemaVersion, nil
	}
	if version < 11 || version > callABISchema && version != interfaceSchema && version != callableSchema {
		return 0, fmt.Errorf("unsupported Sec MLIR emission schema version %d; supported output schemas are 11 through %d, %d and %d", version, callABISchema, interfaceSchema, callableSchema)
	}
	return version, nil
}

// EmitWithOptions verifies the same Semantic IR and uses the same emitter as
// Emit, with explicit high-level schema selection. Unsupported constructs
// still return no output; schema selection never chooses another backend.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §87;
// rules/mlir/dialect-versions/sec_mlir_dialect_v12.md — §1;
// rules/compiler/compiler_pipeline.md — §§32–34;
// rules/compiler/generics_lowering.md — §§4,7–8.
func EmitWithOptions(module *semantic.Module, plan layout.ResolvedScalarPlan, options EmitOptions) ([]byte, error) {
	schema, err := emissionSchema(options.DialectVersion)
	if err != nil {
		return nil, err
	}
	// Close generic semantics before target-dependent representation checks or
	// output construction; retained templates belong outside executable IR.
	if err := semantic.VerifyGenericClosure(module); err != nil {
		return nil, fmt.Errorf("verify Semantic IR: %w", err)
	}
	if err := rejectUnverifiedVolatilePlans(module); err != nil {
		return nil, err
	}
	if err := rejectUnverifiedHardwarePlans(module); err != nil {
		return nil, err
	}
	// MD-095: an atomic operation with an open capability obligation never
	// reaches emission; a fully supported one still stops at the missing
	// atomic lowering as an implementation limitation (atomics.md § 47(10)).
	if err := semantic.VerifyAtomicEmissionEvidence(module); err != nil {
		obligation, _ := err.(*semantic.AtomicObligation)
		return nil, &AtomicCapabilityEvidenceError{Detail: err.Error(), Obligation: obligation}
	}
	if err := semantic.VerifyRegisterEmissionEvidence(module); err != nil {
		return nil, &UnsupportedLoweringError{Feature: "register field-write SSA proof transport: " + err.Error()}
	}
	if err := plan.Validate(); err != nil {
		return nil, fmt.Errorf("validate scalar plan: %w", err)
	}
	if module.BoundedMemory.WithDefault() != plan.BoundedMemory.WithDefault() {
		return nil, fmt.Errorf("Semantic IR bounded-memory facts do not match the selected plan")
	}
	if module.Ownership.WithDefault() != plan.Ownership.WithDefault() {
		return nil, fmt.Errorf("Semantic IR ownership-bookkeeping facts do not match the selected plan")
	}
	if plan.Ownership.Policy == layout.OwnershipBookkeepingForbidden {
		if err := semantic.VerifyOwnershipPolicy(module); err != nil {
			return nil, fmt.Errorf("verify ownership bookkeeping policy: %w", err)
		}
	}
	// MD-152 §3(2): executable emission requires a valid proof. The
	// closed zero-demand case uses Sema's existing allocation facts.
	if plan.BoundedMemory.Policy == layout.BoundedMemoryStrict {
		if err := semantic.VerifyZeroAllocationDemand(module); err != nil {
			return nil, &UnsupportedLoweringError{Feature: "strict bounded-memory capacity verification (MD-152): " + err.Error(), SchemaVersion: schema}
		}
	}
	if module.Version != semantic.Version {
		return nil, fmt.Errorf("Semantic IR version %d is not supported", module.Version)
	}
	if err := verifyExecutableLayout(module, plan, schema); err != nil {
		return nil, err
	}
	e := &emitter{
		schemaVersion: schema, module: module, types: map[semantic.TypeID]string{},
		visiting: map[semantic.TypeID]bool{}, functions: map[semantic.FunctionID]string{}, plan: plan,
		exportSymbols: options.ExportSymbols,
	}
	if err := e.validatePackage14ArrayBoundaries(); err != nil {
		return nil, err
	}
	if schema < 13 {
		if err := validateArrayOwnershipSchema(module); err != nil {
			return nil, err
		}
	}
	if err := e.validateSliceBoundaries(); err != nil {
		return nil, err
	}
	e.functions, err = resolvedFunctionSymbols(module, options.ExportSymbols)
	if err != nil {
		return nil, err
	}
	if err := e.emitModule(); err != nil {
		return nil, err
	}
	return []byte(e.out.String()), nil
}

// rejectUnverifiedHardwarePlans fails emission for any register.hw.* use:
// its physical plan is not verified yet, and MD-077 § 11(4) forbids emitting
// a plausible but incomplete hardware operation.
func rejectUnverifiedHardwarePlans(module *semantic.Module) error {
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				if strings.HasPrefix(string(op.Kind), "register.hw.") {
					return &UnsupportedLoweringError{Feature: string(op.Kind) + " needs a verified MD-111 operation plan, which Semantic IR does not carry yet", Function: function.ID}
				}
			}
		}
	}
	return nil
}
