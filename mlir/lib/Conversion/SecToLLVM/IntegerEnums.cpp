// Discharge the P11 nominal enum boundary only in the final binary track.
// P11/P12 and scalar-layout pipelines continue to preserve enum identity.
// Rules:
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v7.md — sections 1–6
//   - rules/memory/layout.md — § 14(1–2, 6)
//   - rules/declarations/enums.md — sections 7, 8, 13–14

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlow.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/Func/Transforms/FuncConversions.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Transforms/DialectConversion.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "../SecToCore/ScalarContainers.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERINTEGERENUMS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// Select the already resolved native integer representation; no enum domain
// or checked conversion is inferred here (layout.md § 14, lowering v7 § 3).
bool isOrdinaryIntegerEnum(sec::EnumType type) {
  return (type.getRepresentation() == "integer" || type.getRepresentation() == "open-integer") &&
         isa<IntegerType>(type.getUnderlying());
}

// A string-backed enum is its declared string value (enums.md § 19).
bool isStringEnum(sec::EnumType type) { return type.getRepresentation() == "string"; }

bool hasEnumCarrier(sec::EnumType type) { return isOrdinaryIntegerEnum(type) || isStringEnum(type); }

// Use the case's exact value, including aliases and negative/wide values,
// rather than its declaration ordinal (enums.md sections 7, 8, 13).
class EnumConstantLowering : public OpConversionPattern<sec::EnumConstantOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::EnumConstantOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = cast<sec::EnumType>(op.getResult().getType());
    if (!hasEnumCarrier(type))
      return rewriter.notifyMatchFailure(op, "requires a resolved enum carrier");
    auto member = cast<sec::EnumCaseAttr>(type.getCases()[op.getCaseOrdinal()]);
    if (isStringEnum(type)) {
      rewriter.replaceOpWithNewOp<sec::ConstStringOp>(op, type.getUnderlying(), member.getValue());
      return success();
    }
    rewriter.replaceOpWithNewOp<sec::ConstIntOp>(
        op, type.getUnderlying(), member.getValue());
    return success();
  }
};

// Same-enum equality is numeric equality, so aliased cases compare equal
// (enums.md sections 7, 13; lowering v7 section 6).
class EnumCompareLowering : public OpConversionPattern<sec::EnumCmpOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::EnumCmpOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Type carrier = op.getLeft().getType();
    while (auto named = dyn_cast<sec::NamedType>(carrier))
      carrier = named.getBase();
    if (isStringEnum(cast<sec::EnumType>(carrier))) {
      Value equal = rewriter.create<sec::StringEqualsOp>(op.getLoc(), rewriter.getI1Type(), adaptor.getLeft(), adaptor.getRight());
      if (op.getPredicate() == "ne") {
        Value one = rewriter.create<arith::ConstantIntOp>(op.getLoc(), 1, 1);
        equal = rewriter.create<arith::XOrIOp>(op.getLoc(), equal, one);
      }
      rewriter.replaceOp(op, equal);
      return success();
    }
    if (!isOrdinaryIntegerEnum(cast<sec::EnumType>(carrier)))
      return failure();
    rewriter.replaceOpWithNewOp<sec::IntCmpOp>(
        op, rewriter.getI1Type(), op.getPredicate(), adaptor.getLeft(),
        adaptor.getRight());
    return success();
  }
};

// Consume the verifier-checked Sema exactness contract. This function selects
// only a supported physical carrier; it never inspects enum case values.
// Rules: rules/compiler/semantic_ir.md — § 124(2–3).
IntegerType enumToIntegerTarget(sec::EnumToIntegerOp op) {
  auto type = cast<sec::EnumType>(op.getValue().getType());
  auto target = dyn_cast<IntegerType>(op.getResult().getType());
  if (!op->getAttrOfType<DictionaryAttr>("sec.conversion_proof") ||
      !isOrdinaryIntegerEnum(type) || !target ||
      (!target.isSigned() && !target.isUnsigned()))
    return IntegerType();
  return target;
}

