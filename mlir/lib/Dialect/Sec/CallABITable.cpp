// Schema-21 call ABI metadata (SEC-MLIR-P25, dialect v21 §§ 1-3, 14):
//
//   sec.abi.model       {schema, compiler, physical} of the resolved ABI model;
//   sec.abi.call_plans  {"A<id>" = record}, one physical contract per function;
//   sec.abi.call_plan   #sec.abi.call_plan<id, fingerprint> on a function or a
//                       direct call.
//
// A record repeats an immutable CallABIPlan of Semantic IR. Its fingerprint is
// recomputed here from the printed facts, so a record cannot be edited apart
// from its signature. An unresolved record holds callable, convention and
// missing only.
//
// Rules:
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — §§ 1-3, 14
//   - rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 33-36, 41, 43
//   - rules/platform/abi.md — §§ 9-13, 25-34
#include "OperationContracts.h"
#include "sec/Dialect/Sec/CallABI.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "llvm/ADT/StringExtras.h"
#include "llvm/ADT/StringSet.h"
#include "llvm/Support/MathExtras.h"
#include "llvm/Support/SHA256.h"

using namespace mlir;
using namespace sec::abi;

namespace {

bool isInteger64(Attribute attribute) {
  auto integer = dyn_cast_or_null<IntegerAttr>(attribute);
  return integer && integer.getType().isSignlessInteger(64) && integer.getInt() >= 0;
}

// Field access that reports the first malformed field once.
struct Reader {
  Operation *operation;
  std::string site;
  bool failed = false;

  void fail(const Twine &message) {
    if (!failed)
      operation->emitError() << site << " " << message.str();
    failed = true;
  }
  void known(DictionaryAttr dictionary, std::initializer_list<StringRef> names) {
    for (NamedAttribute field : dictionary)
      if (!llvm::is_contained(names, field.getName().getValue()))
        fail("has unknown field \"" + Twine(field.getName().getValue()) + "\"");
  }
  StringRef text(DictionaryAttr dictionary, StringRef name, bool required = true) {
    Attribute value = dictionary.get(name);
    if (!value && !required)
      return {};
    auto text = dyn_cast_or_null<StringAttr>(value);
    if (!text || (required && text.getValue().empty())) {
      fail("needs a string \"" + Twine(name) + "\"");
      return {};
    }
    return text.getValue();
  }
  uint64_t number(DictionaryAttr dictionary, StringRef name) {
    Attribute value = dictionary.get(name);
    if (!isInteger64(value)) {
      fail("needs a nonnegative i64 \"" + Twine(name) + "\"");
      return 0;
    }
    return cast<IntegerAttr>(value).getInt();
  }
  SmallVector<DictionaryAttr> dictionaries(DictionaryAttr dictionary, StringRef name) {
    SmallVector<DictionaryAttr> out;
    Attribute value = dictionary.get(name);
    if (!value)
      return out;
    auto array = dyn_cast<ArrayAttr>(value);
    for (Attribute item : array ? array.getValue() : ArrayRef<Attribute>()) {
      if (auto entry = dyn_cast<DictionaryAttr>(item))
        out.push_back(entry);
      else
        array = {};
      if (!array)
        break;
    }
    if (!array)
      fail("\"" + Twine(name) + "\" must be an array of dictionaries");
    return out;
  }

  Assignment assignment(DictionaryAttr dictionary) {
    Assignment out;
    for (DictionaryAttr use : dictionaries(dictionary, "registers")) {
      known(use, {"class", "count", "first"});
      out.registers.push_back({text(use, "class"), number(use, "first"), number(use, "count")});
    }
    if (Attribute value = dictionary.get("stack")) {
      auto stack = dyn_cast<DictionaryAttr>(value);
      if (!stack) {
        fail("\"stack\" must be a dictionary");
        return out;
      }
      known(stack, {"align", "offset", "size"});
      out.stack = StackUse{number(stack, "offset"), number(stack, "size"), number(stack, "align")};
    }
    return out;
  }

