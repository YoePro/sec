// Give a detached register[N] value its exact stored bytes: ceil(N/8) bytes in
// the declared byte order, alignment 1, unused high bits zero. The value
// becomes the fixed array !sec.array<ui8, "k">, which every later pass already
// places, passes and stores without padding; field reads and writes become
// shifts and masks over the logical N-bit value.
// Rules:
//   - rules/memory/layout.md — § 17(6)–(8)
//   - rules/declarations/registers.md — §§ 7–8, 12.3
//   - rules/mlir/sec_mlir_dialect.md — v11.41.1a, v11.41.2 (MD-110, MD-114)

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/AttrTypeSubElements.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "sec/Dialect/Sec/TypeTraversal.h"
#include "Registers.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERREGISTERS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

bool isSignedInteger(Type type) { return isa<sec::IntType>(type) || type.isSignedInteger(); }

// Name the storage of a replaced type everywhere it occurs, the layout table
// included, and drop the casts that joined a value to its storage.
void replaceTypes(ModuleOp module, AttrTypeReplacer &replacer) {
  module.walk([&](Operation *op) {
    replacer.replaceElementsIn(op, /*replaceAttrs=*/true, /*replaceLocs=*/false, /*replaceTypes=*/true);
  });
  SmallVector<UnrealizedConversionCastOp> casts;
  module.walk([&](UnrealizedConversionCastOp cast) { casts.push_back(cast); });
  for (UnrealizedConversionCastOp cast : casts)
    if (cast.getNumOperands() == 1 && cast.getOperand(0).getType() == cast.getResult(0).getType()) {
      cast.getResult(0).replaceAllUsesWith(cast.getOperand(0));
      cast.erase();
    }
}

// A bit-backed enum of N bits is stored as its smallest unsigned integer of
// 8..256 bits holding N bits; every member and case keeps its value, so it is
// the integer enum over that carrier from here on.
// Rules: rules/memory/layout.md — § 14(3a); rules/declarations/enums.md — § 10.
IntegerType enumStorage(sec::EnumType type) {
  unsigned width = 8;
  while (width < type.getBitWidth())
    width *= 2;
  return IntegerType::get(type.getContext(), width, IntegerType::Unsigned);
}

void storeBitEnums(ModuleOp module) {
  AttrTypeReplacer replacer;
  replacer.addReplacement([&](sec::EnumType type) -> std::optional<Type> {
    if (type.getRepresentation().getValue() != "bit-backed")
      return std::nullopt;
    return sec::EnumType::get(type.getContext(), type.getIdentity(), enumStorage(type),
                              StringAttr::get(type.getContext(), "integer"), 0, type.getCases());
  });
  replaceTypes(module, replacer);
}

class Rewriter {
public:
  explicit Rewriter(ModuleOp module) : module(module), builder(module.getContext()) {
    if (auto table = module->getAttrOfType<ArrayAttr>("sec.registers"))
      for (Attribute entry : table)
        if (auto definition = dyn_cast<sec::RegisterDefAttr>(entry))
          definitions[definition.getIdentity().getValue()] = definition;
    auto endianness = module->getAttrOfType<StringAttr>("sec.target_endianness");
    bigTarget = endianness && endianness.getValue() == "big";
    replacer.addReplacement([this](sec::RegisterType type) -> std::optional<Type> {
      auto definition = definitions.lookup(type.getIdentity().getValue());
      return definition ? Type(storageOf(definition)) : Type(type);
    });
  }

  void run() {
    SmallVector<Operation *> operations;
    module.walk([&](Operation *op) {
      if (isa<sec::RegisterExtractOp, sec::RegisterUpdateOp, sec::RegisterFromBitsOp, sec::RegisterToBitsOp, sec::RegisterFitsBitsOp>(op))
        operations.push_back(op);
    });
    for (Operation *op : operations) {
      loc = op->getLoc();
      builder.setInsertionPoint(op);
      Value result;
      if (auto extract = dyn_cast<sec::RegisterExtractOp>(op)) {
        auto [offset, width] = slice(op);
        Value bits = load(extract.getSource());
        result = fromCarrier(truncate(shiftRight(bits, offset), width), extract.getType());
      } else if (auto update = dyn_cast<sec::RegisterUpdateOp>(op)) {
        auto [offset, width] = slice(op);
        Value bits = load(update.getSource());
        auto type = cast<IntegerType>(bits.getType());
        llvm::APInt mask = llvm::APInt::getBitsSet(type.getWidth(), offset, offset + width);
        Value kept = builder.create<LLVM::AndOp>(loc, bits, constant(type, ~mask));
        Value field = extend(toCarrier(update.getReplacement(), width), type, false);
        if (offset != 0)
          field = builder.create<LLVM::ShlOp>(loc, field, constant(type, llvm::APInt(type.getWidth(), offset)));
        result = store(builder.create<LLVM::OrOp>(loc, kept, field), update.getType());
      } else if (auto fromBits = dyn_cast<sec::RegisterFromBitsOp>(op)) {
        // The verified fit proof makes the low N bits the whole value.
        auto type = builder.getIntegerType(definitionOf(fromBits.getType()).getWidth());
        result = store(carrier(fromBits.getValue(), type, isSignedInteger(fromBits.getValue().getType())), fromBits.getType());
      } else if (auto toBits = dyn_cast<sec::RegisterToBitsOp>(op)) {
        result = carrier(load(toBits.getValue()), toBits.getType(), isSignedInteger(toBits.getType()));
      } else {
        result = fits(cast<sec::RegisterFitsBitsOp>(op));
      }
      op->getResult(0).replaceAllUsesWith(result);
      op->erase();
    }
    retype();
  }

private:
  sec::RegisterDefAttr definitionOf(Type type) {
    return definitions.lookup(cast<sec::RegisterType>(type).getIdentity().getValue());
  }

