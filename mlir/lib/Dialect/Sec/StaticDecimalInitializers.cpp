#include "StaticDecimalInitializers.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/IR/BuiltinAttributes.h"
#include "mlir/IR/BuiltinTypes.h"
#include "mlir/IR/Operation.h"
#include "llvm/ADT/APInt.h"
#include "llvm/ADT/STLExtras.h"
using namespace mlir;

// Identify the canonical coefficient width without changing the nominal global
// type (semantic_ir.md §§7,28; layout.md §19).
unsigned sec::staticDecimalBits(Type type) {
  for (;;) {
    if (auto named = dyn_cast<sec::NamedType>(type)) {
      type = named.getBase();
      continue;
    }
    if (auto distinct = dyn_cast<sec::DistinctType>(type)) {
      type = distinct.getBase();
      continue;
    }
    return isa<sec::DecimalType>(type) ? 64 : isa<sec::Decimal128Type>(type) ? 128 : 0;
  }
}

// Check the exact typed pair, including the asymmetric signed minimum, before
// any APInt narrowing. No decimal parsing through floating-point or scale powers.
// Rules: sec_mlir_dialect.md §44(3); layout.md §19; compile_time_evaluation.md §32.
LogicalResult sec::verifyStaticDecimalPair(Operation *op, Attribute value,
                                           unsigned width) {
  auto outer = dyn_cast_or_null<DictionaryAttr>(value);
  auto pair = outer ? outer.getAs<DictionaryAttr>("decimal") : DictionaryAttr{};
  auto coefficient = pair ? pair.getAs<StringAttr>("coefficient") : StringAttr{};
  auto scale = pair ? pair.getAs<IntegerAttr>("scale") : IntegerAttr{};
  if (!outer || outer.size() != 1 || !pair || pair.size() != 2 || !coefficient ||
      !scale || !scale.getType().isSignlessInteger(32))
    return op->emitOpError("decimal static requires exactly {decimal = {coefficient = string, scale = signed-value : i32}}");
  StringRef digits = coefficient.getValue();
  bool negative = digits.consume_front("-");
  if (digits.empty() || !llvm::all_of(digits, [](char c) { return c >= '0' && c <= '9'; }) ||
      (digits.size() > 1 && digits.front() == '0') || (negative && digits == "0"))
    return op->emitOpError("decimal static coefficient must be a canonical signed decimal integer");
  APInt magnitude(std::max(1u, APInt::getBitsNeeded(digits, 10)), digits, 10);
  unsigned active = magnitude.getActiveBits();
  if (!width || (negative ? !(active < width || (active == width && magnitude.isPowerOf2()))
                          : active >= width))
    return op->emitOpError("decimal static coefficient exceeds its signed carrier width");
  return success();
}

LogicalResult sec::verifyStaticDecimalInitializer(Operation *op, Type type,
                                                   Attribute value) {
  return verifyStaticDecimalPair(op, value, staticDecimalBits(type));
}
