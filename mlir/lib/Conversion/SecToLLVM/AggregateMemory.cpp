// Move large aggregates as memory instead of as one LLVM value.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md -- § 24;
// rules/memory/layout.md -- § 12; rules/platform/volatile.md -- § 33.
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "mlir/Interfaces/SideEffectInterfaces.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERAGGREGATEMEMORY
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {
// Instruction selection splits an aggregate value into its scalars, so its
// time grows with the size and fails above 65535 parts.
constexpr uint64_t kLargestValueBytes = 256;

class AggregateMemory {
public:
  explicit AggregateMemory(LLVM::LLVMFuncOp function)
      : function(function), layout(DataLayout::closest(function)), builder(function.getContext()) {}

  // Reading a large field out of a larger value makes a load of that field,
  // which is moved as memory in turn; each round reaches one level deeper.
  void run() {
    while (round())
      ;
  }

private:
  // Moves the large values there are now; true when it made a new large load.
  bool round() {
    bool nested = false;
    slots.clear();
    copies.clear();
    SmallVector<LLVM::StoreOp> stores;
    SmallVector<LLVM::LoadOp> loads;
    function.walk([&](Operation *operation) {
      if (auto store = dyn_cast<LLVM::StoreOp>(operation); store && ordinary(store) && large(store.getValue().getType()))
        stores.push_back(store);
      if (auto load = dyn_cast<LLVM::LoadOp>(operation); load && ordinary(load) && large(load.getType()))
        loads.push_back(load);
    });
    // A load that only one store takes is one copy, when nothing writes
    // between them. Every other load keeps its value in a slot of its own.
    for (LLVM::LoadOp load : loads) {
      if (load->use_empty())
        continue;
      auto store = load->hasOneUse() ? dyn_cast<LLVM::StoreOp>(*load->user_begin()) : LLVM::StoreOp();
      if (!store || store.getAddr() == load.getResult() || !ordinary(store) || writesBetween(load, store))
        slots[load.getResult()] = copyToSlot(load);
    }
    for (LLVM::StoreOp store : stores) {
      builder.setInsertionPoint(store);
      if (materialize(store.getLoc(), store.getValue(), store.getAddr(), aligned(store, store.getValue().getType())))
        store.erase();
    }
    for (LLVM::LoadOp load : loads) {
      Value slot = slots.lookup(load.getResult());
      if (!slot)
        continue;
      for (Operation *user : llvm::make_early_inc_range(load->getUsers())) {
        auto extract = dyn_cast<LLVM::ExtractValueOp>(user);
        if (!extract)
          continue;
        builder.setInsertionPoint(extract);
        Value address = elementAddress(extract.getLoc(), slot, load.getType(), extract.getPosition());
        nested |= large(extract.getType());
        extract.replaceAllUsesWith(builder.create<LLVM::LoadOp>(extract.getLoc(), extract.getType(), address).getResult());
        extract.erase();
      }
    }
    eraseUnused();
    for (LLVM::MemcpyOp copy : copies)
      forward(copy);
    return nested;
  }

  template <typename Access> static bool ordinary(Access access) {
    return !access.getVolatile_() && access.getOrdering() == LLVM::AtomicOrdering::not_atomic;
  }

  // Whether the access promises the alignment its type needs, so that its
  // parts may promise theirs.
  template <typename Access> bool aligned(Access access, Type type) {
    auto alignment = access.getAlignment();
    return !alignment || *alignment >= layout.getTypeABIAlignment(type);
  }

  bool large(Type type) {
    return isa<LLVM::LLVMArrayType, LLVM::LLVMStructType>(type) && layout.getTypeSize(type).getFixedValue() > kLargestValueBytes;
  }

  static bool writes(Operation *operation) {
    return !isMemoryEffectFree(operation) && !hasSingleEffect<MemoryEffects::Read>(operation);
  }

  static bool writesBetween(Operation *first, Operation *last) {
    if (first->getBlock() != last->getBlock())
      return true;
    for (Operation *next = first->getNextNode(); next && next != last; next = next->getNextNode())
      if (writes(next))
        return true;
    return false;
  }

  Value length(Location location, Type type) {
    unsigned bits = layout.getTypeSizeInBits(LLVM::LLVMPointerType::get(type.getContext())).getFixedValue();
    return builder.create<LLVM::ConstantOp>(location, builder.getIntegerType(bits), layout.getTypeSize(type).getFixedValue());
  }

  Value elementAddress(Location location, Value base, Type type, ArrayRef<int64_t> position) {
    SmallVector<LLVM::GEPArg> path{0};
    for (int64_t index : position)
      path.push_back(static_cast<int32_t>(index));
    return builder.create<LLVM::GEPOp>(location, base.getType(), type, base, path);
  }

  static Value root(Value address) {
    while (auto step = address.getDefiningOp<LLVM::GEPOp>())
      address = step.getBase();
    return address;
  }

  // memcpy where the two objects are known to be distinct, memmove otherwise.
  // Readers may take the source of a copy itself only where it is aligned.
  void copy(Location location, Value to, Value from, Type type, bool readable) {
    Value target = root(to), source = root(from), bytes = length(location, type);
    auto known = [](Value value) { return isa<BlockArgument>(value) || isa_and_nonnull<LLVM::AllocaOp, LLVM::AddressOfOp>(value.getDefiningOp()); };
    bool distinct = target != source && known(target) && known(source) &&
                    (target.getDefiningOp<LLVM::AllocaOp>() || source.getDefiningOp<LLVM::AllocaOp>());
    if (!distinct) {
      builder.create<LLVM::MemmoveOp>(location, to, from, bytes, false);
      return;
    }
    auto made = builder.create<LLVM::MemcpyOp>(location, to, from, bytes, false);
    if (readable)
      copies.push_back(made);
  }

  Value slot(Location location, Type type) {
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToStart(&function.getBody().front());
    Value one = builder.create<LLVM::ConstantOp>(location, builder.getI64Type(), 1);
    return builder.create<LLVM::AllocaOp>(location, LLVM::LLVMPointerType::get(type.getContext()), type, one,
                                          layout.getTypeABIAlignment(type));
  }

  Value copyToSlot(LLVM::LoadOp load) {
    Value address = slot(load.getLoc(), load.getType());
    builder.setInsertionPoint(load);
    copy(load.getLoc(), address, load.getAddr(), load.getType(), aligned(load, load.getType()));
    return address;
  }

  static bool isZero(Value value) {
    if (value.getDefiningOp<LLVM::ZeroOp>())
      return true;
    auto constant = value.getDefiningOp<LLVM::ConstantOp>();
    auto splat = constant ? dyn_cast<SplatElementsAttr>(constant.getValue()) : SplatElementsAttr();
    if (!splat)
      return false;
    if (auto integers = dyn_cast<DenseIntElementsAttr>(constant.getValue()))
      return integers.getSplatValue<APInt>().isZero();
    if (auto floats = dyn_cast<DenseFPElementsAttr>(constant.getValue()))
      return floats.getSplatValue<APFloat>().isPosZero();
    return false;
  }

  // Whether a value can be written part by part: a zero or undefined value, a
  // loaded one, or insertions into such a value.
  bool divisible(Value value) {
    while (auto insert = value.getDefiningOp<LLVM::InsertValueOp>())
      value = insert.getContainer();
    return isZero(value) || value.getDefiningOp<LLVM::UndefOp>() || value.getDefiningOp<LLVM::PoisonOp>() ||
           value.getDefiningOp<LLVM::LoadOp>();
  }

  // Writes the large aggregate `value` to `address`; false leaves the store.
  bool materialize(Location location, Value value, Value address, bool natural) {
    if (!divisible(value))
      return false;
    SmallVector<LLVM::InsertValueOp> parts;
    while (auto insert = value.getDefiningOp<LLVM::InsertValueOp>()) {
      parts.push_back(insert);
      value = insert.getContainer();
    }
    if (isZero(value)) {
      Value zero = builder.create<LLVM::ConstantOp>(location, builder.getI8Type(), 0);
      builder.create<LLVM::MemsetOp>(location, address, zero, length(location, value.getType()), false);
    } else if (auto load = value.getDefiningOp<LLVM::LoadOp>()) {
      Value source = slots.lookup(load.getResult());
      if (!source && !ordinary(load))
        return false;
      copy(location, address, source ? source : load.getAddr(), value.getType(), source || aligned(load, value.getType()));
    }
    for (LLVM::InsertValueOp insert : llvm::reverse(parts)) {
      Value part = insert.getValue();
      Value target = elementAddress(insert.getLoc(), address, value.getType(), insert.getPosition());
      if (!large(part.getType()) || !materialize(insert.getLoc(), part, target, natural))
        builder.create<LLVM::StoreOp>(insert.getLoc(), part, target, natural ? 0 : 1);
    }
    return true;
  }

  void eraseUnused() {
    bool changed = true;
    while (changed) {
      changed = false;
      function.walk([&](Operation *operation) {
        if (operation->getNumResults() != 1 || !operation->use_empty() || !large(operation->getResult(0).getType()))
          return;
        auto load = dyn_cast<LLVM::LoadOp>(operation);
        if ((load && ordinary(load)) || isMemoryEffectFree(operation)) {
          operation->erase();
          changed = true;
        }
      });
    }
  }

  // A slot that is only read, before anything writes, needs no copy: its
  // readers take the source. Reading one element of an array then costs one
  // element.
  void forward(LLVM::MemcpyOp copy) {
    auto target = copy.getDst().getDefiningOp<LLVM::AllocaOp>();
    if (!target)
      return;
    SmallVector<Operation *> readers;
    SmallVector<Value> addresses{target.getResult()};
    while (!addresses.empty())
      for (OpOperand &use : addresses.pop_back_val().getUses()) {
        Operation *user = use.getOwner();
        if (user == copy)
          continue;
        if (auto step = dyn_cast<LLVM::GEPOp>(user))
          addresses.push_back(step.getResult());
        else if (!isa<LLVM::LoadOp>(user) && !(isa<LLVM::MemcpyOp>(user) && use.getOperandNumber() == 1))
          return;
        readers.push_back(user);
      }
    for (Operation *reader : readers)
      if (reader->getBlock() != copy->getBlock() || !copy->isBeforeInBlock(reader))
        return;
    for (Operation *reader : readers)
      if (writesBetween(copy, reader))
        return;
    target.getResult().replaceUsesWithIf(copy.getSrc(), [&](OpOperand &use) { return use.getOwner() != copy; });
    copy.erase();
    target.erase();
  }

  LLVM::LLVMFuncOp function;
  DataLayout layout;
  OpBuilder builder;
  llvm::DenseMap<Value, Value> slots;
  SmallVector<LLVM::MemcpyOp> copies;
};

struct LowerAggregateMemoryPass final : sec::impl::SecLowerAggregateMemoryBase<LowerAggregateMemoryPass> {
  void runOnOperation() override {
    getOperation().walk([](LLVM::LLVMFuncOp function) {
      if (!function.isExternal())
        AggregateMemory(function).run();
    });
  }
};
} // namespace