  sec::ArrayType storageOf(sec::RegisterDefAttr definition) {
    MLIRContext *context = module.getContext();
    return sec::ArrayType::get(context, IntegerType::get(context, 8, IntegerType::Unsigned),
                               StringAttr::get(context, llvm::Twine((definition.getWidth() + 7) / 8)));
  }

  // The verified field path as one slice of the outer register's bits; a
  // nested register counts from its own bit 0 (registers.md § 10).
  std::pair<unsigned, unsigned> slice(Operation *op) {
    sec::RegisterDefAttr definition = definitionOf(op->getOperand(0).getType());
    unsigned offset = 0, width = definition.getWidth();
    for (Attribute step : op->getAttrOfType<ArrayAttr>("sec.field_path")) {
      auto field = cast<sec::RegisterFieldAttr>(definition.getFields()[cast<IntegerAttr>(step).getInt()]);
      offset += field.getOffset();
      width = field.getWidth();
      if (isa<sec::RegisterType>(field.getType()))
        definition = definitionOf(field.getType());
    }
    return {offset, width};
  }

  Value constant(IntegerType type, llvm::APInt value) {
    return builder.create<LLVM::ConstantOp>(loc, type, builder.getIntegerAttr(type, value));
  }

  Value extend(Value value, IntegerType type, bool isSigned) {
    unsigned from = cast<IntegerType>(value.getType()).getWidth();
    if (from == type.getWidth())
      return value;
    return isSigned ? Value(builder.create<LLVM::SExtOp>(loc, type, value)) : Value(builder.create<LLVM::ZExtOp>(loc, type, value));
  }

  Value truncate(Value value, unsigned width) {
    if (cast<IntegerType>(value.getType()).getWidth() == width)
      return value;
    return builder.create<LLVM::TruncOp>(loc, builder.getIntegerType(width), value);
  }

  Value shiftRight(Value value, unsigned amount) {
    auto type = cast<IntegerType>(value.getType());
    return amount == 0 ? value : Value(builder.create<LLVM::LShrOp>(loc, value, constant(type, llvm::APInt(type.getWidth(), amount))));
  }

  // An integer between its semantic type and a signless carrier.
  Value carrier(Value value, Type type, bool isSigned) {
    return value.getType() == type ? value : Value(builder.create<sec::LoweredIntCarrierOp>(loc, type, value, isSigned));
  }

  // One field between its declared type and its exact bits.
  Value fromCarrier(Value bits, Type type) {
    if (isa<sec::RegisterType>(type))
      return store(bits, type);
    if (type.isSignlessInteger(1))
      return bits;
    if (auto enumeration = dyn_cast<sec::EnumType>(type)) {
      auto underlying = enumStorage(enumeration);
      return builder.create<UnrealizedConversionCastOp>(loc, type, carrier(bits, underlying, false)).getResult(0);
    }
    return carrier(bits, type, false);
  }

  Value toCarrier(Value value, unsigned width) {
    if (isa<sec::RegisterType>(value.getType()))
      return load(value);
    if (auto enumeration = dyn_cast<sec::EnumType>(value.getType()))
      value = builder.create<UnrealizedConversionCastOp>(loc, enumStorage(enumeration), value).getResult(0);
    return carrier(value, builder.getIntegerType(width), false);
  }

  unsigned position(unsigned index, unsigned bytes, sec::RegisterDefAttr definition) {
    bool big = definition.getByteOrder() ? definition.getByteOrder().getValue() == "big-endian" : bigTarget;
    return 8 * (big ? bytes - 1 - index : index);
  }

