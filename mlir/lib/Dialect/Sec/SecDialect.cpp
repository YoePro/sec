#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/ReturnOrigins.h"
#include "sec/Dialect/Sec/TypeTraversal.h"
#include "OperationContracts.h"
#include "RegisterContracts.h"

#include "llvm/ADT/StringSet.h"
#include "llvm/ADT/StringSwitch.h"
#include "llvm/ADT/STLExtras.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/BuiltinOps.h"

using namespace mlir;
using namespace sec;

#include "sec/Dialect/Sec/SecDialect.cpp.inc"

void SecDialect::initialize() {
  registerAttributes();
  registerTypes();
  registerOperations();
}

void SecDialect::registerOperations() {
  addOperations<
#define GET_OP_LIST
#include "sec/Dialect/Sec/SecOps.cpp.inc"
      >();
}

namespace {
// isReferenceValueType recognizes bounded slices as safe reference values
// for the existing P15 metadata family without treating them as element refs.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v12.md sections 5,21-22;
// rules/mlir/packages/sec-mlir-dialect_package16.md sections 44,91.
bool isReferenceValueType(Type type) {
  return isa<RefType, RefMutType, SliceType, SliceMutType, StringViewType>(type);
}

// Reference facts of a value no schema-11 operation defines: a reference
// function parameter or call result (`sec.reference`, implementation choice
// MD-084). The keys mirror the reference operation properties of
// sec_mlir_dialect_v11.md section 7.
LogicalResult verifyReferenceDictionary(Operation *operation,
                                        Attribute value) {
  auto facts = dyn_cast<DictionaryAttr>(value);
  if (!facts)
    return operation->emitError("sec.reference must be a dictionary attribute");
  // MD-084 section 3(1): exact schema, not free-form descriptive metadata.
  for (NamedAttribute fact : facts) {
    StringRef key = fact.getName().getValue();
    bool known = llvm::StringSwitch<bool>(key)
        .Cases({"borrow_id", "lifetime_id", "validity_policy"}, true)
        .Cases({"validity_proof", "invalidation_domain", "epoch_dependency"}, true)
        .Cases({"address_stability", "provenance", "source_borrow"}, true)
        .Cases({"origin_storages", "pinned", "address_space"}, true)
        .Default(false);
    if (!known)
      return operation->emitError() << "unknown sec.reference field '" << key << "'";
  }
  // A proof is optional for dynamic policy, but retains its declared type
  // when present. MD-084 section 3(2); schema-11 reference properties.
  if (Attribute proof = facts.get("validity_proof"))
    if (!isa<StringAttr>(proof))
      return operation->emitError("sec.reference validity_proof must be a string");
  auto identity = [&](StringRef key, bool required) -> LogicalResult {
    Attribute entry = facts.get(key);
    if (!entry)
      return required ? operation->emitError()
                            << "sec.reference requires " << key
                      : success();
    auto integer = dyn_cast<IntegerAttr>(entry);
    auto type = integer ? dyn_cast<IntegerType>(integer.getType())
                        : IntegerType{};
    if (!integer || !type || type.getWidth() != 32 || integer.getInt() <= 0)
      return operation->emitError()
             << "sec.reference " << key << " must be a non-zero i32";
    return success();
  };
  auto text = [&](StringRef key) -> StringRef {
    auto string = facts.getAs<StringAttr>(key);
    return string ? string.getValue() : StringRef();
  };
  if (failed(identity("borrow_id", true)) ||
      failed(identity("lifetime_id", true)) ||
      failed(identity("invalidation_domain", false)) ||
      failed(identity("epoch_dependency", false)) ||
      failed(identity("source_borrow", false)))
    return failure();
  if (text("address_stability").empty() || text("provenance").empty())
    return operation->emitError(
        "sec.reference requires non-empty address_stability and provenance");
  if (failed(sec::detail::verifyAddressStability(operation, text("address_stability"))))
    return failure();
  StringRef policy = text("validity_policy");
  if (policy == "proven") {
    if (text("validity_proof").empty() || facts.get("epoch_dependency"))
      return operation->emitError(
          "a proven sec.reference names validity_proof and no epoch_dependency");
  } else if (policy == "dynamic-epoch") {
    if (!facts.get("invalidation_domain") || !facts.get("epoch_dependency"))
      return operation->emitError(
          "a dynamic-epoch sec.reference requires invalidation_domain and epoch_dependency");
  } else {
    return operation->emitError(
        "sec.reference validity_policy must be proven or dynamic-epoch");
  }
  if (Attribute space = facts.get("address_space"))
    if (!isa<StringAttr>(space) || cast<StringAttr>(space).getValue() != "mmio")
      return operation->emitError(
          "sec.reference address_space is omitted for ordinary memory and otherwise mmio");
  if (Attribute pinned = facts.get("pinned"))
    if (!isa<BoolAttr>(pinned))
      return operation->emitError("sec.reference pinned must be a boolean");
  if (Attribute origins = facts.get("origin_storages")) {
    auto array = dyn_cast<ArrayAttr>(origins);
    if (!array || !llvm::all_of(array, [](Attribute origin) {
          auto integer = dyn_cast<IntegerAttr>(origin);
          return integer && integer.getType().isInteger(32);
        }))
      return operation->emitError(
          "sec.reference origin_storages must be an array of i32");
  }
  return success();
}
} // namespace