  PlannedValue value(DictionaryAttr dictionary, bool parameter) {
    PlannedValue out;
    known(dictionary, {"align", "attributes", "kind", "operand", "parts", "registers", "representation", "source_name",
                       "source_type", "stack", "storage"});
    out.kind = text(dictionary, "kind");
    out.representation = text(dictionary, "representation");
    out.sourceType = text(dictionary, "source_type");
    out.storage = text(dictionary, "storage", false);
    out.align = number(dictionary, "align");
    if (parameter)
      out.operand = number(dictionary, "operand");
    // "s<size>/a<align>/<structure>"
    StringRef rest = out.representation;
    if (!rest.consume_front("s") || rest.consumeInteger(10, out.size) || !rest.consume_front("/a") ||
        rest.consumeInteger(10, out.layoutAlign) || !rest.consume_front("/") || rest.empty())
      fail("has malformed representation \"" + Twine(out.representation) + "\"");
    for (DictionaryAttr attribute : dictionaries(dictionary, "attributes")) {
      known(attribute, {"name", "value"});
      out.attributes.emplace_back(text(attribute, "name"), text(attribute, "value", false));
    }
    for (DictionaryAttr part : dictionaries(dictionary, "parts")) {
      known(part, {"class", "extension", "offset", "path", "width"});
      out.parts.push_back({number(part, "offset"), number(part, "width"), text(part, "class"), text(part, "extension")});
    }
    out.assignment = assignment(dictionary);
    return out;
  }
};

// The JSON string spelling of Go's encoding/json, which the fingerprint uses.
void quote(std::string &out, StringRef text) {
  out += '"';
  for (char c : text) {
    switch (c) {
    case '"': out += "\\\""; break;
    case '\\': out += "\\\\"; break;
    case '<': out += "\\u003c"; break;
    case '>': out += "\\u003e"; break;
    case '&': out += "\\u0026"; break;
    case '\n': out += "\\n"; break;
    case '\t': out += "\\t"; break;
    case '\r': out += "\\r"; break;
    default: out += c;
    }
  }
  out += '"';
}

void write(std::string &out, const Assignment &assignment) {
  out += "{\"Registers\":";
  if (assignment.registers.empty()) {
    out += "null";
  } else {
    out += '[';
    llvm::interleave(assignment.registers, [&](const RegisterUse &use) {
      out += "{\"Class\":";
      quote(out, use.machineClass);
      out += ",\"First\":" + llvm::utostr(use.first) + ",\"Count\":" + llvm::utostr(use.count) + "}";
    }, [&] { out += ','; });
    out += ']';
  }
  out += ",\"Stack\":";
  if (assignment.stack)
    out += "{\"OffsetBytes\":" + llvm::utostr(assignment.stack->offset) + ",\"SizeBytes\":" + llvm::utostr(assignment.stack->size) +
           ",\"AlignmentBytes\":" + llvm::utostr(assignment.stack->align) + "}";
  else
    out += "null";
  out += '}';
}

void write(std::string &out, const PlannedValue &value) {
  out += "{\"Kind\":";
  quote(out, value.kind);
  out += ",\"AlignmentBytes\":" + llvm::utostr(value.align) + ",\"Parts\":";
  if (value.parts.empty()) {
    out += "null";
  } else {
    out += '[';
    llvm::interleave(value.parts, [&](const Part &part) {
      out += "{\"OffsetBits\":" + llvm::utostr(part.offsetBits) + ",\"WidthBits\":" + llvm::utostr(part.widthBits) + ",\"Class\":";
      quote(out, part.machineClass);
      out += ",\"Extension\":";
      quote(out, part.extension);
      out += '}';
    }, [&] { out += ','; });
    out += ']';
  }
  out += ",\"Storage\":";
  quote(out, value.storage);
  out += ",\"Attributes\":";
  if (value.attributes.empty()) {
    out += "null";
  } else {
    out += '[';
    llvm::interleave(value.attributes, [&](const std::pair<StringRef, StringRef> &attribute) {
      out += "{\"Name\":";
      quote(out, attribute.first);
      out += ",\"Value\":";
      quote(out, attribute.second);
      out += '}';
    }, [&] { out += ','; });
    out += ']';
  }
  out += ",\"Representation\":";
  quote(out, value.representation);
  out += ",\"Assignment\":";
  write(out, value.assignment);
  out += '}';
}

StringRef modelText(ModuleOp module, StringRef name) {
  auto model = module->getAttrOfType<DictionaryAttr>("sec.abi.model");
  auto text = model ? model.getAs<StringAttr>(name) : StringAttr{};
  return text ? text.getValue() : StringRef{};
}

LogicalResult requireSchema21(Operation *operation, StringRef what) {
  auto module = isa<ModuleOp>(operation) ? cast<ModuleOp>(operation) : operation->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 21)
    return operation->emitError() << what << " requires a schema-21 module";
  return success();
}

} // namespace

