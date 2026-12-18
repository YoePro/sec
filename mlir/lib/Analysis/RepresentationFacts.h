#ifndef SEC_ANALYSIS_REPRESENTATIONFACTS_H
#define SEC_ANALYSIS_REPRESENTATIONFACTS_H

#include "sec/Dialect/Sec/SecOps.h"

namespace sec::detail {
using namespace mlir;

// A Place derived from a storage root `place` that only projects or reads:
// nothing through it can replace the whole stored value.
inline bool projectsOrReadsOnly(Value place) {
  return llvm::all_of(place.getUsers(), [](Operation *user) {
    if (isa<PlaceFieldOp, PlaceArrayElementOp, PlaceUnionPayloadOp, ReprProjectFieldOp, ReprProjectElementOp,
            ReprProjectVariantOp>(user))
      return true;
    return isa<PlaceArrayIndexInBoundsOp, PlaceReadOp, ReprLoadValidatedOp, RefBorrowSharedOp>(user);
  });
}

// testedValueOf reports whether `tested` is the value currently stored at
// the Place `base`, so an active-variant test of `tested` proves the variant
// of `base` (package24 § 38):
//   - `tested` is read straight from `base` (sec.place.read or
//     sec.repr.load_validated);
//   - `base` is the read-only sec.place.value root over the immutable SSA
//     value `tested`;
//   - `base` is sec.place.storage over storage `s`, `tested` is a
//     sec.storage.load of `s`, and the whole value of `s` is never replaced:
//     `s` has one initialization and no store, and each Place over it only
//     projects, reads or shares.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 37-38, 43.
inline bool testedValueOf(Value tested, Value base) {
  Operation *producer = tested.getDefiningOp();
  if (auto read = dyn_cast_or_null<PlaceReadOp>(producer))
    return read.getPlace() == base;
  if (auto load = dyn_cast_or_null<ReprLoadValidatedOp>(producer))
    return load.getPlace() == base;
  Operation *root = base.getDefiningOp();
  if (auto value = dyn_cast_or_null<PlaceValueOp>(root))
    return value.getValue() == tested;
  auto storage = dyn_cast_or_null<PlaceStorageOp>(root);
  auto load = dyn_cast_or_null<StorageLoadOp>(producer);
  if (!storage || !load || load.getStorage() != storage.getStorage())
    return false;
  unsigned inits = 0;
  for (Operation *user : storage.getStorage().getUsers()) {
    if (isa<StorageInitOp>(user))
      ++inits;
    else if (auto place = dyn_cast<PlaceStorageOp>(user)) {
      if (!projectsOrReadsOnly(place.getPlace()))
        return false;
    } else if (!isa<StorageLoadOp>(user))
      return false;
  }
  return inits == 1;
}

} // namespace sec::detail

#endif // SEC_ANALYSIS_REPRESENTATIONFACTS_H