LogicalResult SecDialect::verifyRegionArgAttribute(Operation *operation,
                                                   unsigned regionIndex,
                                                   unsigned argIndex,
                                                   NamedAttribute attribute) {
  (void)regionIndex;
  StringRef name = attribute.getName().getValue();
  if (name == "sec.consuming") {
    // functions.md § 10: a forced-consuming parameter owns its argument.
    auto consumer = dyn_cast<func::FuncOp>(operation);
    auto value = dyn_cast<BoolAttr>(attribute.getValue());
    if (!consumer || argIndex >= consumer.getNumArguments() || !value ||
        !value.getValue() ||
        isReferenceValueType(consumer.getArgumentTypes()[argIndex]))
      return operation->emitError(
          "sec.consuming = true marks a by-value function parameter");
    return success();
  }
  if (name != "sec.reference")
    return success();
  auto function = dyn_cast<func::FuncOp>(operation);
  if (!function || argIndex >= function.getNumArguments() ||
      !isReferenceValueType(function.getArgumentTypes()[argIndex]))
    return operation->emitError(
        "sec.reference annotates a !sec.ref or !sec.ref_mut function parameter, or a schema-12 slice parameter");
  return verifyReferenceDictionary(operation, attribute.getValue());
}

// SecDialect::verifyOperationAttribute validates versioned module and operation
// metadata while retaining schemas 1-11 as compatibility inputs for P16.
// Schema 17 (SEC-MLIR-P21, dialect v17) is the explicit decimal schema; the
// decimal operations stay admitted early in older schemas (v17 section 13(5)).
// Schema 18 (SEC-MLIR-P22, dialect v18) adds the named-contract operations
// and their module table; they exist only from schema 18.
// Schema 19 (SEC-MLIR-P23, dialect v19) is the explicit string schema; like
// the decimals of v17 § 13(5), the P23 string operations stay admitted early
// in older schemas (package23.md § 34, implemented spelling 2026-12-18).
// Schema 20 (SEC-MLIR-P24, dialect v20) adds the plan-scoped layout table
// sec.layouts and the #sec.layout result reference; they exist only from 20.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package14.md section 58
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v10.md section 1
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v12.md section 1
LogicalResult SecDialect::verifyOperationAttribute(Operation *operation,
                                                   NamedAttribute attribute) {
  StringRef name = attribute.getName().getValue();
  Attribute value = attribute.getValue();
  auto requireString = [&]() -> LogicalResult {
    if (!isa<StringAttr>(value))
      return operation->emitError() << name << " must be a string attribute";
    return success();
  };
  auto requireBool = [&]() -> LogicalResult {
    if (!isa<BoolAttr>(value))
      return operation->emitError() << name << " must be a boolean attribute";
    return success();
  };

  if (name == "sec.dialect_version") {
    auto module = dyn_cast<ModuleOp>(operation);
    auto version = dyn_cast<IntegerAttr>(value);
    auto integerType = version ? dyn_cast<IntegerType>(version.getType())
                               : IntegerType{};
    if (!module || !version || !integerType || integerType.getWidth() != 32)
      return operation->emitError(
          "sec.dialect_version must be an i32 module attribute");
    int64_t number = version.getInt();
    if (number != 1 && number != 2 && number != 3 && number != 4 &&
        number != 5 && number != 6 && number != 7 && number != 8 &&
        number != 9 && number != 10 && number != 11 && number != 12 && number != 13 &&
        number != 14 && number != 15 && number != 16 && number != 17 &&
        number != 18 && number != 19 && number != 20 && number != 21 &&
        number != 24 && number != 25)
      return operation->emitError("unsupported Sec dialect schema version");
    // SEC-MLIR-P19 section 105: Arena and allocation-context types exist
    // only from schema 15, also inside signatures and type attributes.
    if (number < 15) {
      bool hasArena = false;
      module.walk([&](Operation *nested) {
        hasArena |= bool(findOperationType(nested, [](Type type) {
          return isa<ArenaType, AllocContextType>(type);
        }));
      });
      if (hasArena)
        return operation->emitError()
               << "Arena and allocation-context types require schema 15, module declares schema " << number;
    }
    // Reject MD-077 identities recursively, including type attributes and
    // signatures, before schema 11. No default schema change is implied.
    // Rules: rules/mlir/sec_mlir_dialect.md, v11.41.1 Types and admission.
    if (number < 11) {
      bool hasRegister = false;
      module.walk([&](Operation *nested) {
        hasRegister |= bool(findOperationType(nested, [](Type type) {
          return isa<RegisterType, HardwareInstanceType>(type);
        }));
      });
      if (hasRegister)
        return operation->emitError()
               << "register and hardware-instance types require schema 11, module declares schema "
               << number;
      // v11.41.2 amendment (2026-10-30): the MLIR form of int.bit-extract.
      bool hasBitExtract = false;
      module.walk([&](IntBitExtractOp) { hasBitExtract = true; });
      if (hasBitExtract)
        return operation->emitError()
               << "int.bit_extract requires schema 11, module declares schema "
               << number;
    }
    // Slice types (including nested type attributes, signatures and block
    // parameters) belong to schema 12. An older header cannot hide a P16 value
    // inside an aggregate or nominal wrapper.
    // Rules: rules/mlir/packages/sec-mlir-dialect_package16.md sections 87-90;
    // rules/mlir/dialect-versions/sec_mlir_dialect_v12.md sections 1-4.
    if (number < 12) {
      bool hasSlice = false;
      module.walk([&](Operation *nested) {
        hasSlice |= bool(findOperationType(nested, [](Type type) {
          return isa<SliceType, SliceMutType, StringViewType>(type);
        }));
      });
      if (hasSlice)
        return operation->emitError()
               << "slice types require schema 12, module declares schema "
               << number;
    }
    // Owning dynamic arrays belong to schema 14 (P18 sections 81-82),
    // including nested type attributes, signatures and block parameters.
    if (number < 14) {
      bool hasDynamicArray = false;
      module.walk([&](Operation *nested) {
        hasDynamicArray |= bool(findOperationType(nested, [](Type type) {
          return isa<DynamicArrayType>(type);
        }));
      });
      if (hasDynamicArray)
        return operation->emitError()
               << "dynamic-array types require schema 14, module declares schema "
               << number;
    }
    // Function values belong to schema 25 (sec_mlir_dialect_v25.md § 1).
    if (number < 25) {
      bool hasCallable = false;
      module.walk([&](Operation *nested) {
        hasCallable |= isa<AllocContextAbsentOp>(nested) || bool(findOperationType(nested, [](Type type) { return isa<CallableType>(type); }));
      });
      if (hasCallable)
        return operation->emitError() << "function values require schema 25, module declares schema " << number;
    }
    // Open C enums belong to schema 25 (sec_mlir_dialect_v25.md § 10).
    if (number < 25) {
      bool hasOpenEnum = false;
      module.walk([&](Operation *nested) {
        hasOpenEnum |= bool(findOperationType(nested, [](Type type) {
          auto enumeration = dyn_cast<EnumType>(type);
          return enumeration && enumeration.getRepresentation() == "open-integer";
        }));
      });
      if (hasOpenEnum)
        return operation->emitError() << "open C enums require schema 25, module declares schema " << number;
    }
    // C's wide long double belongs to schema 25 (sec_mlir_dialect_v25.md § 17).
    if (number < 25) {
      bool hasWideFloat = false;
      module.walk([&](Operation *nested) {
        hasWideFloat |= bool(findOperationType(nested, [](Type type) { return isWideFloat(type); }));
      });
      if (hasWideFloat)
        return operation->emitError() << "f80 and f128 require schema 25, module declares schema " << number;
    }
    // C unions belong to schema 25 (sec_mlir_dialect_v25.md § 11).
    if (number < 25)
      if (auto layouts = module->getAttrOfType<DictionaryAttr>("sec.layouts"))
        for (NamedAttribute entry : layouts)
          if (auto record = dyn_cast<DictionaryAttr>(entry.getValue())) {
            if (auto placement = record.getAs<StringAttr>("placement"); placement && placement.getValue() == "overlap")
              return operation->emitError() << "C unions require schema 25, module declares schema " << number;
            if (record.get("c_data"))
              return operation->emitError() << "C data facts require schema 25, module declares schema " << number;
          }
    // Interface views belong to schema 24 (sec_mlir_dialect_v24.md § 1).
    if (number < 24) {
      bool hasInterface = false;
      module.walk([&](Operation *nested) {
        hasInterface |= isa<InterfaceDefinitionOp, InterfaceTableOp, InterfaceViewOp, InterfaceUpcastOp>(nested) ||
                        bool(findOperationType(nested, [](Type type) { return isa<InterfaceType>(type); }));
      });
      if (hasInterface)
        return operation->emitError() << "interface views require schema 24, module declares schema " << number;
    }
    // C signatures belong to schema 21 (sec_mlir_dialect_v21.md § 12).
    if (number < 21) {
      bool hasSignature = false;
      module.walk([&](Operation *nested) {
        hasSignature |= bool(findOperationType(nested, [](Type type) { return isa<CSignatureType>(type); }));
      });
      if (hasSignature)
        return operation->emitError() << "C function-pointer types require schema 21, module declares schema " << number;
    }
    // Raw pointers belong to schema 20 (raw_pointers.md § 32). The typed
    // address of a lowering pass, and the access through it, is no source
    // pointer: sec-lower-references also serves older schemas.
    if (number < 20) {
      bool hasRawPointer = false;
      module.walk([&](Operation *nested) {
        if (isa<LoweredTypedAddressOp>(nested) ||
            (isa<RawPtrReadOp, RawPtrWriteOp>(nested) && nested->getOperand(0).getDefiningOp<LoweredTypedAddressOp>()))
          return;
        hasRawPointer |= bool(findOperationType(nested, [](Type type) {
          return isa<RawPtrType, AtomicType>(type);
        }));
      });
      if (hasRawPointer)
        return operation->emitError()
               << "raw-pointer and atomic types require schema 20, module declares schema "
               << number;
    }
    // Places and direct references exist from schema 11 (SEC-MLIR-P15).
    if (number < 11) {
      auto usesSchema11Type = [](Type type) {
        return isa<PlaceType, RefType, RefMutType>(type);
      };
      WalkResult walk = module->walk([&](Operation *nested) {
        if (isa<FailReferenceGenerationOp>(nested))
          return WalkResult::interrupt();
        if (findOperationType(nested, usesSchema11Type))
          return WalkResult::interrupt();
        return WalkResult::advance();
      });
      if (walk.wasInterrupted())
        return operation->emitError()
               << "Places, direct references and their operations require schema 11, module declares schema "
               << number;
    }
    if (number>=11 && failed(detail::verifyRegisterModule(module))) return failure();
    if (number == 1)
      return success();
    auto semanticVersion =
        module->getAttrOfType<IntegerAttr>("sec.semantic_ir_version");
    auto semanticType = semanticVersion
                            ? dyn_cast<IntegerType>(semanticVersion.getType())
                            : IntegerType{};
    if (!semanticVersion || !semanticType || semanticType.getWidth() != 32 ||
        semanticVersion.getInt() != 1)
      return operation->emitError()
             << "schema " << number
             << " requires sec.semantic_ir_version = 1 : i32";
    auto moduleID = module->getAttrOfType<StringAttr>("sec.module_id");
    if (!moduleID || moduleID.getValue().empty())
      return operation->emitError()
             << "schema " << number
             << " requires a non-empty sec.module_id string";
    auto sources = module->getAttrOfType<ArrayAttr>("sec.source_files");
    if (!sources)
      return operation->emitError()
             << "schema " << number << " requires sec.source_files array";
    llvm::StringSet<> seen;
    for (Attribute source : sources) {
      auto string = dyn_cast<StringAttr>(source);
      if (!string)
        return operation->emitError(
            "sec.source_files elements must be strings");
      if (!seen.insert(string.getValue()).second)
        return operation->emitError(
            "sec.source_files must not contain duplicates");
    }
    if (number >= 3) {
      for (StringRef targetName : {
               "sec.target_os", "sec.target_arch", "sec.target_triple",
               "sec.target_abi", "sec.target_profile",
               "sec.target_endianness"}) {
        if (!module->getAttrOfType<StringAttr>(targetName))
          return operation->emitError()
                 << "schema " << number << " requires " << targetName
                 << " string attribute";
      }
      StringRef endianness =
          module->getAttrOfType<StringAttr>("sec.target_endianness")
              .getValue();
      if (endianness != "little" && endianness != "big")
        return operation->emitError(
            "sec.target_endianness must be little or big");
      if (!module->hasAttr("dlti.dl_spec"))
        return operation->emitError()
               << "schema " << number << " requires explicit dlti.dl_spec";
    }
    return success();
  }

  // The plan table holds type-level facts; --sec-verify-destruction-plans checks
  // its closure (dialect v13 sections 23, 34).
  if (name == "sec.destruction_plans") {
    auto module = dyn_cast<ModuleOp>(operation);
    auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr();
    auto table = dyn_cast<ArrayAttr>(value);
    if (!module || !version || version.getInt() < 13)
      return operation->emitError("sec.destruction_plans requires a schema-13 module");
    if (!table || !llvm::all_of(table, [](Attribute item) { return isa<DictionaryAttr>(item); }))
      return operation->emitError("sec.destruction_plans must be an array of dictionaries");
    return success();
  }
  if (name=="sec.register_fit_proof") {
    if (!isa<RegisterFromBitsOp>(operation)) return operation->emitError("sec.register_fit_proof belongs only on register.from_bits");
    return success();
  }
  if (name == "sec.registers") {
    auto module=dyn_cast<ModuleOp>(operation);
    if (!module) return operation->emitError("sec.registers belongs on a module");
    auto version=module->getAttrOfType<IntegerAttr>("sec.dialect_version");
    if (!version || version.getInt()<11) return operation->emitError("sec.registers requires schema 11");
    return detail::verifyRegisterModule(module);
  }
  if (name=="sec.field_path" || name=="sec.write_proof") {
    if (!isa<RegisterExtractOp,RegisterUpdateOp>(operation)) return operation->emitError("register field metadata requires detached field operation");
    if (name=="sec.write_proof" && !isa<RegisterUpdateOp>(operation)) return operation->emitError("sec.write_proof belongs only on register.update");
    return success();
  }
  if (name == "sec.semantic_ir_version") {
    auto integer = dyn_cast<IntegerAttr>(value);
    auto type = integer ? dyn_cast<IntegerType>(integer.getType())
                        : IntegerType{};
    if (!isa<ModuleOp>(operation) || !integer || !type ||
        type.getWidth() != 32 || integer.getInt() != 1)
      return operation->emitError(
          "sec.semantic_ir_version must be 1 : i32 on a module");
    return success();
  }

  if (name == "sec.function_id") {
    if (!isa<func::FuncOp>(operation))
      return operation->emitError(
          "sec.function_id is only valid on func.func");
    if (failed(requireString()) || cast<StringAttr>(value).getValue().empty())
      return failure();
    if (!operation->getAttrOfType<StringAttr>("sec.source_name") ||
        !operation->getAttrOfType<BoolAttr>("sec.extern") ||
        !operation->getAttrOfType<BoolAttr>("sec.unsafe"))
      return operation->emitError(
          "schema 2 or 3 function metadata is incomplete");
    return success();
  }

  if (name == "sec.source_name" || name == "sec.link_name" ||
      name == "sec.abi" || name == "sec.module_id" ||
      name == "sec.storage_class" || name == "sec.symbol_id" ||
      name == "sec.type_id" || name == "sec.layout_ref" ||
      name == "sec.target_os" || name == "sec.target_arch" ||
      name == "sec.target_triple" || name == "sec.target_abi" ||
      name == "sec.target_profile" || name == "sec.target_endianness" ||
      name == "sec.target_data_layout")
    return requireString();
  // Rules: rules/platform/target_profiles.md -- § 41C.
  if (name == "sec.ownership_bookkeeping") {
    auto policy = dyn_cast<StringAttr>(value);
    if (!isa<ModuleOp>(operation) || !policy || policy.getValue() != "forbidden")
      return operation->emitError(
          "sec.ownership_bookkeeping must be the module attribute \"forbidden\"");
    return success();
  }
  if (name == "sec.state_test") {
    if (!isa<sec::ResultIsErrOp>(operation) || !isa<UnitAttr>(value))
      return operation->emitError(
          "sec.state_test must be a unit attribute on sec.result.is_err");
    return success();
  }
  if (name == "sec.match_stage") {
    if (failed(requireString()))
      return failure();
    StringRef stage = cast<StringAttr>(value).getValue();
    if (stage != "pattern" && stage != "guard" && stage != "body-exit" &&
        stage != "merge" && stage != "residual")
      return operation->emitError("invalid sec.match_stage");
    return success();
  }
  if (name == "sec.match_pattern_kind") {
    if (failed(requireString()))
      return failure();
    StringRef kind = cast<StringAttr>(value).getValue();
    if (kind != "enum-value" && kind != "union-variant" &&
        kind != "result-ok" && kind != "result-err" &&
        kind != "result-err-variant" && kind != "option-some" &&
        kind != "option-none" && kind != "catch-all" &&
        kind != "empty-state")
      return operation->emitError("invalid sec.match_pattern_kind");
    return success();
  }
  if (name == "sec.operator" || name == "sec.try_handler_kind" ||
      name == "sec.try_handler_variant")
    return requireString();
  // A declaration of a Sec function that another module defines and its
  // object exports: never a foreign function, never a body here.
  if (name == "sec.imported") {
    auto function = dyn_cast<func::FuncOp>(operation);
    if (!function)
      return operation->emitError("sec.imported is only valid on func.func");
    if (failed(requireBool()))
      return failure();
    if (!cast<BoolAttr>(value).getValue())
      return success();
    auto foreign = function->getAttrOfType<BoolAttr>("sec.extern");
    if (!function.isExternal() || (foreign && foreign.getValue()))
      return operation->emitError(
          "an imported Sec declaration has no body and is not extern");
    return success();
  }
  // The declaration a call through an interface view names (dialect v24 § 3).
  if (name == "sec.interface_slot") {
    auto function = dyn_cast<func::FuncOp>(operation);
    auto facts = dyn_cast<DictionaryAttr>(value);
    auto interface = facts ? facts.getAs<TypeAttr>("interface") : TypeAttr();
    auto slot = facts ? facts.getAs<IntegerAttr>("slot") : IntegerAttr();
    auto foreign = operation->getAttrOfType<BoolAttr>("sec.extern");
    if (!function || !interface || !isa<InterfaceType>(interface.getValue()) || !slot || !slot.getType().isInteger(32) || slot.getInt() < 0)
      return operation->emitError("sec.interface_slot names the interface and the slot of a func.func");
    if (!function.isExternal() || !function.isPrivate() || operation->hasAttr("sec.imported") || (foreign && foreign.getValue()))
      return operation->emitError("an interface slot is a private Sec declaration without a body");
    return success();
  }
  // The declaration a call through a function value names (dialect v25 § 3).
  if (name == "sec.callable_slot") {
    auto function = dyn_cast<func::FuncOp>(operation);
    auto identity = dyn_cast<StringAttr>(value);
    auto foreign = operation->getAttrOfType<BoolAttr>("sec.extern");
    if (!function || !identity || identity.getValue().empty())
      return operation->emitError("sec.callable_slot names the callable type of a func.func");
    if (!function.isExternal() || !function.isPrivate() || operation->hasAttr("sec.imported") || (foreign && foreign.getValue()))
      return operation->emitError("the declaration of a callable type is a private Sec declaration without a body");
    if (function.getNumArguments() < 2 || !isa<AllocContextType>(function.getArgumentTypes()[0]))
      return operation->emitError("the declaration of a callable type takes the allocation context and then the value");
    return success();
  }
  // The generated function that ends static storage at shutdown (dialect v21 § 25).
  if (name == "sec.static_teardown") {
    auto function = dyn_cast<func::FuncOp>(operation);
    auto marker = dyn_cast<BoolAttr>(value);
    if (!function || function.isDeclaration() || function.getNumArguments() || function.getNumResults() ||
        !function.isPrivate() || !marker || !marker.getValue())
      return operation->emitError("sec.static_teardown must be the marker true on a private func.func definition () -> ()");
    return success();
  }
  if (name == "sec.default_factory") {
    if (!isa<func::FuncOp>(operation)) return operation->emitError("sec.default_factory is only valid on func.func");
    return requireBool();
  }
  if (name == "sec.extern" || name == "sec.unsafe" ||
      name == "sec.mutable" || name == "sec.synthesized" ||
      name == "sec.try_handler_exhaustive" ||
      name == "sec.try_handler_guarded" || name == "sec.try_handler_residual")
    return requireBool();
  // Ownership actions of a call result, a return and branch operands
  // (dialect v13 sections 25-27).
  auto ownershipAction = [](Attribute item) {
    auto text = dyn_cast<StringAttr>(item);
    return text && (text.getValue() == "move" || text.getValue() == "copy" || text.getValue() == "non-owning");
  };
  if (name == "sec.result_action" || name == "sec.return_action") {
    if (!ownershipAction(value))
      return operation->emitError() << name << " must be \"move\", \"copy\" or \"non-owning\"";
    return success();
  }
  if (name == "sec.successor_actions") {
    auto lists = dyn_cast<ArrayAttr>(value);
    if (!lists || lists.size() != operation->getNumSuccessors())
      return operation->emitError() << name << " must list one action array per successor";
    for (Attribute list : lists) {
      auto actions = dyn_cast<ArrayAttr>(list);
      if (!actions || !llvm::all_of(actions, ownershipAction))
        return operation->emitError() << name << " entries must be \"move\", \"copy\" or \"non-owning\"";
    }
    return success();
  }
  if (name == "sec.parameter_names" || name == "sec.source_files" ||
      name == "sec.argument_actions") {
    auto values = dyn_cast<ArrayAttr>(value);
    if (!values || !llvm::all_of(values, [](Attribute item) {
          return isa<StringAttr>(item);
        }))
      return operation->emitError() << name << " must be an array of strings";
  }
  if (name == "sec.storage_id") {
    auto integer = dyn_cast<IntegerAttr>(value);
    auto type = integer ? dyn_cast<IntegerType>(integer.getType())
                        : IntegerType{};
    if (!integer || !type || type.getWidth() != 32)
      return operation->emitError(
          "sec.storage_id must be an i32 integer attribute");
  }
  if (name == "sec.try_handler_index") {
    auto integer = dyn_cast<IntegerAttr>(value);
    auto type = integer ? dyn_cast<IntegerType>(integer.getType())
                        : IntegerType{};
    if (!integer || !type || type.getWidth() != 32 || integer.getInt() < -1)
      return operation->emitError(
          "sec.try_handler_index must be an i32 integer >= -1");
  }
  // Schema-11 discardable facts (implementation choice MD-084).
  auto definesReference = [&]() {
    return operation->getNumResults() == 1 &&
           (isReferenceValueType(operation->getResult(0).getType()) ||
            isa<SliceElementPlaceOp>(operation));
  };
  // MD-116 § 2(4): the explicit nonzero module-local StaticID of a static.
  if (name == "sec.static_id") {
    auto integer = dyn_cast<IntegerAttr>(value);
    auto type = integer ? dyn_cast<IntegerType>(integer.getType())
                        : IntegerType{};
    if (!isa<StaticGlobalOp>(operation) || !integer || !type ||
        type.getWidth() != 32 || integer.getValue().isZero())
      return operation->emitError(
          "sec.static_id must be a nonzero i32 on sec.static.global");
    return success();
  }
  // One mutable location that several module objects define (dialect v21 § 20).
  if (name == "sec.shared_static") {
    auto global = dyn_cast<StaticGlobalOp>(operation);
    auto marker = dyn_cast<BoolAttr>(value);
    if (!global || !global.getIsMutable() || !marker || !marker.getValue())
      return operation->emitError(
          "sec.shared_static must be the marker true on a mutable sec.static.global");
    return success();
  }
  if (name == "sec.address_taken") {
    if (!isa<StorageDeclareOp, StaticGlobalOp>(operation))
      return operation->emitError(
          "sec.address_taken annotates sec.storage.declare or sec.static.global");
    // MD-084 section 2(4): absence means no marker; false is not a marker.
    if (failed(requireBool())) return failure();
    if (!cast<BoolAttr>(value).getValue())
      return operation->emitError("sec.address_taken must be the boolean marker true");
    return success();
  }
  if ((name == "sec.pinned" || name == "sec.origin_storages" ||
       name == "sec.reference_address_space") &&
      !definesReference())
    return operation->emitError()
           << name << " annotates an operation defining one !sec.ref or !sec.ref_mut, or a schema-12 slice";
  if (name == "sec.pinned")
    return requireBool();
  if (name == "sec.reference") {
    // P19 sections 113-114: a checked Arena allocation annotates its
    // candidate reference/slice, followed by failed and AllocationError.
    bool arenaCandidate = isa<ArenaNewOp, ArenaAllocOp>(operation) && operation->getNumResults() == 3 &&
                          isReferenceValueType(operation->getResult(0).getType());
    if (!arenaCandidate && (operation->getNumResults() != 1 ||
        !isReferenceValueType(operation->getResult(0).getType())))
      return operation->emitError(
          "sec.reference annotates an operation with one !sec.ref or !sec.ref_mut result, or a schema-12 slice result");
    if (failed(verifyReferenceDictionary(operation, value))) return failure();
    // MD-084 section 2(5): a dictionary cannot override the operation's
    // own semantic properties. In particular, it cannot hide a dynamic epoch
    // from the shared reference-fact reader by claiming proven validity.
    for (NamedAttribute fact : cast<DictionaryAttr>(value)) {
      StringRef key = fact.getName().getValue();
      if (Attribute property = operation->getAttr(key))
        if (property != fact.getValue())
          return operation->emitError()
                 << "sec.reference field '" << key
                 << "' conflicts with the operation property";
      StringRef supplemental;
      if (key == "pinned") supplemental = "sec.pinned";
      else if (key == "origin_storages") supplemental = "sec.origin_storages";
      else if (key == "address_space") supplemental = "sec.reference_address_space";
      if (!supplemental.empty())
        if (Attribute extra = operation->getAttr(supplemental))
          if (extra != fact.getValue())
            return operation->emitError()
                   << "sec.reference field '" << key
                   << "' conflicts with " << supplemental;
    }
    return success();
  }
  if (name == "sec.reference_address_space") {
    auto space = dyn_cast<StringAttr>(value);
    if (!space || space.getValue() != "mmio")
      return operation->emitError(
          "sec.reference_address_space is omitted for ordinary memory and otherwise mmio");
    return success();
  }
  if (name == "sec.origin_storages") {
    auto array = dyn_cast<ArrayAttr>(value);
    if (!array || !llvm::all_of(array, [](Attribute origin) {
          auto integer = dyn_cast<IntegerAttr>(origin);
          return integer && integer.getType().isInteger(32);
        }))
      return operation->emitError("sec.origin_storages must be an array of i32");
    return success();
  }
  // testing.md §§ 33.1, 36.2: a test entry carries its compact TestId and
  // identity explicitly; it takes no source input and returns its outcome.
  if (name == "sec.test_entry") {
    auto function = dyn_cast<func::FuncOp>(operation);
    auto dictionary = dyn_cast<DictionaryAttr>(value);
    auto id = dictionary ? dictionary.getAs<IntegerAttr>("id") : IntegerAttr();
    auto module = dictionary ? dictionary.getAs<StringAttr>("module") : StringAttr();
    auto testName = dictionary ? dictionary.getAs<StringAttr>("name") : StringAttr();
    if (!function || !dictionary || dictionary.size() != 3 || !id || !module ||
        !testName || id.getInt() < 1 || module.getValue().empty() ||
        testName.getValue().empty())
      return operation->emitError(
          "sec.test_entry is a dictionary {id, module, name} on func.func");
    FunctionType type = function.getFunctionType();
    auto outcome = type.getNumResults() == 1
                       ? dyn_cast<IntegerType>(type.getResult(0))
                       : IntegerType();
    if (!outcome || outcome.getWidth() != 8)
      return operation->emitError("a sec.test_entry function returns its 8-bit outcome");
    return success();
  }
  // testing.md §§ 22.4, 36.2: a subtest body is an internal function of its
  // root test (compact TestId) at a compact site; it returns its outcome.
  // Site 0 is the test's own body, called by its entry (testing.md § 21.5).
  if (name == "sec.subtest") {
    auto function = dyn_cast<func::FuncOp>(operation);
    auto dictionary = dyn_cast<DictionaryAttr>(value);
    auto test = dictionary ? dictionary.getAs<IntegerAttr>("test") : IntegerAttr();
    auto site = dictionary ? dictionary.getAs<IntegerAttr>("site") : IntegerAttr();
    if (!function || !dictionary || dictionary.size() != 2 || !test || !site ||
        test.getInt() < 1 || site.getInt() < 0)
      return operation->emitError(
          "sec.subtest is a dictionary {site, test} on func.func");
    if (function->hasAttr("sec.test_entry"))
      return operation->emitError("a sec.subtest function is not a test entry");
    FunctionType type = function.getFunctionType();
    auto outcome = type.getNumResults() == 1
                       ? dyn_cast<IntegerType>(type.getResult(0))
                       : IntegerType();
    if (!outcome || outcome.getWidth() != 8)
      return operation->emitError("a sec.subtest function returns its 8-bit outcome");
    return success();
  }
  if (name == "sec.result_validity") {
    auto function = dyn_cast<func::FuncOp>(operation);
    auto validity = dyn_cast<StringAttr>(value);
    auto result = function && function.getFunctionType().getNumResults() == 1
                      ? dyn_cast<ResultType>(function.getFunctionType().getResult(0))
                      : ResultType();
    if (!validity || validity.getValue() != "dynamic-epoch" || !result || !isa<RefType, RefMutType>(result.getSuccessType()))
      return operation->emitError(
          "sec.result_validity must be \"dynamic-epoch\" on a function returning a Result of a reference");
    return success();
  }
  if (name == "sec.return_origins") {
    auto function = dyn_cast<func::FuncOp>(operation);
    auto array = dyn_cast<ArrayAttr>(value);
    if (!function || !array || array.empty() ||
        !llvm::all_of(array, [](Attribute origin) {
          auto string = dyn_cast<StringAttr>(origin);
          return string && !string.getValue().empty();
        }))
      return operation->emitError(
          "sec.return_origins must be a non-empty array of origin strings on func.func");
    // MD-084 section 2(3): a non-reference result has no reference origins.
    if (!llvm::any_of(function.getResultTypes(), isReferenceValueType))
      return operation->emitError(
          "sec.return_origins requires a function with a reference result");
    // MD-084 § 4: every entry follows the canonical origin grammar and the
    // array is a finite set without duplicate entries.
    llvm::StringSet<> seen;
    for (Attribute origin : array) {
      StringRef text = cast<StringAttr>(origin).getValue();
      auto parsedOrigin = sec::parseReturnOrigin(text);
      if (!parsedOrigin)
        return operation->emitError()
               << "sec.return_origins entry \"" << text
               << "\" is not a canonical origin (param#N, receiver or "
                  "static@N followed by .field#N, .deref, [N] or [*] projections)";
      // MD-115 §1(4),§6(5): only schema 12 admits range projections.
      auto module = operation->getParentOfType<ModuleOp>();
      auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr();
      if ((!version || version.getInt() < 12) && llvm::any_of(parsedOrigin->projections, [](const sec::ReturnOriginProjection &p) {
          return p.kind == sec::ReturnOriginProjection::Kind::Range || p.kind == sec::ReturnOriginProjection::Kind::UnknownRange;
        })) return operation->emitError("returned slice range projections require schema 12");
      // Dialect v25 § 13: an origin behind a stored reference.
      if ((!version || version.getInt() < 25) && llvm::any_of(parsedOrigin->projections, [](const sec::ReturnOriginProjection &p) {
          return p.kind == sec::ReturnOriginProjection::Kind::Deref;
        })) return operation->emitError("returned-origin dereference projections require schema 25");
      if (!seen.insert(text).second)
        return operation->emitError()
               << "sec.return_origins contains duplicate entry \"" << text
               << "\"";
    }
    return success();
  }
  // MD-049 (sec_mlir_dialect.md section 44(2)): the frozen scale of every
  // fixed-scale named decimal type, keyed by its nominal identity; the
  // decimal verifiers check values of those types against it.
  // Schema 18 (SEC-MLIR-P22, dialect v18): the immutable effective-contract
  // plans of the constrained named types, and the Sema proof that lets a
  // prevalidated default publish a constrained value without a check.
  if (name == "sec.named_contracts")
    return detail::verifyNamedContractTable(operation, value);
  // Schema 20 (SEC-MLIR-P24, dialect v20 §§ 1-2): the plan-scoped layout
  // table and the typed layout reference of a layout-sensitive result.
  if (name == "sec.layout_plan")
    return detail::verifyLayoutPlan(operation, value);
  if (name == "sec.layout_plan_id")
    return detail::verifyLayoutPlanID(operation, value);
  if (name == "sec.layouts")
    return detail::verifyLayoutTable(operation, value);
  // The incomplete C structs of a module (dialect v25 § 15).
  if (name == "sec.incomplete_types")
    return detail::verifyIncompleteTypes(operation, value);
  if (name == "sec.layout")
    return detail::verifyLayoutRef(operation, value);
  // Schema 21 (SEC-MLIR-P25, dialect v21 §§ 1-3): the ABI model, the call
  // contracts and the reference of a function or direct call to its contract.
  if (name == "sec.abi.model")
    return detail::verifyABIModel(operation, value);
  if (name == "sec.abi.call_plans")
    return detail::verifyCallPlanTable(operation, value);
  if (name == "sec.abi.call_plan")
    return detail::verifyCallPlanRef(operation, value);
  if (name == "sec.repr_deferred")
    return detail::verifyReprDeferred(operation, value);
  if (name == "sec.contract_proof") {
    auto text = dyn_cast<StringAttr>(value);
    if (operation->getName().getStringRef() != "sec.named.convert" || !text ||
        text.getValue() != "prevalidated-default")
      return operation->emitError(
          "sec.contract_proof is \"prevalidated-default\" on sec.named.convert");
    return success();
  }
  if (name == "sec.decimal_fixed_scales") {
    auto table = dyn_cast<DictionaryAttr>(value);
    if (!isa<ModuleOp>(operation) || !table)
      return operation->emitError("sec.decimal_fixed_scales is a module dictionary");
    for (NamedAttribute entry : table) {
      auto scale = dyn_cast<IntegerAttr>(entry.getValue());
      if (entry.getName().getValue().empty() || !scale || !scale.getType().isSignlessInteger(32))
        return operation->emitError(
            "sec.decimal_fixed_scales maps a nominal identity to its signed i32 scale");
    }
    return success();
  }
  // Semantic IR § 26: a property accessor call keeps its property operation,
  // so later stages never infer property semantics from field accesses.
  if (name == "sec.property") {
    auto dictionary = dyn_cast<DictionaryAttr>(value);
    if (operation->getName().getStringRef() != "sec.call.direct" || !dictionary)
      return operation->emitError("sec.property is a dictionary on sec.call.direct");
    auto kind = dictionary.getAs<StringAttr>("kind");
    auto propertyName = dictionary.getAs<StringAttr>("name");
    auto owner = dictionary.getAs<StringAttr>("owner");
    auto isStatic = dictionary.getAs<BoolAttr>("static");
    if (!kind || !propertyName || !owner || !isStatic || dictionary.size() != 4 ||
        propertyName.getValue().empty() || owner.getValue().empty())
      return operation->emitError("sec.property requires exactly kind, name, owner and static");
    llvm::StringRef text = kind.getValue();
    if (text != "read" && text != "write" && text != "fallible-write" &&
        text != "compound-read" && text != "compound-write")
      return operation->emitError() << "sec.property has unknown kind \"" << text << "\"";
    return success();
  }
  // Source provenance of a generic specialization (dialect v21 section 19).
  if (name == "sec.specialization") {
    auto facts = dyn_cast<DictionaryAttr>(value);
    auto text = [&](DictionaryAttr entry, StringRef key, bool mayBeEmpty) {
      auto field = entry ? entry.getAs<StringAttr>(key) : StringAttr{};
      return field && (mayBeEmpty || !field.getValue().empty());
    };
    if (!isa<func::FuncOp>(operation) || !facts || facts.size() != 4 ||
        !text(facts, "name", false) || !text(facts, "declared", false))
      return operation->emitError(
          "sec.specialization must give a function its name, declaration, "
          "constraints and requests");
    auto constraints = facts.getAs<ArrayAttr>("constraints");
    auto requests = facts.getAs<ArrayAttr>("requests");
    if (!constraints || !requests || requests.empty() ||
        !llvm::all_of(constraints, [](Attribute entry) { return isa<StringAttr>(entry); }) ||
        !llvm::all_of(requests, [&](Attribute entry) {
          auto request = dyn_cast<DictionaryAttr>(entry);
          return request && request.size() == 2 && text(request, "by", true) && text(request, "at", false);
        }))
      return operation->emitError(
          "sec.specialization needs textual constraints and at least one request");
    return success();
  }
  if (name == "sec.match_id" || name == "sec.match_arm_index") {
    auto integer = dyn_cast<IntegerAttr>(value);
    auto type = integer ? dyn_cast<IntegerType>(integer.getType())
                        : IntegerType{};
    int64_t minimum = name == "sec.match_id" ? 1 : 0;
    if (!integer || !type || type.getWidth() != 32 ||
        integer.getInt() < minimum)
      return operation->emitError()
             << name << " must be an i32 integer >= " << minimum;
  }
  return success();
}