bool PlannedValue::consecutive() const {
  return llvm::any_of(attributes, [](const auto &attribute) { return attribute.first == "consecutive"; });
}

bool CallPlan::hasHidden(StringRef role) const {
  return llvm::any_of(hidden, [&](const HiddenParameter &parameter) { return parameter.role == role; });
}

FailureOr<CallPlan> sec::abi::parseCallPlan(Operation *operation, uint32_t id, DictionaryAttr record) {
  Reader reader{operation, "sec.abi.call_plans record A" + std::to_string(id)};
  CallPlan plan;
  plan.id = id;
  plan.callable = reader.text(record, "callable");
  plan.convention = reader.text(record, "convention");
  if (!reader.failed && !llvm::is_contained({"Sec", "C", "system"}, plan.convention))
    reader.fail("has unknown calling convention \"" + Twine(plan.convention) + "\"");
  if (record.get("missing")) {
    reader.known(record, {"callable", "convention", "missing"});
    plan.missing = reader.text(record, "missing");
    return reader.failed ? FailureOr<CallPlan>(failure()) : plan;
  }
  reader.known(record, {"callable", "convention", "fingerprint", "hidden", "instantiation", "model", "parameters",
                        "result", "stack", "varargs", "variadic"});
  plan.fingerprint = reader.text(record, "fingerprint");
  plan.model = reader.text(record, "model");
  plan.instantiation = reader.text(record, "instantiation", false);
  if (Attribute result = record.get("result")) {
    if (auto dictionary = dyn_cast<DictionaryAttr>(result))
      plan.result = reader.value(dictionary, false);
    else
      reader.fail("\"result\" must be a dictionary");
  }
  for (DictionaryAttr hidden : reader.dictionaries(record, "hidden")) {
    reader.known(hidden, {"registers", "role", "stack"});
    plan.hidden.push_back({reader.text(hidden, "role"), reader.assignment(hidden)});
  }
  if (!record.get("parameters"))
    reader.fail("needs \"parameters\"");
  for (DictionaryAttr parameter : reader.dictionaries(record, "parameters"))
    plan.parameters.push_back(reader.value(parameter, true));
  for (DictionaryAttr extra : reader.dictionaries(record, "varargs"))
    plan.varargs.push_back(reader.value(extra, false));
  if (Attribute variadic = record.get("variadic")) {
    auto flag = dyn_cast<BoolAttr>(variadic);
    if (!flag)
      reader.fail("\"variadic\" must be a boolean");
    else
      plan.variadic = flag.getValue();
  }
  auto stack = record.getAs<DictionaryAttr>("stack");
  if (!stack) {
    reader.fail("needs a dictionary \"stack\"");
  } else {
    reader.known(stack, {"align", "bytes", "home", "variadic_floats"});
    plan.stackAlign = reader.number(stack, "align");
    plan.stackBytes = reader.number(stack, "bytes");
    plan.homeBytes = reader.number(stack, "home");
    if (stack.get("variadic_floats"))
      plan.variadicFloats = reader.number(stack, "variadic_floats");
  }
  if (reader.failed)
    return failure();
  return plan;
}