// The declared values of a closed enum as ascending ranges, so a dense enum
// costs one range test (enums.md §§ 12.3, 13). An alias adds no value.
class EnumIsDeclaredLowering : public OpConversionPattern<sec::EnumIsDeclaredOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::EnumIsDeclaredOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = cast<sec::EnumType>(op.getEnumType());
    if (isStringEnum(type)) {
      // One content comparison per declared text; an alias adds none.
      Value declared;
      llvm::SmallPtrSet<Attribute, 8> seen;
      for (Attribute attribute : type.getCases()) {
        StringAttr text = cast<sec::EnumCaseAttr>(attribute).getValue();
        if (!seen.insert(text).second)
          continue;
        Value known = rewriter.create<sec::ConstStringOp>(op.getLoc(), type.getUnderlying(), text);
        Value equal = rewriter.create<sec::StringEqualsOp>(op.getLoc(), rewriter.getI1Type(), adaptor.getValue(), known);
        declared = declared ? rewriter.create<arith::OrIOp>(op.getLoc(), declared, equal).getResult() : equal;
      }
      if (!declared)
        return failure();
      rewriter.replaceOp(op, declared);
      return success();
    }
    auto carrier = dyn_cast<IntegerType>(adaptor.getValue().getType());
    if (!carrier || carrier.isSignless())
      return failure();
    SmallVector<APInt> values;
    for (Attribute attribute : cast<sec::EnumType>(op.getEnumType()).getCases()) {
      APInt value(300, 0);
      StringRef digits = cast<sec::EnumCaseAttr>(attribute).getValue().getValue();
      bool negative = digits.consume_front("-");
      if (digits.getAsInteger(10, value))
        return failure();
      value = value.zextOrTrunc(300);
      values.push_back(negative ? -value : value);
    }
    llvm::sort(values, [](const APInt &left, const APInt &right) { return left.slt(right); });
    values.erase(std::unique(values.begin(), values.end()), values.end());
    Location loc = op.getLoc();
    auto compare = [&](StringRef predicate, const APInt &value) -> Value {
      SmallString<80> text;
      value.toStringSigned(text);
      Value known = rewriter.create<sec::ConstIntOp>(loc, carrier, rewriter.getStringAttr(text));
      return rewriter.create<sec::IntCmpOp>(loc, rewriter.getI1Type(), rewriter.getStringAttr(predicate), adaptor.getValue(), known);
    };
    Value declared;
    for (size_t first = 0; first < values.size();) {
      size_t last = first;
      while (last + 1 < values.size() && values[last + 1] == values[last] + 1)
        ++last;
      Value member = compare(first == last ? "eq" : "ge", values[first]);
      if (first != last) {
        Value below = compare("le", values[last]);
        member = rewriter.create<arith::AndIOp>(loc, member, below);
      }
      declared = declared ? rewriter.create<arith::OrIOp>(loc, declared, member).getResult() : member;
      first = last + 1;
    }
    if (!declared)
      return failure();
    rewriter.replaceOp(op, declared);
    return success();
  }
};

// An integer conversion that Sema admitted without a Result has a known value
// inside the enum's semantic domain (enums.md § 12.2; layout.md § 14(4)): the
// enum value is that constant in the enum's carrier. Any other operand was
// tested before the conversion (sec-check-lowering-support) and is the value.
class EnumFromIntegerLowering : public OpConversionPattern<sec::EnumFromIntegerOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::EnumFromIntegerOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = cast<sec::EnumType>(op.getResult().getType());
    auto known = op.getValue().getDefiningOp<sec::ConstIntOp>();
    if (!isOrdinaryIntegerEnum(type))
      return failure();
    if (!known) {
      if (adaptor.getValue().getType() != type.getUnderlying())
        return failure();
      rewriter.replaceOp(op, adaptor.getValue());
      return success();
    }
    rewriter.replaceOpWithNewOp<sec::ConstIntOp>(op, type.getUnderlying(), known.getValue());
    return success();
  }
};

// The value of a string-backed enum is its string: admission was tested, and
// reading it back is the same descriptor.
template <typename Op>
class StringEnumConversionLowering : public OpConversionPattern<Op> {
public:
  using OpConversionPattern<Op>::OpConversionPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOp(op, adaptor.getValue());
    return success();
  }
};

