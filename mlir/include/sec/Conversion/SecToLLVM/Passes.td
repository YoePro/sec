#ifndef SEC_CONVERSION_SECTOLLVM_PASSES_TD
#define SEC_CONVERSION_SECTOLLVM_PASSES_TD

include "mlir/Pass/PassBase.td"

def SecCheckLoweringSupport : Pass<"sec-check-lowering-support", "mlir::ModuleOp"> {
  let summary = "Reject Sec operations the LLVM lowering track does not lower yet";
  let description = [{
    The entry gate of the Sec MLIR -> LLVM track. Every Sec operation must be
    in the set the track lowers; any other one is reported by name before a
    partial conversion can fail with an internal materialization error. The
    set grows as packages add lowering.
  }];
}

// Rules: rules/concurrency/atomics.md — § 47;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 16.
def SecLowerAtomics : Pass<"sec-lower-atomics", "mlir::ModuleOp"> {
  let summary = "Replace atomic objects by their element and their accesses by address accesses";
  let description = [{
    After the Sec verifiers, !sec.atomic<T> becomes T in every slot, field,
    static, signature and layout record, and each sec.atomic object operation
    becomes one sec.lowered.atomic at the address of its storage. The result
    of a compare-exchange is built from the flag and the observed value of
    that one exchange. --sec-lower-strings produces the LLVM operations.
  }];
  let dependentDialects = ["mlir::cf::ControlFlowDialect", "mlir::LLVM::LLVMDialect"];
}

// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 24-25;
// rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — §§ 3-4, 6.
def SecLowerNamedContractPredicates : Pass<"sec-lower-named-contract-predicates", "mlir::ModuleOp"> {
  let summary = "Lower verified schema-18 contract checks and validated nominal construction";
  let description = [{
    After --sec-verify-named-contracts, the predicate of every
    sec.contract.check is already expanded with ordinary Sec, Arith and CF
    operations into its accepted flag: the check is replaced by that flag,
    and sec.contract.validated_named by the nominal sec.named.convert on its
    verified success edge. Contract identity is compiler metadata only; no
    user-visible error field and no ABI are chosen here.
  }];
}

def SecFoldStructProjections : Pass<"sec-fold-struct-projections", "mlir::ModuleOp"> {
  let summary = "Fold copy-trivial field projections of struct constructions";
  let description = [{
    Before the entry gate, replace a copy-trivial sec.struct.extract whose
    source is a sec.struct.construct with the constructed field operand.
    A construction left without uses, all of whose fields were copied
    trivially, is erased together with the operand producers that become
    dead and are copy-trivial constants or constructions. No struct, string
    or union layout is chosen; every other struct, string or union value
    still reaches the entry gate unchanged (MD-143 BuildInfo.Current()).
  }];
}