std::string sec::abi::canonicalSignature(ModuleOp module, const CallPlan &plan) {
  StringRef schema = modelText(module, "schema"), compiler = modelText(module, "compiler");
  std::string family = "[";
  quote(family, plan.convention);
  family += ',';
  quote(family, plan.model);
  family += ',';
  quote(family, plan.foreign() ? StringRef() : schema);
  family += ',';
  quote(family, plan.foreign() ? StringRef() : compiler);
  family += ']';
  std::string out = "{\"Schema\":";
  quote(out, schema);
  out += ",\"Model\":";
  quote(out, family);
  out += ",\"Plan\":";
  auto key = module->getAttrOfType<StringAttr>("sec.layout_plan");
  quote(out, key ? key.getValue() : StringRef());
  out += ",\"Return\":";
  if (plan.result)
    write(out, *plan.result);
  else
    out += "null";
  out += ",\"Hidden\":";
  if (plan.hidden.empty()) {
    out += "null";
  } else {
    out += '[';
    llvm::interleave(plan.hidden, [&](const HiddenParameter &hidden) {
      out += "{\"Role\":";
      quote(out, hidden.role);
      out += ",\"Assignment\":";
      write(out, hidden.assignment);
      out += '}';
    }, [&] { out += ','; });
    out += ']';
  }
  auto list = [&](ArrayRef<PlannedValue> values) {
    if (values.empty()) {
      out += "null";
      return;
    }
    out += '[';
    llvm::interleave(values, [&](const PlannedValue &value) { write(out, value); }, [&] { out += ','; });
    out += ']';
  };
  out += ",\"Parameters\":";
  list(plan.parameters);
  out += std::string(",\"Variadic\":") + (plan.variadic ? "true" : "false") + ",\"VarArgs\":";
  list(plan.varargs);
  out += ",\"Stack\":{\"ArgumentBytes\":" +
         llvm::utostr(plan.stackBytes) + ",\"HomeBytes\":" + llvm::utostr(plan.homeBytes) + ",\"AlignmentBytes\":" +
         llvm::utostr(plan.stackAlign) + ",\"VariadicFloats\":" + (plan.variadicFloats ? llvm::utostr(*plan.variadicFloats) : "null") + "}}";
  return out;
}

