// Consistency checks for carried negative capacity evidence, never fit proofs.
// Rules: rules/memory/arena.md section 114A(3),(8),(11);
// rules/mlir/dialect-versions/sec_mlir_dialect_v15.md section 10.
#ifndef SEC_ANALYSIS_ARENADEMANDWITNESS_H
#define SEC_ANALYSIS_ARENADEMANDWITNESS_H

#include "mlir/IR/BuiltinAttributes.h"
#include "mlir/IR/Operation.h"
#include "llvm/ADT/STLExtras.h"
#include <tuple>

namespace sec {
// arenaDemandDecimal recognizes nonnegative arbitrary-precision byte counts.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v15.md section 10.
inline bool arenaDemandDecimal(mlir::Attribute attribute) {
  auto text = mlir::dyn_cast_or_null<mlir::StringAttr>(attribute);
  return text && !text.getValue().empty() && llvm::all_of(text.getValue(), [](char c) { return c >= '0' && c <= '9'; });
}

// compareArenaDemandDecimal compares validated decimal strings without host
// integer overflow, including noncanonical leading zeroes.
// Rules: rules/memory/arena.md section 114A(3); dialect v15 section 10.
inline int compareArenaDemandDecimal(mlir::StringAttr left, mlir::StringAttr right) {
  auto a = left.getValue().ltrim('0');
  auto b = right.getValue().ltrim('0');
  if (a.size() != b.size()) return a.size() < b.size() ? -1 : 1;
  return a.compare(b);
}

// verifyArenaDemandWitness checks carried payload floors and source witnesses.
// It never reconstructs source reachability or turns an upper bound into proof.
// Rules: rules/memory/arena.md section 114A(3),(8),(11); dialect v15 section 10.
inline mlir::LogicalResult verifyArenaDemandWitness(mlir::Operation *function, mlir::DictionaryAttr fields) {
  auto payload = fields.get("proven_payload_bytes");
  auto witnesses = fields.get("allocation_sites");
  if (!payload && !witnesses) return mlir::success();
  auto capacity = fields.get("capacity_bytes");
  auto bound = fields.get("bytes");
  auto sites = mlir::dyn_cast_or_null<mlir::ArrayAttr>(witnesses);
  if (!arenaDemandDecimal(payload) || !arenaDemandDecimal(capacity) ||
      (bound && !arenaDemandDecimal(bound)) || !sites || sites.empty()) {
    function->emitError("Arena proven payload needs decimal capacity and nonempty allocation sites");
    return mlir::failure();
  }
  auto floor = mlir::cast<mlir::StringAttr>(payload);
  if (compareArenaDemandDecimal(floor, mlir::cast<mlir::StringAttr>(capacity)) <= 0 ||
      (bound && compareArenaDemandDecimal(floor, mlir::cast<mlir::StringAttr>(bound)) > 0)) {
    function->emitError("Arena proven payload must exceed capacity and fit any demand upper bound");
    return mlir::failure();
  }
  llvm::SmallVector<std::tuple<llvm::StringRef, int64_t, int64_t>> seen;
  for (auto entry : sites) {
    auto site = mlir::dyn_cast<mlir::DictionaryAttr>(entry);
    auto file = site ? site.getAs<mlir::StringAttr>("file") : mlir::StringAttr();
    auto line = site ? site.getAs<mlir::IntegerAttr>("line") : mlir::IntegerAttr();
    auto column = site ? site.getAs<mlir::IntegerAttr>("column") : mlir::IntegerAttr();
    if (!file || !line || !column || !line.getType().isInteger(64) || !column.getType().isInteger(64) || line.getInt() <= 0 || column.getInt() <= 0) {
      function->emitError("Arena allocation witnesses need file and positive i64 line/column");
      return mlir::failure();
    }
    auto key = std::make_tuple(file.getValue(), line.getInt(), column.getInt());
    if (llvm::is_contained(seen, key)) {
      function->emitError("Arena allocation witnesses must have distinct source positions");
      return mlir::failure();
    }
    seen.push_back(key);
  }
  return mlir::success();
}
} // namespace sec
#endif
