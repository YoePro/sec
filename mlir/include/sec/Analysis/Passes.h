#ifndef SEC_ANALYSIS_PASSES_H
#define SEC_ANALYSIS_PASSES_H

#include "mlir/Pass/Pass.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"

namespace sec {

#define GEN_PASS_DECL
#include "sec/Analysis/Passes.h.inc"

std::unique_ptr<mlir::Pass> createSecVerifyFloatSemanticsPass();
std::unique_ptr<mlir::Pass> createSecVerifyNumericConversionsPass();
std::unique_ptr<mlir::Pass> createSecVerifyDecimalValuesPass();
std::unique_ptr<mlir::Pass> createSecVerifyDecimalGuardsPass();
std::unique_ptr<mlir::Pass> createSecVerifyDecimalConversionsPass();
std::unique_ptr<mlir::Pass> createSecVerifyNamedContractsPass();
std::unique_ptr<mlir::Pass> createSecVerifyStringsPass();
std::unique_ptr<mlir::Pass> createSecVerifyStringMaterializationPass();
std::unique_ptr<mlir::Pass> createSecVerifyResolvedLayoutsPass();
std::unique_ptr<mlir::Pass> createSecVerifyRepresentationLoweringPass();
std::unique_ptr<mlir::Pass> createSecVerifyLayoutObligationsPass();
std::unique_ptr<mlir::Pass> createSecVerifyPhysicalReferencesPass();
std::unique_ptr<mlir::Pass> createSecVerifyPhysicalDescriptorsPass();
std::unique_ptr<mlir::Pass> createSecVerifyReferenceDischargesPass();
std::unique_ptr<mlir::Pass> createSecResolveLayoutsPass();
std::unique_ptr<mlir::Pass> createSecLowerValueRepresentationsPass();
std::unique_ptr<mlir::Pass> createSecResolveCallABIPass();
std::unique_ptr<mlir::Pass> createSecVerifyCallABIPlansPass();
std::unique_ptr<mlir::Pass> createSecVerifyFFIBoundariesPass();
std::unique_ptr<mlir::Pass> createSecVerifyABICompatibilityPass();
mlir::LogicalResult verifyFloatSemantics(mlir::ModuleOp module);
std::unique_ptr<mlir::Pass> createSecVerifyCheckedIntegerGuardsPass();
mlir::LogicalResult verifyCheckedIntegerGuards(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifyResultGuardsPass();
mlir::LogicalResult verifyResultGuards(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifyTryHandlersPass();
mlir::LogicalResult verifyTryHandlers(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifyUnionGuardsPass();
mlir::LogicalResult verifyUnionGuards(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifyMatchCFGPass();
mlir::LogicalResult verifyMatchCFG(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifyArrayIndexGuardsPass();
mlir::LogicalResult verifyArrayIndexGuards(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifySliceGuardsPass();
mlir::LogicalResult verifySliceGuards(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifyPlacesPass();
mlir::LogicalResult verifyPlaces(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifyReferenceGuardsPass();
mlir::LogicalResult verifyReferenceGuards(mlir::func::FuncOp function);
std::unique_ptr<mlir::Pass> createSecVerifyBorrowSemanticsPass();
std::unique_ptr<mlir::Pass> createSecVerifyCleanupsPass();
std::unique_ptr<mlir::Pass> createSecVerifyOwnershipPass();
std::unique_ptr<mlir::Pass> createSecAnnotateSuccessorActionsPass();
std::unique_ptr<mlir::Pass> createSecVerifyDestructionPlansPass();
std::unique_ptr<mlir::Pass> createSecVerifyDynamicArraysPass();
std::unique_ptr<mlir::Pass> createSecVerifyStorageTransitionsPass();
std::unique_ptr<mlir::Pass> createSecVerifyArenasPass();
std::unique_ptr<mlir::Pass> createSecVerifyAllocationContextsPass();
mlir::LogicalResult verifyBorrowSemantics(mlir::func::FuncOp function);

#define GEN_PASS_REGISTRATION
#include "sec/Analysis/Passes.h.inc"

} // namespace sec

#endif // SEC_ANALYSIS_PASSES_H