class EnumToIntegerLowering : public OpConversionPattern<sec::EnumToIntegerOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::EnumToIntegerOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    IntegerType target = enumToIntegerTarget(op);
    if (!target)
      return failure();
    if (adaptor.getValue().getType() == target)
      rewriter.replaceOp(op, adaptor.getValue());
    else {
      auto replacement = rewriter.create<sec::NumericConvertExactOp>(
          op.getLoc(), target, adaptor.getValue());
      replacement->setAttr("sec.conversion_proof", op->getAttr("sec.conversion_proof"));
      rewriter.replaceOp(op, replacement.getResult());
    }
    return success();
  }
};

// Retain storage/call/CFG metadata while substituting only the resolved
// enum representation (lowering v7 sections 1–3; layout.md § 14).
// try over checked arithmetic maps the failure reason to core
// ArithmeticError (errorhandling.md § 3.4; operators.md § 27.4). The mapping
// stays in place for the checked-guard verification of
// sec-lower-checked-integers; here its result takes the enum's integer
// carrier and keeps each case value by name, which
// sec-lower-failure-endpoints selects from the reason code.
class ArithmeticErrorFromReasonLowering
    : public OpConversionPattern<sec::ArithmeticErrorFromReasonOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArithmeticErrorFromReasonOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = dyn_cast<sec::EnumType>(op.getResult().getType());
    if (!type || !isOrdinaryIntegerEnum(type))
      return rewriter.notifyMatchFailure(op, "requires an integer core::ArithmeticError");
    SmallVector<NamedAttribute> cases;
    for (Attribute attribute : type.getCases()) {
      auto member = cast<sec::EnumCaseAttr>(attribute);
      cases.push_back(rewriter.getNamedAttr(member.getName(), member.getValue()));
    }
    auto replacement = rewriter.create<sec::ArithmeticErrorFromReasonOp>(
        op.getLoc(), type.getUnderlying(), adaptor.getReason());
    replacement->setAttr("sec.arithmetic_error_cases", rewriter.getDictionaryAttr(cases));
    rewriter.replaceOp(op, replacement.getResult());
    return success();
  }
};

// A register field joins an enum to its carrier with a cast
// (sec-lower-registers); both sides are the carrier from here on.
class EnumStorageCastLowering : public OpConversionPattern<UnrealizedConversionCastOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(UnrealizedConversionCastOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (op.getNumOperands() != 1 || op.getNumResults() != 1 ||
        adaptor.getInputs()[0].getType() != getTypeConverter()->convertType(op.getResult(0).getType()))
      return failure();
    rewriter.replaceOp(op, adaptor.getInputs()[0]);
    return success();
  }
};

// The scalar kind of an integer enum's carrier, or null for any other type.
// Integer normalization needs the resolved carrier's signedness,
// independently of the enum's source name (layout.md § 14(6)).
StringAttr enumScalarKind(Type type) {
  // A constrained named enum is held as its enum's carrier.
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  auto enumeration = dyn_cast<sec::EnumType>(type);
  if (!enumeration || !isOrdinaryIntegerEnum(enumeration))
    return {};
  auto integer = cast<IntegerType>(enumeration.getUnderlying());
  return StringAttr::get(type.getContext(), (integer.isSigned() ? "int" : "uint") + std::to_string(integer.getWidth()));
}

class EnumTransportLowering : public ConversionPattern {
public:
  EnumTransportLowering(TypeConverter &converter, MLIRContext *context,
                        StringRef name)
      : ConversionPattern(converter, name, 1, context) {}
  LogicalResult matchAndRewrite(Operation *op, ArrayRef<Value> operands,
                                ConversionPatternRewriter &rewriter) const override {
    SmallVector<Type> types;
    if (failed(getTypeConverter()->convertTypes(op->getResultTypes(), types)))
      return failure();
    OperationState state(op->getLoc(), op->getName());
    state.addOperands(operands);
    state.addTypes(types);
    state.addAttributes(op->getAttrs());
    state.addSuccessors(op->getSuccessors());
    Operation *replacement = rewriter.create(state);
    if (auto declaration = dyn_cast<sec::StorageDeclareOp>(op)) {
      if (StringAttr kind = enumScalarKind(
              cast<sec::StorageType>(declaration.getStorage().getType()).getElementType()))
        replacement->setAttr("sec.scalar_kind", kind);
    }
    rewriter.replaceOp(op, replacement->getResults());
    return success();
  }
};