LogicalResult sec::abi::verifyCallPlan(Operation *operation, ModuleOp module, const CallPlan &plan) {
  auto fail = [&]() { return operation->emitError() << "call ABI plan A" << plan.id << " of \"" << plan.callable << "\" "; };
  if (!plan.resolved())
    return success();
  StringRef physical = modelText(module, "physical");
  std::string expected = plan.convention == "Sec"      ? ("sec/" + physical).str()
                         : plan.convention == "system" ? ("system/" + physical).str()
                                                       : physical.str();
  if (physical.empty() || plan.model != expected)
    return fail() << "names model \"" << plan.model << "\" but its convention resolves to \"" << expected << "\"";

  // Return classification first: hidden storage exists exactly for an
  // indirect result, and the hidden roles have one order.
  bool indirectResult = plan.result && plan.result->indirect();
  if (indirectResult != plan.hasHidden("return-storage"))
    return fail() << "does not pair an indirect result with hidden return storage";
  int last = -1;
  for (const HiddenParameter &hidden : plan.hidden) {
    int order = llvm::StringSwitch<int>(hidden.role).Case("return-storage", 0).Case("allocation-context", 1).Case("environment", 2).Default(-1);
    if (order <= last)
      return fail() << "has hidden role \"" << hidden.role << "\" out of order";
    last = order;
    if (plan.foreign() && order != 0)
      return fail() << "gives a foreign interface a hidden " << hidden.role;
  }

  llvm::StringSet<> resources;
  SmallVector<std::pair<uint64_t, uint64_t>> stack;
  auto claim = [&](StringRef what, const Assignment &assignment) -> LogicalResult {
    for (const RegisterUse &use : assignment.registers) {
      if (use.count == 0 || use.count > 4096)
        return fail() << what << " uses no or too many registers";
      for (uint64_t index = use.first; index < use.first + use.count; ++index)
        if (!resources.insert((use.machineClass + "#" + Twine(index)).str()).second)
          return fail() << what << " reuses " << use.machineClass << " resource " << index;
    }
    if (!assignment.stack)
      return success();
    const StackUse &use = *assignment.stack;
    if (use.size == 0 || !llvm::isPowerOf2_64(use.align) || use.offset % use.align != 0)
      return fail() << what << " has a misaligned or empty stack area";
    uint64_t end = use.offset + use.size;
    if (end < use.offset || end > plan.stackBytes)
      return fail() << what << " lies outside the outgoing stack area";
    for (auto [first, second] : stack)
      if (use.offset < second && first < end)
        return fail() << what << " overlaps another stack argument";
    stack.emplace_back(use.offset, end);
    return success();
  };
  auto value = [&](StringRef what, const PlannedValue &planned, bool result) -> LogicalResult {
    if (planned.ignored()) {
      if (!planned.parts.empty() || !planned.storage.empty() || !planned.assignment.registers.empty() || planned.assignment.stack)
        return fail() << what << " is ignored but has transport";
      return success();
    }
    if (!llvm::isPowerOf2_64(planned.align))
      return fail() << what << " has no power-of-two alignment";
    if (planned.indirect()) {
      if (!planned.parts.empty() || planned.storage != (result ? "return-storage" : "argument-temporary"))
        return fail() << what << " is indirect without its storage role";
    } else if (planned.kind != "direct" || planned.parts.empty() || !planned.storage.empty()) {
      return fail() << what << " needs parts and a known passing kind";
    }
    uint64_t end = 0;
    for (const Part &part : planned.parts) {
      if (!llvm::is_contained({"integer", "floating", "vector", "memory"}, part.machineClass) ||
          !llvm::is_contained({"none", "sign", "zero"}, part.extension) || part.widthBits == 0 || part.widthBits % 8 != 0 ||
          part.offsetBits % 8 != 0)
        return fail() << what << " has an invalid part";
      if (part.offsetBits < end || part.offsetBits + part.widthBits > planned.size * 8)
        return fail() << what << " has parts out of order or outside its " << planned.size << " bytes";
      if (part.extension != "none" && (planned.parts.size() != 1 || part.machineClass != "integer"))
        return fail() << what << " extends a part that is not one integer scalar";
      end = part.offsetBits + part.widthBits;
    }
    if (planned.inMemory() ? planned.parts[0].widthBits != planned.size * 8 : false)
      return fail() << what << " passes only a part of a value in memory";
    if (!(result && planned.indirect()) && planned.assignment.registers.empty() && !planned.assignment.stack)
      return fail() << what << " has no placement";
    return success();
  };
  if (plan.result && failed(value("result", *plan.result, true)))
    return failure();
  for (const HiddenParameter &hidden : plan.hidden) {
    if (hidden.assignment.registers.empty() && !hidden.assignment.stack)
      return fail() << "hidden " << hidden.role << " has no placement";
    if (failed(claim(hidden.role, hidden.assignment)))
      return failure();
  }
  for (auto [index, parameter] : llvm::enumerate(plan.parameters)) {
    std::string what = "parameter " + std::to_string(index);
    if (failed(value(what, parameter, false)) || failed(claim(what, parameter.assignment)))
      return failure();
  }
  for (auto [index, extra] : llvm::enumerate(plan.varargs)) {
    std::string what = "variadic argument " + std::to_string(index);
    if (failed(value(what, extra, false)) || failed(claim(what, extra.assignment)))
      return failure();
  }
  if (!llvm::isPowerOf2_64(plan.stackAlign) || plan.stackBytes % plan.stackAlign != 0)
    return fail() << "has a misaligned outgoing stack area";
  if (plan.variadic && !plan.foreign())
    return fail() << "is variadic under the native convention";
  if (!plan.variadic && !plan.varargs.empty())
    return fail() << "has variadic arguments but is not variadic";

  auto digest = llvm::SHA256::hash(llvm::arrayRefFromStringRef(canonicalSignature(module, plan)));
  std::string fingerprint = "abi1:" + llvm::toHex(digest, /*LowerCase=*/true);
  if (plan.fingerprint != fingerprint)
    return fail() << "has fingerprint \"" << plan.fingerprint << "\" but its facts give \"" << fingerprint << "\"";
  return success();
}

