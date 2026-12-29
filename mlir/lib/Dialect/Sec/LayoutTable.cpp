// Schema-20 layout metadata (SEC-MLIR-P24, dialect v20 §§ 1-2): the module
// plan key sec.layout_plan with its fingerprint sec.layout_plan_id
// ("P" + the first 16 lowercase hex digits of SHA-256(key)), which every
// #sec.layout reference names, the module table sec.layouts of immutable
// canonical ResolvedLayout records copied from Semantic IR, and the typed
// result reference #sec.layout<id, plan>. The local checks here are
// structural; arithmetic, type identity and completeness of referenced
// layouts are --sec-verify-resolved-layouts.
//
// A record is a dictionary keyed "L<id>":
//   type          the semantic type (TypeAttr), required;
//   kind          the representation family (scalar, struct, enum, named,
//                 array, variant, descriptor, atomic);
//   completeness  complete | incomplete | invalid | unsupported;
//   proof         resolved | unresolved; resolved exactly when complete;
//   size, align, stride            i64 byte facts of a resolved record;
//   field_offsets                  i64 array, struct declaration order;
//   element_count, element_stride  i64 facts of a fixed array;
//   variants      [{index, tag, offset}] of a tagged union;
//   reference_policy, address_domain   selected reference representation;
//   admission     trivial | validate | ... load admission (P24-28);
//   obligations   representation-validity obligations a load discharges;
//   missing       the missing facts of an unresolved record.
//
// Rules:
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — §§ 1-2, 11
//   - rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31-32, 35, 37
#include "OperationContracts.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "mlir/IR/BuiltinOps.h"
#include "llvm/ADT/StringExtras.h"
#include "llvm/ADT/StringSet.h"
#include "llvm/Support/SHA256.h"

using namespace mlir;
using namespace sec;

namespace {

// Layout metadata exists only from schema 20 (dialect v20 § 1).
LogicalResult requireSchema20(Operation *operation, StringRef what) {
  auto module = isa<ModuleOp>(operation) ? cast<ModuleOp>(operation) : operation->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 20)
    return operation->emitError() << what << " requires a schema-20 module";
  return success();
}

bool isLayoutKind(StringRef kind) {
  return llvm::is_contained({"scalar", "struct", "enum", "named", "array", "variant", "descriptor", "atomic", "register"}, kind);
}

bool isCompleteness(StringRef state) {
  return state == "complete" || state == "incomplete" || state == "invalid" || state == "unsupported";
}

bool isI64(Attribute attribute) {
  auto integer = dyn_cast_or_null<IntegerAttr>(attribute);
  return integer && integer.getType().isSignlessInteger(64);
}

bool isI64Array(Attribute attribute) {
  auto array = dyn_cast_or_null<ArrayAttr>(attribute);
  return array && llvm::all_of(array, isI64);
}

bool isStringArray(Attribute attribute) {
  auto array = dyn_cast_or_null<ArrayAttr>(attribute);
  return array && llvm::all_of(array, [](Attribute item) { return isa<StringAttr>(item); });
}

// The C data facts of a struct record (sec_mlir_dialect_v25.md § 15). Returns
// the reason a fact is wrong, or nothing.
StringRef checkCData(DictionaryAttr facts, sec::StructType type, bool complete) {
  if (!facts || facts.empty() || !type || !complete)
    return "c_data must be a nonempty dictionary on a complete struct record";
  int64_t count = type.getFields().size();
  for (NamedAttribute fact : facts) {
    StringRef name = fact.getName().getValue();
    if (name == "flexible") {
      // The member follows another one, is last, and holds no elements.
      if (!isI64(fact.getValue()) || count < 2 || cast<IntegerAttr>(fact.getValue()).getInt() != count - 1)
        return "c_data flexible must name the final field after another one";
      auto array = dyn_cast<sec::ArrayType>(cast<sec::StructFieldAttr>(type.getFields()[count - 1]).getType());
      if (!array || array.getLength().getValue() != "0")
        return "c_data flexible must name an array of no elements";
    } else if (name == "bitfields") {
      auto fields = dyn_cast<ArrayAttr>(fact.getValue());
      if (!fields || fields.empty())
        return "c_data bitfields must be a nonempty array";
      llvm::DenseMap<int64_t, int64_t> ends;
      for (Attribute item : fields) {
        auto field = dyn_cast<DictionaryAttr>(item);
        if (!field || field.size() != 4 || !isI64(field.get("field")) || !isI64(field.get("first_bit")) ||
            !isI64(field.get("storage")) || !isI64(field.get("width")))
          return "c_data bitfield entries need exactly i64 field, first_bit, storage and width";
        auto at = [&](StringRef key) { return field.getAs<IntegerAttr>(key).getInt(); };
        int64_t storage = at("storage"), first = at("first_bit"), width = at("width");
        if (at("field") >= count || storage < 0 || storage > at("field") || width < 1 || width > 64 || first < ends[storage])
          return "c_data bitfield lies outside its struct or overlaps another";
        ends[storage] = first + width;
      }
    } else {
      return "c_data has an unknown fact";
    }
  }
  return StringRef();
}