// Convert the complete CFG, including enum-valued match merge arguments,
// together with its signature (lowering v7 sections 1–3; enums.md § 14).
class EnumFunctionLowering : public OpConversionPattern<func::FuncOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(func::FuncOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    TypeConverter::SignatureConversion signature(op.getNumArguments());
    SmallVector<Type> results;
    if (failed(getTypeConverter()->convertSignatureArgs(
            op.getArgumentTypes(), signature)) ||
        failed(getTypeConverter()->convertTypes(op.getResultTypes(), results)))
      return failure();
    if (!op.getBody().empty() &&
        failed(rewriter.convertRegionTypes(&op.getBody(), *getTypeConverter(),
                                           &signature)))
      return failure();
    // The boundary of a bodiless (imported or extern) function keeps the
    // carrier's signedness for integer normalization.
    FunctionType source = op.isExternal() ? op.getFunctionType() : rewriter.getFunctionType({}, {});
    rewriter.modifyOpInPlace(op, [&] {
      for (auto [index, type] : llvm::enumerate(source.getInputs()))
        if (StringAttr kind = enumScalarKind(type))
          op.setArgAttr(index, "sec.scalar_kind", kind);
      for (auto [index, type] : llvm::enumerate(source.getResults()))
        if (StringAttr kind = enumScalarKind(type))
          op.setResultAttr(index, "sec.scalar_kind", kind);
      op.setType(FunctionType::get(rewriter.getContext(),
                                   signature.getConvertedTypes(), results));
    });
    return success();
  }
};

// Rewrites a static initializer tree so every enum case leaf is the case's
// integer value; the tree follows its semantic type (enums.md § 14).
Attribute resolveEnumLeaves(Type type, Attribute tree) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (auto enumType = dyn_cast<sec::EnumType>(type)) {
    auto leaf = dyn_cast<DictionaryAttr>(tree);
    auto name = leaf ? leaf.getAs<StringAttr>("enum") : StringAttr();
    if (!name || !hasEnumCarrier(enumType))
      return tree;
    Builder builder(tree.getContext());
    for (Attribute attribute : enumType.getCases())
      if (auto enumCase = dyn_cast<sec::EnumCaseAttr>(attribute); enumCase && enumCase.getName() == name)
        return isStringEnum(enumType)
                   ? Attribute(builder.getDictionaryAttr(builder.getNamedAttr("string", enumCase.getValue())))
                   : Attribute(enumCase.getValue());
    return tree;
  }
  // The payload of an active variant follows that variant's type.
  if (auto leaf = dyn_cast<DictionaryAttr>(tree); leaf && leaf.get("payload")) {
    auto name = leaf.getAs<StringAttr>("variant");
    Attribute payload = leaf.get("payload");
    if (auto result = dyn_cast<sec::ResultType>(type)) {
      payload = resolveEnumLeaves(name && name == "Ok" ? result.getSuccessType() : result.getErrorType(), payload);
    } else if (auto unionType = dyn_cast<sec::UnionType>(type)) {
      for (Attribute attribute : unionType.getVariants()) {
        auto variant = cast<sec::UnionVariantAttr>(attribute);
        if (variant.getName() != name)
          continue;
        if (variant.getPayload()) {
          payload = resolveEnumLeaves(variant.getPayload(), payload);
        } else if (auto items = dyn_cast<ArrayAttr>(payload); items && items.size() == variant.getFields().size()) {
          SmallVector<Attribute> resolved;
          for (auto [field, item] : llvm::zip(variant.getFields(), items))
            resolved.push_back(resolveEnumLeaves(cast<sec::UnionFieldAttr>(field).getType(), item));
          payload = ArrayAttr::get(tree.getContext(), resolved);
        }
      }
    }
    NamedAttrList fields(leaf);
    fields.set("payload", payload);
    return fields.getDictionary(tree.getContext());
  }
  auto items = dyn_cast<ArrayAttr>(tree);
  auto structType = dyn_cast<sec::StructType>(type);
  auto array = dyn_cast<sec::ArrayType>(type);
  if (!items || (!structType && !array) || (structType && structType.getFields().size() != items.size()))
    return tree;
  SmallVector<Attribute> resolved;
  for (auto [index, item] : llvm::enumerate(items))
    resolved.push_back(resolveEnumLeaves(
        array ? array.getElementType() : cast<sec::StructFieldAttr>(structType.getFields()[index]).getType(), item));
  return ArrayAttr::get(tree.getContext(), resolved);
}