FailureOr<std::optional<CallPlan>> sec::abi::callPlanOf(Operation *operation) {
  auto reference = operation->getAttrOfType<sec::CallPlanRefAttr>("sec.abi.call_plan");
  if (!reference)
    return std::optional<CallPlan>();
  auto module = operation->getParentOfType<ModuleOp>();
  auto table = module ? module->getAttrOfType<DictionaryAttr>("sec.abi.call_plans") : DictionaryAttr{};
  auto record = table ? table.getAs<DictionaryAttr>(("A" + Twine(reference.getId())).str()) : DictionaryAttr{};
  if (!record)
    return operation->emitError() << "sec.abi.call_plan names A" << reference.getId() << ", which is not in sec.abi.call_plans";
  FailureOr<CallPlan> plan = parseCallPlan(operation, reference.getId(), record);
  if (failed(plan))
    return failure();
  if (plan->fingerprint != reference.getFingerprint().getValue())
    return operation->emitError() << "sec.abi.call_plan has a stale fingerprint of A" << reference.getId();
  return std::optional<CallPlan>(*plan);
}

namespace sec::detail {

LogicalResult verifyABIModel(Operation *operation, Attribute value) {
  auto model = dyn_cast<DictionaryAttr>(value);
  if (!isa<ModuleOp>(operation) || !model)
    return operation->emitError("sec.abi.model is a module dictionary");
  if (failed(requireSchema21(operation, "sec.abi.model")))
    return failure();
  for (StringRef name : {"schema", "compiler", "physical"})
    if (auto text = model.getAs<StringAttr>(name); !text || text.getValue().empty())
      return operation->emitError() << "sec.abi.model needs a nonempty string \"" << name << "\"";
  if (model.size() != 3)
    return operation->emitError("sec.abi.model has only schema, compiler and physical");
  return success();
}

LogicalResult verifyCallPlanTable(Operation *operation, Attribute value) {
  auto table = dyn_cast<DictionaryAttr>(value);
  if (!isa<ModuleOp>(operation) || !table)
    return operation->emitError("sec.abi.call_plans is a module dictionary");
  if (failed(requireSchema21(operation, "sec.abi.call_plans")))
    return failure();
  if (!operation->getAttrOfType<StringAttr>("sec.layout_plan"))
    return operation->emitError("sec.abi.call_plans requires the module sec.layout_plan");
  for (NamedAttribute entry : table) {
    StringRef key = entry.getName().getValue();
    uint32_t id = 0;
    auto record = dyn_cast<DictionaryAttr>(entry.getValue());
    if (!key.consume_front("A") || key.getAsInteger(10, id) || id == 0 || !record)
      return operation->emitError() << "sec.abi.call_plans entry " << entry.getName() << " is not A<nonzero id> = {...}";
    FailureOr<CallPlan> plan = parseCallPlan(operation, id, record);
    if (failed(plan))
      return failure();
    if (plan->resolved() && !operation->getAttr("sec.abi.model"))
      return operation->emitError("a resolved call ABI plan requires sec.abi.model");
  }
  return success();
}

LogicalResult verifyCallPlanRef(Operation *operation, Attribute value) {
  if (!isa<sec::CallPlanRefAttr>(value))
    return operation->emitError("sec.abi.call_plan is a #sec.abi.call_plan reference");
  if (failed(requireSchema21(operation, "sec.abi.call_plan")))
    return failure();
  if (!isa<func::FuncOp, func::CallOp>(operation) &&
      !llvm::is_contained({"sec.call.direct", "sec.call.foreign"}, operation->getName().getStringRef()))
    return operation->emitError("sec.abi.call_plan belongs to a function or a direct call");
  return failed(callPlanOf(operation)) ? failure() : success();
}

} // namespace sec::detail