LogicalResult verifyRecord(Operation *operation, StringRef key, DictionaryAttr record) {
  auto fail = [&]() { return operation->emitError() << "sec.layouts record " << key << " "; };
  static const llvm::StringSet<> known = {
      "type", "kind", "completeness", "proof", "size", "align", "stride",
      "field_offsets", "element_count", "element_stride", "variants",
      "reference_policy", "address_domain", "admission", "obligations", "missing", "placement", "field_sizes", "c_data"};
  for (NamedAttribute field : record)
    if (!known.contains(field.getName().getValue()))
      return fail() << "has unknown field " << field.getName();
  auto type = record.getAs<TypeAttr>("type");
  auto kind = record.getAs<StringAttr>("kind");
  auto completeness = record.getAs<StringAttr>("completeness");
  auto proof = record.getAs<StringAttr>("proof");
  if (!type || !kind || !completeness || !proof)
    return fail() << "needs type, kind, completeness and proof";
  if (!isLayoutKind(kind.getValue()))
    return fail() << "has unknown kind \"" << kind.getValue() << "\"";
  if (!isCompleteness(completeness.getValue()))
    return fail() << "has unknown completeness \"" << completeness.getValue() << "\"";
  bool complete = completeness.getValue() == "complete";
  if (proof.getValue() != (complete ? "resolved" : "unresolved"))
    return fail() << "proof must be \"resolved\" exactly when the layout is complete";
  bool hasFacts = record.get("size") || record.get("align") || record.get("stride");
  if (complete && !(isI64(record.get("size")) && isI64(record.get("align")) && isI64(record.get("stride"))))
    return fail() << "is complete but lacks i64 size, align and stride";
  if (!complete && (hasFacts || record.get("field_offsets") || record.get("variants") ||
                    record.get("element_count") || record.get("obligations")))
    return fail() << "is unresolved and must not carry guessed layout facts";
  if (!complete && !isStringArray(record.get("missing")))
    return fail() << "is unresolved and must name its missing facts";
  if (complete && record.get("missing"))
    return fail() << "is complete and has no missing facts";
  if (Attribute offsets = record.get("field_offsets"); offsets && !isI64Array(offsets))
    return fail() << "field_offsets must be an i64 array";
  if (bool count = bool(record.get("element_count")), stride = bool(record.get("element_stride")); count != stride ||
      (count && !(isI64(record.get("element_count")) && isI64(record.get("element_stride")))))
    return fail() << "needs both i64 element_count and element_stride or neither";
  if (Attribute variants = record.get("variants")) {
    auto array = dyn_cast<ArrayAttr>(variants);
    if (!array)
      return fail() << "variants must be an array";
    for (Attribute item : array) {
      auto variant = dyn_cast<DictionaryAttr>(item);
      if (!variant || variant.size() != 3 || !isI64(variant.get("index")) || !isI64(variant.get("tag")) ||
          !isI64(variant.get("offset")))
        return fail() << "variant entries need exactly i64 index, tag and offset";
    }
  }
  for (StringRef name : {"reference_policy", "address_domain", "admission"})
    if (Attribute value = record.get(name); value && !isa<StringAttr>(value))
      return fail() << name << " must be a string";
  if (Attribute obligations = record.get("obligations"); obligations && !isStringArray(obligations))
    return fail() << "obligations must be a string array";
  if (Attribute sizes = record.get("field_sizes")) {
    auto offsets = dyn_cast_or_null<ArrayAttr>(record.get("field_offsets"));
    if (!isI64Array(sizes) || !offsets || cast<ArrayAttr>(sizes).size() != offsets.size())
      return fail() << "field_sizes must be an i64 array matching field_offsets";
  }
  // The selected reference representation (layout.md §§ 21(6), 22(6),
  // 23(5); package24 § 19): a policy belongs to a reference or slice
  // descriptor only, a complete one names its selected policy, a
  // dynamic-epoch slice has no selected placement (MD-167), and an address
  // domain belongs to a RawPtr descriptor without a reference policy.
  auto policy = record.getAs<StringAttr>("reference_policy");
  auto domain = record.getAs<StringAttr>("address_domain");
  Type described = type.getValue();
  bool reference = isa<sec::RefType, sec::RefMutType>(described);
  bool slice = isa<sec::SliceType, sec::SliceMutType>(described);
  if ((policy || domain) && kind.getValue() != "descriptor")
    return fail() << "has a reference policy or address domain but is not a descriptor";
  if (policy && !sec::detail::isOneOf(policy.getValue(), {"proven", "dynamic-epoch"}))
    return fail() << "has unknown reference_policy \"" << policy.getValue() << "\"";
  // Once a lowering pass realized a reference, the record names that
  // LLVM-dialect type and keeps the policy it was selected under: a proven
  // reference is its target address, a dynamic-epoch one also needs its
  // validity fields and is never the bare address.
  bool realized = policy && described.getDialect().getNamespace() == "llvm" &&
                  (policy.getValue() == "proven" || described.getAbstractType().getName() == "llvm.struct");
  if (policy && !reference && !slice && !realized)
    return fail() << "names a reference policy for a type that is not a reference or slice";
  if (complete && (reference || slice) && !policy)
    return fail() << "is a complete reference descriptor without its selected reference_policy";
  if (complete && slice && policy && policy.getValue() == "dynamic-epoch")
    return fail() << "is a complete dynamic-epoch slice, whose placement is undecided (MD-167)";
  if (domain && (domain.getValue().empty() || policy))
    return fail() << "address_domain must be a non-empty domain of a RawPtr descriptor";
  // MD-019 placement (struct.md § 15A): only a complete struct record may
  // carry explicit offsets that natural placement does not produce.
  if (Attribute placement = record.get("placement")) {
    auto text = dyn_cast<StringAttr>(placement);
    if (!text || !sec::detail::isOneOf(text.getValue(), {"explicit", "overlap"}) || !complete ||
        kind.getValue() != "struct" || !record.get("field_offsets"))
      return fail() << "placement must be \"explicit\" or \"overlap\" on a complete struct record with field_offsets";
    // The members of a C union all start at byte 0 (dialect v25 § 11).
    if (text.getValue() == "overlap" &&
        !llvm::all_of(cast<ArrayAttr>(record.get("field_offsets")),
                      [](Attribute offset) { return cast<IntegerAttr>(offset).getValue().isZero(); }))
      return fail() << "places an overlapping member at a nonzero offset";
  }
  if (Attribute facts = record.get("c_data"))
    if (StringRef reason = checkCData(dyn_cast<DictionaryAttr>(facts), dyn_cast<sec::StructType>(described), complete); !reason.empty())
      return fail() << reason;
  return success();
}

} // namespace