def SecLowerIntegerEnums : Pass<"sec-lower-integer-enums", "mlir::ModuleOp"> {
  let summary = "Discharge ordinary integer enum constants and equality into their resolved representation";
  let description = [{
    After scalar layout, erase ordinary integer enum identities for constants,
    equality, storage and direct calls. Case values come from the verified
    case table, never the ordinal. Enum conversions and bit-backed enums are
    outside this slice. Earlier package pipelines retain nominal enum types.
  }];
  let dependentDialects = [
    "mlir::arith::ArithDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecLowerClock : Pass<"sec-lower-clock", "mlir::ModuleOp"> {
  let summary = "Read the UTC wall clock through the target's system clock";
  let description = [{
    Each sec.clock.read_utc becomes one call of a module-private helper that
    calls the system clock (clock_gettime(CLOCK_REALTIME) under the name the
    system gives its 64-bit form, or GetSystemTimePreciseAsFileTime) and splits the result into whole days
    since 1970-01-01 (rounded toward negative infinity) and the nanoseconds
    since that midnight. A refused read traps: the operation has no failure
    value. Implemented for every hosted target; on any other plan the
    operation is rejected at the support check, never answered by the
    compiler host's clock (temporal.md § 3; platform_model.md § 14.1).
  }];
  let dependentDialects = [
    "mlir::LLVM::LLVMDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecLowerUnitDimensions : Pass<"sec-lower-unit-dimensions", "mlir::ModuleOp"> {
  let summary = "Select the native representation of UnitDimension values";
  let description = [{
    After checked-integer lowering, replace !sec.unit_dimension values with
    the literal struct {ptr descriptor, i64 descriptor-bytes, i64 axis-count}.
    A constant addresses an internal constant descriptor holding its
    canonical sorted axis mapping in a collision-free length-prefixed
    encoding (null and zero bytes when dimensionless); equality compares
    lengths and then bytes through an internal helper, never a hash or a
    pointer identity (MD-062 § 7(12)). AxisCount reads the count slot and
    IsDimensionless tests it for zero. Calls, returns, branches and
    signatures are rewritten together; any other consumer of a dimension,
    such as storage or an aggregate, is rejected.
  }];
  let dependentDialects = [
    "mlir::LLVM::LLVMDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecLowerTaggedValues : Pass<"sec-lower-tagged-values", "mlir::ModuleOp"> {
  let summary = "Select the native struct representation of scalar-payload Result and union values";
  let description = [{
    After checked-integer lowering, replace semantic Result and union values
    whose payloads are resolved scalars (or such Results/unions) with an LLVM
    literal struct: the smallest i8/i16/i32 tag (Ok = 0, Err = 1; union
    variant index) followed by one payload area shared by every variant,
    sized and aligned from sec.target_data_layout (layout.md § 15(9)). Construction, tests, guarded projections, calls,
    returns, branches and signatures are rewritten together. Strings,
    structs, arrays and references in payloads are outside this slice and are
    rejected at the track entry. Earlier package pipelines keep the nominal
    types (layout.md §§ 15-16).
  }];
  let dependentDialects = [
    "mlir::LLVM::LLVMDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecLowerCleanups : Pass<"sec-lower-cleanups", "mlir::ModuleOp"> {
  let summary = "Lower the unified P17 cleanup plan to registration flags and explicit destruction";
  let description = [{
    Before the support gate, give every cleanup registration (defer or
    tracked owned value/Place) an i1 flag cleared at function entry, set
    where it registers and cleared by cleanup.cancel. cleanup.run_scope runs
    the owned registrations of its exited scopes and cleanup.run_function
    every registration, latest first, each behind its flag: a defer body is
    cloned, an owned value becomes sec.own.destroy_value/destroy_place with
    its destruction plan. Functions whose cleanup state is not one flag per
    registration (loop instances, if_owned, unless_active, per_execution) or
    whose live registrations do not dominate a run point are left for the
    support gate (destruction.md sections 6-13, 35; defer.md sections 5-15;
    P17 sections 38-44, 99-102).
  }];
  let dependentDialects = [
    "mlir::LLVM::LLVMDialect",
    "mlir::arith::ArithDialect",
    "mlir::cf::ControlFlowDialect"
  ];
}

def SecLowerDestruction : Pass<"sec-lower-destruction", "mlir::ModuleOp"> {
  let summary = "Expand structural destruction plans to Arena releases";
  let description = [{
    Directly after the support gate, turn every destruction, discard,
    replacement and dynamic_array.clear whose plan reaches an Arena through a
    struct, fixed array, active variant or owning dynamic array into a call
    of one private function per plan. Fields run in reverse declaration
    order, elements in reverse index order and only the active payload of a
    variant type (destruction.md sections 7, 13, 16-17; P17 sections 19-27).
    Each leaf is sec.own.destroy_value under the Arena resource plan.
  }];
  let dependentDialects = [
    "mlir::LLVM::LLVMDialect",
    "mlir::cf::ControlFlowDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecLowerStrings : Pass<"sec-lower-strings", "mlir::ModuleOp"> {
  let summary = "Select the hosted string descriptor and lower P23 phase-A string values";
  let description = [{
    After checked-integer lowering, replace !sec.string values with the
    hosted descriptor {ptr data, iN byte_count} (layout.md § 20(6)) across
    literals, calls, returns, branches and signatures. Static literals become
    private constant byte globals (no NUL, no allocation); string.byte_len
    reads the byte count, string.rune_len over a value and string.equals call
    module-private helpers that read only the explicit byte range (P23 § 35).
    The Place form of string.rune_len (MD-126 views) is outside this slice.
  }];
  let dependentDialects = [
    "mlir::LLVM::LLVMDialect",
    "mlir::arith::ArithDialect",
    "mlir::cf::ControlFlowDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecLowerRegisters : Pass<"sec-lower-registers", "mlir::ModuleOp"> {
  let summary = "Give detached registers and bit-backed enums their storage";
  let description = [{
    Directly after the support gate, a detached !sec.register<T> of N bits
    becomes !sec.array<ui8, "ceil(N/8)">: alignment 1, no padding, bytes in
    the declared byte order or the target's, unused high bits zero (layout.md
    section 17(6)-(8)). Field reads, updates and integer conversions become
    shifts and masks over the logical value. A bit-backed enum of N bits is
    the integer enum over its smallest unsigned storage (section 14(3a)).
    Registers without a layout table or beside hardware instances never
    pass the gate.
  }];
  let dependentDialects = ["mlir::LLVM::LLVMDialect"];
}

def SecLowerReferences : Pass<"sec-lower-references", "mlir::ModuleOp"> {
  let summary = "Give proven references, slices and string views their physical values";
  let description = [{
    Directly after the support gate, a proven !sec.ref/!sec.ref_mut becomes
    its referent's address, a slice {ptr data, iN len} and a StringView the
    string descriptor of the text it borrows (layout.md sections 20-22).
    Places rooted in them, in immutable values and in addressed locals become
    typed raw accesses at offsets and strides from sec.layouts. Dynamic-epoch
    references, whole-Arena references and referents that carry an owner keep
    their Place form for the passes that own them.
  }];
  let dependentDialects = [
    "mlir::LLVM::LLVMDialect",
    "mlir::cf::ControlFlowDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecLowerDynamicArrays : Pass<"sec-lower-dynamic-arrays", "mlir::ModuleOp"> {
  let summary = "Select the owning dynamic-array descriptor and lower the P18 operations";
  let description = [{
    Directly after the support gate, replace !sec.dynamic_array<T> values with
    the descriptor {ptr data, iN len, iN capacity, ptr allocator}
    (layout.md section 21(7)) in slots, calls, branches, signatures and
    aggregate payloads. Element addresses use the stride and field offsets of
    the resolved sec.layouts records; elements move with
    sec.raw_ptr.read/write. Growth keeps one sec.lowered.grow_dynamic_array
    for sec-lower-strings, which owns the hosted Arena helpers. Storage-domain
    transitions and destruction plans that need no code are erased.
  }];
  let dependentDialects = [
    "mlir::LLVM::LLVMDialect",
    "mlir::cf::ControlFlowDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecLowerFloats : Pass<"sec-lower-floats", "mlir::ModuleOp"> {
  let summary = "Lower the P20 binary floating subset to standard Arith";
  let description = [{
    After scalar layout, sec.const.float becomes arith.constant from its
    canonical bit pattern, sec.float.neg/binary/cmp become arith.negf,
    addf/subf/mulf/divf and cmpf (oeq/une/olt/ole/ogt/oge) with no
    fast-math flags. Remainder uses exact integer significand reduction and CF,
    avoiding an undeclared external fmod runtime dependency. The P20 core members lower without a runtime library:
    abs and classify through bitcast and field masks, minimum/maximum to
    the NaN-propagating minimumf/maximumf, round through a guarded integer
    conversion that keeps the sign of zero, and property to exact constants.
  }];
  let dependentDialects = ["mlir::arith::ArithDialect", "mlir::cf::ControlFlowDialect"];
}

def SecLowerDecimalCore : Pass<"sec-lower-decimal-core", "mlir::ModuleOp"> {
  let summary = "Lower exact Sec decimal operations to checked integer sequences";
  let description = [{
    package21 sections 30-32 and lowering v17 sections 3-9. This is the
    high-level, proof-preserving step before physical layout. Checked
    arithmetic, unary negation, comparison, scale, rescale, RoundTo, Abs,
    the integral members, Normalize, widening and the decimal conversions
    become exact signless integer sequences over sec.decimal.parts and
    sec.decimal.from_parts:
      - the working domain is four times the coefficient width (256 bits
        for decimal, 512 for decimal128);
      - no binary float, helper call, allocation or nsw/nuw assumption is
        used;
      - the scale and the failure reasons are exactly the ones Sema planned.
    The (candidate, failed, reason) results keep their guarded failure CFG,
    and every value keeps its decimal type, including named and distinct
    identities. Constants, storage and transport stay for sec-lower-decimals.
  }];
  let dependentDialects = ["mlir::arith::ArithDialect", "mlir::cf::ControlFlowDialect"];
}

def SecLowerDecimals : Pass<"sec-lower-decimals", "mlir::ModuleOp"> {
  let summary = "Lower exact Sec decimals to their {coefficient, scale} carriers";
  let description = [{
    !sec.decimal becomes the literal struct {i64, i32} and !sec.decimal128
    {i128, i32} (layout.md § 19), through signatures, calls, branches, local
    storage (an entry-block stack slot) and Result/union payloads.
    sec.const.decimal builds the carrier, and sec.decimal.parts and
    sec.decimal.from_parts read and build its fields. Decimal operations that
    sec-lower-decimal-core has not lowered yet are lowered here directly onto
    the carrier with the same exact sequences.
  }];
  let dependentDialects = ["mlir::arith::ArithDialect", "mlir::LLVM::LLVMDialect",
                           "mlir::cf::ControlFlowDialect"];
}

def SecLowerFailureEndpoints : Pass<"sec-lower-failure-endpoints", "mlir::ModuleOp"> {
  let summary = "Lower deterministic Sec failures to the minimal panic endpoint";
  let description = [{
    Gives arithmetic failure reasons their i8 code and replaces every
    non-returning Sec failure terminator (fail.arithmetic, fail.bounds,
    fail.reference_generation, synthesized unreachable) by the minimal
    hosted panic endpoint: llvm.intr.trap followed by llvm.unreachable.
  }];
  let dependentDialects = [
    "mlir::arith::ArithDialect",
    "mlir::LLVM::LLVMDialect"
  ];
}

def SecLowerCommandEntry : Pass<"sec-lower-command-entry", "mlir::ModuleOp"> {
  let summary = "Generate the hosted startup adapter for command main";
  let description = [{
    Finds the source-level command entry `fn main() int` by its Sec function
    identity and generates the platform entry symbol `main` returning the
    termination status as the C int of the hosted target.
  }];
  let options = [
    Option<"entry", "entry", "std::string", "\"main::main()\"",
           "Sec function identity of the command entry">
  ];
  let dependentDialects = [
    "mlir::arith::ArithDialect",
    "mlir::func::FuncDialect"
  ];
}

def SecOutlineTestEvents : Pass<"sec-outline-test-events", "mlir::ModuleOp"> {
  let summary = "Turn test events into calls of private event sinks";
  let description = [{
    First step of a TestCompilationPlan lowering: each sec.test.event becomes
    a call of a private sink declaration with constant kind, TestId and
    AssertionId operands, so its value operand follows the ordinary type
    conversions of call arguments. sec-lower-test-harness replaces the calls.
  }];
  let dependentDialects = ["mlir::arith::ArithDialect", "mlir::func::FuncDialect"];
}

def SecLowerTestHarness : Pass<"sec-lower-test-harness", "mlir::ModuleOp"> {
  let summary = "Generate the static test harness and hosted test-event transport";
  let description = [{
    For a TestCompilationPlan artifact: every sec.test.event becomes one fixed
    16-byte record {kind, TestId, AssertionId, payload} written to the hosted
    provider channel (file descriptor 3), and a generated platform `main`
    runs each sec.test_entry function once in TestId order, reporting run
    and test start/finish events. Before each test it reads one byte from the
    gate (file descriptor 4); end of file stops scheduling further tests.
    No heap, registry or reflection.

    A plan with several test modules links one harness (testing.md §§ 26.3,
    32): each test module is lowered with `runner` to a public function of
    that name running its own entries in TestId order and returning false
    when the gate stopped scheduling; the module lowered without `runner`
    generates `main`, which runs its own entries and then calls the external
    `runners` (comma-separated, in plan order) until one stops. `test-count`
    is the number of tests the whole run reports in RunStarted; -1 counts
    this module's entries.
  }];
  let options = [
    Option<"runner", "runner", "std::string", "\"\"",
           "Generate this public runner function instead of main">,
    Option<"runners", "runners", "std::string", "\"\"",
           "Comma-separated external runner functions main calls in order">,
    Option<"testCount", "test-count", "int64_t", "-1",
           "Tests reported by RunStarted; -1 counts this module's entries">
  ];
  let dependentDialects = [
    "mlir::arith::ArithDialect",
    "mlir::cf::ControlFlowDialect",
    "mlir::func::FuncDialect",
    "mlir::LLVM::LLVMDialect"
  ];
}

def SecLowerStaticStorage : Pass<"sec-lower-static-storage", "mlir::ModuleOp"> {
  let summary = "Lower Sec static storage to LLVM globals";
  let description = [{
    After integer lowering, each sec.static.global becomes an internal LLVM
    global with its exact constant initial value (constant when immutable),
    and sec.static.load/store become loads and stores through its address.
  }];
  let dependentDialects = ["mlir::LLVM::LLVMDialect"];
}

// Rules: rules/platform/ffi.md — §§ 26-27;
// rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 22, 44.
def SecExpandCVariadics : Pass<"sec-expand-c-variadics", "mlir::ModuleOp"> {
  let summary = "Give every kind of C variadic call a declaration with all its arguments";
  let description = [{
    A call with extra arguments gets a private declaration of the same foreign
    symbol whose parameters are the declared ones and the promoted extras, and
    whose sec.abi.call_plan is the call's own. Later passes convert types and
    lower the call like any other; sec-bind-foreign-symbols turns the copies
    back into variadic calls of the one symbol.
  }];
  let dependentDialects = ["mlir::func::FuncDialect"];
}

// Rules: rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 33-40, 44;
// rules/mlir/lowering-versions/sec_mlir_lowering_v21.md — §§ 3-6, 11.
def SecLowerCallABI : Pass<"sec-lower-call-abi", "mlir::ModuleOp"> {
  let summary = "Give functions, calls, entries and returns the physical contract of their call plans";
  let description = [{
    Rewrites every function with a resolved sec.abi.call_plan, and every call
    of it, to the physical parameters and results of that plan: hidden return
    storage first, then the allocation context, then the source parameters in
    order. The sec.abi operations move values between the two forms. No type
    is classified here; a plan that disagrees with a value's size is an error.
    A function whose plan is unresolved keeps its value signature.
  }];
  let dependentDialects = ["mlir::LLVM::LLVMDialect", "mlir::func::FuncDialect"];
}

// Rules: rules/mlir/packages/sec-mlir-dialect_package25.md — § 44.
def SecVerifyABILowering : Pass<"sec-verify-abi-lowering", "mlir::ModuleOp"> {
  let summary = "Verify that lowered signatures, calls, entries and returns have exactly the transport of their plans";
}

// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — §§ 5-9, 13.
def SecLowerABITransport : Pass<"sec-lower-abi-transport", "mlir::ModuleOp"> {
  let summary = "Expand sec.abi transport operations to stack storage, loads and stores";
  let dependentDialects = ["mlir::LLVM::LLVMDialect"];
}

// Rules: rules/platform/abi.md — §§ 13-14.
// Rules: rules/declarations/interfaces.md — § 7.2;
// rules/mlir/lowering-versions/sec_mlir_lowering_v25.md — §§ 4-5.
def SecLowerInterfaceDispatch : Pass<"sec-lower-interface-dispatch", "mlir::ModuleOp"> {
  let summary = "Read the callee of each call through an interface view from its table";
  let description = [{
    Runs directly after sec-lower-references. A sec.call.direct of a slot
    declaration takes the slot's code address as its first operand and the
    object's address instead of the view; the declaration is marked
    sec.dispatched_callee. Definitions end here and tables lose their types.
  }];
  let dependentDialects = ["mlir::LLVM::LLVMDialect"];
}

def SecLowerInterfaceTables : Pass<"sec-lower-interface-tables", "mlir::ModuleOp"> {
  let summary = "Dispatch tables as internal LLVM constants";
  let dependentDialects = ["mlir::func::FuncDialect", "mlir::LLVM::LLVMDialect"];
}

// Rules: rules/platform/ffi.md — §§ 3, 9; rules/compiler/linking.md — § 24.
def SecBindForeignSymbols : Pass<"sec-bind-foreign-symbols", "mlir::ModuleOp"> {
  let summary = "Give each foreign declaration the symbol its source names";
  let description = [{
    A foreign declaration takes its sec.link_name, or its source name, as
    symbol. A second declaration of the same symbol, such as one the runtime
    lowering created, is shared when both have one type and an error
    otherwise.
  }];
  let dependentDialects = ["mlir::arith::ArithDialect", "mlir::LLVM::LLVMDialect"];
}

def SecAttachCallTransport : Pass<"sec-attach-call-transport", "mlir::ModuleOp"> {
  let summary = "Repeat the byval, sret, alignment and extension attributes of each callee on its LLVM calls";
}

// Rules: rules/compiler/linking.md — §§ 12-14.
def SecHideModuleSymbols : Pass<"sec-hide-module-symbols", "mlir::ModuleOp"> {
  let summary = "Keep Sec definitions out of the binary's exported symbols";
  let description = [{
    A definition other modules use keeps external linkage, so their objects
    link to it, and gets hidden visibility, so the linked binary does not
    export it. Only the process entry keeps default visibility: source
    visibility never exports a symbol.
  }];
}

// Rules: rules/memory/layout.md — § 12; rules/platform/volatile.md — § 33.
def SecLowerAggregateMemory : Pass<"sec-lower-aggregate-memory", "mlir::ModuleOp"> {
  let summary = "Copy and clear large aggregates as memory instead of as LLVM values";
  let description = [{
    Replaces ordinary loads and stores of an array or struct larger than 256
    bytes by memcpy, memmove, memset and element accesses. A copy that is only
    read before anything writes is dropped, so reading one element does not
    copy its array. Volatile and atomic accesses are never changed.
  }];
  let dependentDialects = ["mlir::LLVM::LLVMDialect"];
}

// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 17.
def SecKeepWideFloatConstants : Pass<"sec-keep-wide-float-constants", "mlir::ModuleOp"> {
  let summary = "Write f80 and f128 constants as the bits of an integer";
  let description = [{
    The textual form of the module reads a decimal float through a double. A
    wide constant that a double cannot hold becomes the bitcast of an integer
    with the same bits, in functions and in global initializers.
  }];
  let dependentDialects = ["mlir::LLVM::LLVMDialect"];
}

// Rules: rules/memory/allocation.md — §§ 22(1), 27; rules/memory/arena.md — § 10(4).
def SecDropUnusedHelpers : Pass<"sec-drop-unused-helpers", "mlir::ModuleOp"> {
  let summary = "Drop the compiler's private helpers that no emitted code reaches";
  let description = [{
    Removes each module-private `__sec_` function and constant that nothing
    outside the helpers reaches, and the declarations only such helpers named.
    A program that never allocates then names no heap symbol. Definitions and
    declarations of the program itself are never removed.
  }];
  let dependentDialects = ["mlir::LLVM::LLVMDialect"];
}

def SecFinalizeForLLVM : Pass<"sec-finalize-for-llvm", "mlir::ModuleOp"> {
  let summary = "Reject unlowered Sec constructs and drop Sec metadata";
  let description = [{
    The single gate between Sec semantics and standard LLVM conversion: any
    remaining Sec operation or type is a hard error naming the construct the
    lowering path does not support yet. Otherwise the module receives the
    target triple and every sec.* attribute is removed.
  }];
}

#endif // SEC_CONVERSION_SECTOLLVM_PASSES_TD
