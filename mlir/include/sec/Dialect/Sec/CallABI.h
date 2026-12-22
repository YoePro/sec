#ifndef SEC_DIALECT_SEC_CALLABI_H
#define SEC_DIALECT_SEC_CALLABI_H

// The one reader of the schema-21 call ABI table (sec.abi.call_plans). The
// dialect verifiers and the ABI lowering use these facts; none of them
// classifies a type again.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — §§ 3, 14-16;
// rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 34, 41, 43.

#include "sec/Dialect/Sec/SecAttributes.h"
#include "mlir/IR/BuiltinOps.h"
#include "llvm/ADT/SmallVector.h"
#include <optional>
#include <string>

namespace sec::abi {

struct RegisterUse {
  mlir::StringRef machineClass;
  uint64_t first = 0, count = 0;
};
struct StackUse {
  uint64_t offset = 0, size = 0, align = 0;
};
struct Assignment {
  llvm::SmallVector<RegisterUse, 2> registers;
  std::optional<StackUse> stack;
};
struct Part {
  uint64_t offsetBits = 0, widthBits = 0;
  mlir::StringRef machineClass, extension;
};
struct PlannedValue {
  mlir::StringRef kind, representation, storage, sourceType;
  uint64_t align = 0;
  // size and layoutAlign are read from the representation identity.
  uint64_t size = 0, layoutAlign = 0;
  // operand is the position among the high-level function's parameters.
  uint64_t operand = 0;
  llvm::SmallVector<Part, 4> parts;
  llvm::SmallVector<std::pair<mlir::StringRef, mlir::StringRef>, 1> attributes;
  Assignment assignment;

  bool ignored() const { return kind == "ignore"; }
  bool indirect() const { return kind == "indirect"; }
  bool inMemory() const { return kind == "direct" && parts.size() == 1 && parts[0].machineClass == "memory"; }
  bool consecutive() const;
};
struct HiddenParameter {
  mlir::StringRef role;
  Assignment assignment;
};
struct CallPlan {
  uint32_t id = 0;
  mlir::StringRef callable, convention, model, fingerprint, instantiation;
  // missing is the reason an unresolved contract has no plan.
  mlir::StringRef missing;
  std::optional<PlannedValue> result;
  llvm::SmallVector<HiddenParameter, 2> hidden;
  llvm::SmallVector<PlannedValue, 4> parameters;
  // varargs are the promoted extra arguments of one kind of C variadic call;
  // only that call's own contract has them.
  llvm::SmallVector<PlannedValue, 2> varargs;
  bool variadic = false;
  uint64_t stackBytes = 0, stackAlign = 0, homeBytes = 0;
  std::optional<uint64_t> variadicFloats;

  bool resolved() const { return missing.empty(); }
  bool foreign() const { return convention != "Sec"; }
  bool hasHidden(mlir::StringRef role) const;
};

// Read one record; a malformed one is reported on `operation`.
mlir::FailureOr<CallPlan> parseCallPlan(mlir::Operation *operation, uint32_t id, mlir::DictionaryAttr record);
// The plan sec.abi.call_plan of `operation` names, or none without one.
mlir::FailureOr<std::optional<CallPlan>> callPlanOf(mlir::Operation *operation);
// The canonical signature text the fingerprint is computed from, spelled
// exactly as internal/abi does.
std::string canonicalSignature(mlir::ModuleOp module, const CallPlan &plan);
// The LLVM-dialect types one direct value travels as, given the type it has
// after representation lowering: a scalar keeps its type, a composite becomes
// its parts, or one array when the model keeps them together. A value that
// goes by address is one pointer; an ignored one is nothing.
llvm::SmallVector<mlir::Type, 2> transportTypes(mlir::ModuleOp module, const PlannedValue &value, mlir::Type type);
// Whether the value keeps its own type instead of being split.
bool travelsWhole(mlir::ModuleOp module, const PlannedValue &value, mlir::Type type);
// The general register width of the module's plan in bytes.
uint64_t wordBytes(mlir::ModuleOp module);
// Every fact one record can be checked for on its own.
mlir::LogicalResult verifyCallPlan(mlir::Operation *operation, mlir::ModuleOp module, const CallPlan &plan);

} // namespace sec::abi

#endif