// Gives every enum-carrying static its integer representation, together with
// its loads and stores.
void convertEnumStatics(ModuleOp module, const TypeConverter &converter) {
  module.walk([&](sec::StaticGlobalOp global) {
    Type converted = converter.convertType(global.getType());
    Attribute tree = global->getAttr("sec.static_initializer");
    if (!converted || converted == global.getType() || !tree)
      return;
    Attribute resolved = resolveEnumLeaves(global.getType(), tree);
    if (auto value = dyn_cast<StringAttr>(resolved)) {
      global.setInitial(value.getValue());
      global->removeAttr("sec.static_initializer");
    } else {
      global->setAttr("sec.static_initializer", resolved);
      if (global.getInitial() == "enum")
        global.setInitial("string");
    }
    global.setType(converted);
  });
}

// Erase ordinary integer enums after target resolution and before P5/P8
// storage/integer lowering, keeping all other package representation boundaries
// intact (lowering v7 sections 1–6; compiler_pipeline.md §§ 32–34).
struct LowerIntegerEnumsPass
    : sec::impl::SecLowerIntegerEnumsBase<LowerIntegerEnumsPass> {
  void runOnOperation() override {
    MLIRContext *context = &getContext();
    TypeConverter converter;
    converter.addConversion([](Type type) { return type; });
    // Enums nested in Result and union payloads take the same resolved
    // representation; the containers keep their identity until
    // sec-lower-tagged-values (layout.md §§ 14-16).
    sec::addScalarContainerConversions(converter, context);
    converter.addConversion([](sec::EnumType type) -> Type {
      return hasEnumCarrier(type) ? type.getUnderlying() : type;
    });
    converter.addConversion([&](sec::StorageType type) -> Type {
      return sec::StorageType::get(context, converter.convertType(type.getElementType()));
    });
    ConversionTarget target(*context);
    target.markUnknownOpDynamicallyLegal(
        [&](Operation *op) { return converter.isLegal(op); });
    target.addDynamicallyLegalOp<func::FuncOp>([&](func::FuncOp op) {
      return converter.isSignatureLegal(op.getFunctionType()) &&
             converter.isLegal(&op.getBody());
    });
    target.addDynamicallyLegalOp<sec::EnumConstantOp>([](sec::EnumConstantOp op) {
      return !hasEnumCarrier(cast<sec::EnumType>(op.getResult().getType()));
    });
    target.addIllegalOp<sec::EnumIsDeclaredOp, sec::EnumFromStringOp, sec::EnumToStringOp>();
    // Missing proof or unsupported representation is named before conversion.
    bool unsupported = false;
    getOperation().walk([&](sec::EnumToIntegerOp op) {
      if (!enumToIntegerTarget(op) &&
          isOrdinaryIntegerEnum(cast<sec::EnumType>(op.getValue().getType()))) {
        op.emitError() << "the Sec MLIR -> LLVM track does not lower "
                          "'sec.enum.to_integer' to "
                       << op.getResult().getType()
                       << " (missing exactness contract or unsupported representation) yet";
        unsupported = true;
      }
    });
    if (unsupported)
      return signalPassFailure();
    RewritePatternSet patterns(context);
    patterns.add<EnumConstantLowering, EnumCompareLowering, EnumFunctionLowering,
                 EnumToIntegerLowering, EnumFromIntegerLowering, EnumIsDeclaredLowering, EnumStorageCastLowering,
                 StringEnumConversionLowering<sec::EnumFromStringOp>, StringEnumConversionLowering<sec::EnumToStringOp>, ArithmeticErrorFromReasonLowering>(converter, context);
    populateCallOpTypeConversionPattern(patterns, converter);
    populateReturnOpTypeConversionPattern(patterns, converter);
    for (StringRef name : {sec::StorageDeclareOp::getOperationName(),
                           sec::StorageInitOp::getOperationName(),
                           sec::StorageLoadOp::getOperationName(),
                           sec::StorageStoreOp::getOperationName(),
                           sec::StorageInitEmptyOp::getOperationName(),
                           sec::StorageIsEmptyOp::getOperationName(),
                           sec::StaticLoadOp::getOperationName(),
                           sec::StaticStoreOp::getOperationName(),
                           sec::CallDirectOp::getOperationName(),
                           sec::CallForeignOp::getOperationName(),
                           cf::BranchOp::getOperationName(),
                           cf::CondBranchOp::getOperationName(),
                           sec::ResultOkOp::getOperationName(),
                           sec::ResultErrOp::getOperationName(),
                           sec::ResultIsErrOp::getOperationName(),
                           sec::ResultUnwrapOkOp::getOperationName(),
                           sec::ResultUnwrapErrOp::getOperationName(),
                           sec::UnionConstructOp::getOperationName(),
                           sec::UnionIsVariantOp::getOperationName(),
                           sec::UnionUnwrapPayloadOp::getOperationName(),
                           sec::UnionUnwrapFieldOp::getOperationName(),
                           // Struct and fixed-array values carry enum fields
                           // and elements as their integer carrier.
                           sec::StructConstructOp::getOperationName(),
                           sec::ForeignUnionConstructOp::getOperationName(),
                           sec::StructExtractOp::getOperationName(),
                           sec::StructReplaceFieldOp::getOperationName(),
                           sec::StructSpreadFieldsOp::getOperationName(),
                           // Preserve the checked nominal array wrapper while
                           // recursively resolving its enum element carrier
                           // (P22 sections 14,16; layout.md sections 14,18).
                           sec::NamedConvertOp::getOperationName(),
                           sec::ArrayConstructOp::getOperationName(),
                           sec::ArrayFillOp::getOperationName(),
                           sec::ArrayLenOp::getOperationName(),
                           sec::ArrayIndexInBoundsOp::getOperationName(),
                           sec::ArrayExtractOp::getOperationName(),
                           // P24-46: schema-20 storage Places and their
                           // representation operations carry the carrier too.
                           sec::PlaceStorageOp::getOperationName(),
                           sec::PlaceArrayIndexInBoundsOp::getOperationName(),
                           sec::ReprProjectFieldOp::getOperationName(),
                           sec::ReprProjectElementOp::getOperationName(),
                           sec::ReprProjectVariantOp::getOperationName(),
                           sec::ReprLoadValidatedOp::getOperationName(),
                           sec::ReprStoreValidatedOp::getOperationName(),
                           sec::ArrayReplaceOp::getOperationName(),
                           // Raw access to an enum-carrying pointee moves the
                           // carrier; storage.address follows its storage.
                           sec::StorageAddressOp::getOperationName(),
                           sec::RawPtrReadOp::getOperationName(),
                           sec::RawPtrWriteOp::getOperationName(),
                           sec::VolatileWriteOp::getOperationName(),
                           sec::LoweredAtomicOp::getOperationName(),
                           // A try materialization's StringError carries
                           // the AllocationError and FormatError enums.
                           sec::StringMaterializeOp::getOperationName(),
                           // Owned Arena creation and New yield an AllocationError.
                           sec::ArenaCreateOwnedFixedOp::getOperationName(),
                           sec::ArenaCreateGrowableOp::getOperationName(),
                           sec::ArenaNewOp::getOperationName(),
                           // The dynamic-epoch reference of a native New and
                           // its uses carry an enum referent as its carrier.
                           sec::PlaceValueOp::getOperationName(),
                           sec::PlaceReadOp::getOperationName(),
                           sec::PlaceWriteOp::getOperationName(),
                           sec::PlaceDerefOp::getOperationName(),
                           sec::PlaceFieldOp::getOperationName(),
                           sec::PlaceArrayElementOp::getOperationName(),
                           sec::LoweredTypedAddressOp::getOperationName(), sec::LoweredRebaseReferenceOp::getOperationName(),
                           sec::RefIsValidOp::getOperationName()})
      patterns.add<EnumTransportLowering>(converter, context, name);
    if (failed(applyPartialConversion(getOperation(), target, std::move(patterns))))
      return signalPassFailure();
    convertEnumStatics(getOperation(), converter);
    sec::convertLayoutTableTypes(getOperation(), converter);
  }
};
} // namespace