namespace sec::detail {

// The fingerprint a reference names for a plan key.
std::string layoutPlanID(StringRef key) {
  auto digest = llvm::SHA256::hash(llvm::arrayRefFromStringRef(key));
  return "P" + llvm::toHex(llvm::ArrayRef<uint8_t>(digest).take_front(8), /*LowerCase=*/true);
}

LogicalResult verifyLayoutPlan(Operation *operation, Attribute value) {
  auto plan = dyn_cast<StringAttr>(value);
  if (!isa<ModuleOp>(operation) || !plan || plan.getValue().empty())
    return operation->emitError("sec.layout_plan is a nonempty module string");
  if (failed(requireSchema20(operation, "sec.layout_plan")))
    return failure();
  auto id = operation->getAttrOfType<StringAttr>("sec.layout_plan_id");
  if (!id || id.getValue() != layoutPlanID(plan.getValue()))
    return operation->emitError("sec.layout_plan_id is not the fingerprint of sec.layout_plan");
  return success();
}

// The identities of the incomplete C structs of a module: none of them has a
// field or a layout record (sec_mlir_dialect_v25.md § 15).
LogicalResult verifyIncompleteTypes(Operation *operation, Attribute value) {
  auto names = dyn_cast<ArrayAttr>(value);
  if (!isa<ModuleOp>(operation) || !names || names.empty())
    return operation->emitError("sec.incomplete_types is a nonempty module array of type identities");
  auto version = operation->getAttrOfType<IntegerAttr>("sec.dialect_version");
  if (!version || version.getInt() < 25)
    return operation->emitError("sec.incomplete_types requires schema 25");
  llvm::StringSet<> seen;
  for (Attribute name : names)
    if (auto text = dyn_cast<StringAttr>(name); !text || text.getValue().empty() || !seen.insert(text.getValue()).second)
      return operation->emitError("sec.incomplete_types needs unique nonempty identities");
  if (auto layouts = operation->getAttrOfType<DictionaryAttr>("sec.layouts"))
    for (NamedAttribute entry : layouts)
      if (auto record = dyn_cast<DictionaryAttr>(entry.getValue()))
        if (auto type = record.getAs<TypeAttr>("type"))
          if (auto structure = dyn_cast<sec::StructType>(type.getValue());
              structure && seen.contains(structure.getIdentity().getValue()) &&
              (!structure.getFields().empty() || record.get("size")))
            return operation->emitError() << "incomplete C struct " << structure.getIdentity() << " has fields or a layout";
  return success();
}

LogicalResult verifyLayoutPlanID(Operation *operation, Attribute value) {
  if (!isa<ModuleOp>(operation) || !isa<StringAttr>(value) || !operation->getAttrOfType<StringAttr>("sec.layout_plan"))
    return operation->emitError("sec.layout_plan_id is a module string beside sec.layout_plan");
  return requireSchema20(operation, "sec.layout_plan_id");
}

LogicalResult verifyLayoutTable(Operation *operation, Attribute value) {
  auto table = dyn_cast<DictionaryAttr>(value);
  if (!isa<ModuleOp>(operation) || !table)
    return operation->emitError("sec.layouts is a module dictionary");
  if (failed(requireSchema20(operation, "sec.layouts")))
    return failure();
  if (!operation->getAttrOfType<StringAttr>("sec.layout_plan"))
    return operation->emitError("sec.layouts requires the module sec.layout_plan");
  for (NamedAttribute entry : table) {
    StringRef key = entry.getName().getValue();
    uint32_t id = 0;
    if (!key.consume_front("L") || key.getAsInteger(10, id) || id == 0)
      return operation->emitError() << "sec.layouts key " << entry.getName() << " is not L<nonzero id>";
    auto record = dyn_cast<DictionaryAttr>(entry.getValue());
    if (!record)
      return operation->emitError() << "sec.layouts record " << entry.getName() << " is not a dictionary";
    if (failed(verifyRecord(operation, entry.getName().getValue(), record)))
      return failure();
  }
  return success();
}

LogicalResult verifyLayoutRef(Operation *operation, Attribute value) {
  auto ref = dyn_cast<LayoutRefAttr>(value);
  if (!ref)
    return operation->emitError("sec.layout is a #sec.layout reference");
  if (failed(requireSchema20(operation, "sec.layout")))
    return failure();
  auto module = operation->getParentOfType<ModuleOp>();
  auto plan = module ? module->getAttrOfType<StringAttr>("sec.layout_plan_id") : StringAttr{};
  if (!plan || plan != ref.getPlan())
    return operation->emitError("sec.layout names another plan than the module sec.layout_plan_id");
  auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts");
  if (!table || !table.get(("L" + llvm::Twine(ref.getId())).str()))
    return operation->emitError() << "sec.layout names L" << ref.getId() << ", which is not in sec.layouts";
  return success();
}

// sec.repr_deferred marks a Place operation --sec-lower-value-representations
// kept high-level, with the reason (package24 § 35(8)): its type has no
// complete record, a zero-length array has no element, no test of the same
// base dominates it, or its load admission still needs validation.
LogicalResult verifyReprDeferred(Operation *operation, Attribute value) {
  auto reason = dyn_cast<StringAttr>(value);
  if (!reason || !llvm::is_contained({"no-layout", "zero-length-array", "no-dominating-guard", "validating-load"},
                                     reason.getValue()))
    return operation->emitError("sec.repr_deferred is no-layout, zero-length-array, no-dominating-guard or "
                                "validating-load");
  if (!llvm::is_contained({"sec.place.field", "sec.place.array_element", "sec.place.union_payload",
                           "sec.place.read", "sec.place.write"},
                          operation->getName().getStringRef()))
    return operation->emitError("sec.repr_deferred marks only a Place projection, read or write");
  return requireSchema20(operation, "sec.repr_deferred");
}

FailureOr<DictionaryAttr> completeLayoutRecord(Operation *operation, Attribute layout) {
  auto ref = dyn_cast<LayoutRefAttr>(layout);
  if (!ref)
    return operation->emitOpError("layout must be a #sec.layout reference");
  if (failed(verifyLayoutRef(operation, ref)))
    return failure();
  auto table = operation->getParentOfType<ModuleOp>()->getAttrOfType<DictionaryAttr>("sec.layouts");
  auto record = dyn_cast<DictionaryAttr>(table.get(("L" + llvm::Twine(ref.getId())).str()));
  if (!record)
    return operation->emitOpError() << "layout L" << ref.getId() << " is not a record";
  auto completeness = record.getAs<StringAttr>("completeness");
  if (!completeness || completeness.getValue() != "complete")
    return operation->emitOpError() << "needs a complete layout, L" << ref.getId() << " is not";
  return record;
}

} // namespace sec::detail