  // The logical N-bit value of the stored bytes.
  Value load(Value value) {
    sec::RegisterDefAttr definition = definitionOf(value.getType());
    sec::ArrayType storage = storageOf(definition);
    unsigned bytes = (definition.getWidth() + 7) / 8;
    auto whole = builder.getIntegerType(8 * bytes);
    auto index = IntegerType::get(builder.getContext(), 32, IntegerType::Signed);
    Value stored = builder.create<UnrealizedConversionCastOp>(loc, storage, value).getResult(0), bits;
    for (unsigned byte = 0; byte < bytes; ++byte) {
      Value at = builder.create<sec::ConstIntOp>(loc, index, builder.getStringAttr(llvm::Twine(byte)));
      Value part = builder.create<sec::ArrayExtractOp>(loc, storage.getElementType(), "proven-safe", "constant", "copy-trivial", stored, at);
      part = extend(carrier(part, builder.getI8Type(), false), whole, false);
      if (unsigned shift = position(byte, bytes, definition))
        part = builder.create<LLVM::ShlOp>(loc, part, constant(whole, llvm::APInt(whole.getWidth(), shift)));
      bits = bits ? Value(builder.create<LLVM::OrOp>(loc, bits, part)) : part;
    }
    return truncate(bits, definition.getWidth());
  }

  // The stored bytes of a logical N-bit value; unused high bits are zero.
  Value store(Value bits, Type type) {
    sec::RegisterDefAttr definition = definitionOf(type);
    unsigned bytes = (definition.getWidth() + 7) / 8;
    bits = extend(bits, builder.getIntegerType(8 * bytes), false);
    SmallVector<Value> parts;
    for (unsigned byte = 0; byte < bytes; ++byte)
      parts.push_back(carrier(truncate(shiftRight(bits, position(byte, bytes, definition)), 8),
                              IntegerType::get(builder.getContext(), 8, IntegerType::Unsigned), false));
    auto all = [&](StringRef text) { return builder.getArrayAttr(SmallVector<Attribute>(bytes, builder.getStringAttr(text))); };
    Value stored = builder.create<sec::ArrayConstructOp>(loc, storageOf(definition), all("element"), all("1"), all("construct-direct"), parts);
    return builder.create<UnrealizedConversionCastOp>(loc, type, stored).getResult(0);
  }

  // Bit-pattern representability of a runtime integer (registers.md § 12.3).
  Value fits(sec::RegisterFitsBitsOp op) {
    unsigned width = definitionOf(op.getRegisterType()).getWidth();
    Type source = op.getValue().getType();
    unsigned from = isa<IntegerType>(source) ? cast<IntegerType>(source).getWidth()
                                             : DataLayout::closest(op).getTypeSizeInBits(IndexType::get(op.getContext())).getFixedValue();
    if (from <= width)
      return constant(builder.getI1Type(), llvm::APInt(1, 1));
    auto type = builder.getIntegerType(from);
    Value value = carrier(op.getValue(), type, false);
    Value fits = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ule, value, constant(type, llvm::APInt::getLowBitsSet(from, width)));
    if (!isSignedInteger(source))
      return fits;
    Value low = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::sge, value, constant(type, llvm::APInt::getSignedMinValue(width).sext(from)));
    Value negative = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::slt, value, constant(type, llvm::APInt(from, 0)));
    return builder.create<LLVM::OrOp>(loc, fits, builder.create<LLVM::AndOp>(loc, negative, low));
  }

  // Every remaining register value, signature and type attribute names its
  // stored bytes, and each register layout record becomes the array's.
  void retype() {
    MLIRContext *context = module.getContext();
    SmallVector<NamedAttribute> entries;
    for (NamedAttribute entry : module->getAttrOfType<DictionaryAttr>("sec.layouts")) {
      NamedAttrList facts(cast<DictionaryAttr>(entry.getValue()));
      if (isa<sec::RegisterType>(cast<TypeAttr>(facts.get("type")).getValue())) {
        facts.set("kind", StringAttr::get(context, "array"));
        facts.set("element_count", facts.get("size"));
        facts.set("element_stride", IntegerAttr::get(IntegerType::get(context, 64), 1));
      }
      entries.push_back(NamedAttribute(entry.getName(), facts.getDictionary(context)));
    }
    module->setAttr("sec.layouts", DictionaryAttr::get(context, entries));
    module->removeAttr("sec.registers");
    replaceTypes(module, replacer);
  }

  ModuleOp module;
  OpBuilder builder;
  AttrTypeReplacer replacer;
  llvm::StringMap<sec::RegisterDefAttr> definitions;
  bool bigTarget = false;
  Location loc = UnknownLoc::get(module.getContext());
};

struct LowerRegistersPass : sec::impl::SecLowerRegistersBase<LowerRegistersPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    if (sec::hasRegisterStorage(module))
      Rewriter(module).run();
    storeBitEnums(module);
  }
};

} // namespace

// Registers have storage when the module defines them, records its layouts and
// names no hardware instance: only detached values are ordinary storage
// (MD-077 § 19).
bool sec::hasRegisterStorage(ModuleOp module) {
  if (!module->getAttrOfType<ArrayAttr>("sec.registers") || !module->getAttrOfType<DictionaryAttr>("sec.layouts"))
    return false;
  bool hardware = false;
  module.walk([&](Operation *op) {
    hardware = hardware || isa<sec::HwBindingOp>(op) ||
               bool(sec::findOperationType(op, [](Type type) { return isa<sec::HardwareInstanceType>(type); }));
  });
  return !hardware;
}
