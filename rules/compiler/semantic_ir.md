# Semantic IR

- Status: Normative
- Created: 2026-09-03
- Last updated: 2027-01-02 (§ 89(5): LLVM IR payload boundary); 2027-01-01 (§§ 123(3), 123A(2), (4), (5) atomic objects and their lowering); 2027-01-01 (§ 89(4) inline assembly contract); 2026-12-30 (§ 132 callable copy classification and selected reference validity); 2026-12-29 (§ 131 MLIR function bodies); 2026-12-29 (§§ 126–130 read without the historical package amendments; § 74(5)–(7) function values and closures; § 44(4b) records of a defer region); 2026-12-27 (§ 38(5) run-time availability tests; § 44(4a) `cleanup.restore`); 2026-12-13 (P20 float amendment in §§ 58–59, 124); 2026-12-03 (§ 126.17 fallible element replacement, MD-124); 2026-12-01 (Amendment Owner, Sec 0.1.1); 2026-11-30 (§ 28(7) MD-130 static storage ownership); 2026-11-30 (Amendment block-expression result continuation); 2026-11-30 (§ 127(MD-135) Append transaction facts); 2026-11-25 (§ 51(6)–(8) Arena Reset exhaustion, MD-140); 2026-11-24 (§ 123B atomic capability evidence, MD-095); 2026-11-19 (§ 20(5)–(6) affine and logarithmic conversion plans, MD-048); 2026-11-18 (§ 127 owning dynamic arrays, P18 sync § 22); 2026-11-01 (§ 27A(7)–(9) pack forwarding, generic owners and returned references, MD-117; § 25 generic error channels, MD-120); 2026-10-31 (§ 27A(5) pack loops; § 21(11) hardware binding roots; § 21(12) hardware variants and operations); 2026-10-30 (§ 21(9) MD-113 shadow knowledge; § 21(8) MD-112 specialized hardware write requests); 2026-10-28 (§ 71(6) error-pattern plans, reachable-state proofs and Some construction, MD-029/MD-042/MD-102; §§ 58(6)–58(7) decimal plans and ArithmeticError, MD-066/MD-067); 2026-10-27 (§ 27A MD-117 heterogeneous variadic type packs; §§ 10(12), 28(6), 45(12a), 126.22(1) MD-115/MD-116 static roots and returned range origins; § 21(7) MD-114 register serialization); 2026-10-19 (§ 126 slice semantic values and § 106(5) version distinction; P16-05)
- Document revision: 2.0
- Sec language version: 0.1.1
- Canonical path: `rules/compiler/semantic_ir.md`
- Replaces: `rules/compiler/semantic_ir.txt`
- Repository baseline reviewed: `998d8d1` (latest publicly verifiable `main` while this revision was prepared; the current Iterator[T] design is incorporated as a later project decision)

---

## § 1 Purpose and authority

§ 1(1) Sec Semantic IR is the canonical typed representation of a semantically valid Sec program after frontend semantic analysis and before Sec MLIR lowering.

§ 1(2) Semantic IR represents what the validated program means.

§ 1(3) The AST represents how the program was written.

§ 1(4) Sec MLIR represents how validated meaning is progressively lowered.

§ 1(5) LLVM IR or another target backend represents target implementation details.

§ 1(6) Semantic IR must not redefine Sec language semantics.

§ 1(7) Semantic IR must not depend on source syntax that has already been semantically resolved.

§ 1(8) Semantic IR generation must fail when unresolved semantic errors remain.

§ 1(9) Semantic IR is the final compiler-owned authority for validated Sec semantics before lowering begins.

§ 1(10) Specialized language rulebooks remain authoritative for their source semantics; this rulebook defines which semantic facts and operations must survive into the canonical IR.

---

## § 2 Position in the compiler

§ 2(1) Semantic IR is produced only after all analyses required to validate the represented operation have completed.

§ 2(2) Depending on the construct, required frontend work may include:

```text
parsing
name resolution
type resolution
generic/interface conformance resolution
compile-time evaluation
control-flow validation
ownership analysis
copy/move classification
borrow analysis
lifetime analysis
escape analysis
destruction/cleanup planning
error/try resolution
effect analysis
allocation-context resolution
storage/reference analysis
transferability/concurrency analysis
target-independent platform validation
target-plan resolution where semantically required
```

§ 2(3) A later pass may refine representation facts without rerunning source-level semantic resolution.

§ 2(4) Lowering must consume Semantic IR facts rather than rediscover Sec semantics from AST naming patterns, LLVM types, or backend behavior.

---

## § 3 Primary goals

§ 3(1) Semantic IR must:

```text
represent Sec semantics independently of source spelling
use canonical semantic identities
make ownership-changing operations explicit
make availability-changing operations explicit
make destruction and cleanup explicit
make control flow explicit
make failure and panic edges explicit where relevant
preserve reference/storage validity facts
preserve effect and trust facts
preserve target/platform semantic requirements
preserve source provenance
support deterministic verification
provide stable input to Sec MLIR lowering
support compiler/LSP diagnostic inspection
remain independent of LLVM representation
```

§ 3(2) Semantic IR is not an untyped instruction stream.

§ 3(3) Semantic IR is not a direct copy of the AST.

§ 3(4) Semantic IR is not LLVM IR.

§ 3(5) Semantic IR is not an optimization-specific machine representation.

---

## § 4 Required module invariants

§ 4(1) Every Semantic IR module must satisfy at least:

```text
every symbol reference is resolved
every represented value has a canonical type
every direct call has a resolved target identity
every indirect call has a resolved callable contract
every method/property/interface operation is semantically resolved
every generic use has a concrete or canonical specialization strategy
every ownership transfer is explicit
every semantic copy is explicit until proven erasable
every semantic move is explicit
every Place availability transition is explicit or canonically recoverable
every required destruction point is explicit or represented by a cleanup plan
every reference has a canonical origin/storage dependency
every borrow was validated
every block target exists
every block terminates explicitly
every branch argument matches the destination semantic state
every return satisfies the resolved callable contract
every unsafe operation has validated unsafe context/provenance
every FFI call has a resolved ABI/linkage contract
every runtime check has resolved failure semantics
every panic-producing operation has a stable panic reason/contract where required
every target-dependent semantic operation has sufficient CompilationPlan facts
every readable defaulted value is initialized
no unresolved source-level overload/member/iterator discovery remains
```

§ 4(2) Violation of a Semantic IR invariant after successful frontend validation is an internal compiler error.

---

## § 5 Module representation

§ 5(1) A Semantic IR module may contain:

```text
module identity
source-file identities
imports/exports
symbol table
type declarations
static/global declarations
function declarations/definitions
extern declarations
interface/conformance metadata
generic templates where retained
concrete specializations
compiler-known semantic identities
target/profile restrictions
build-condition results
source-location tables
effect summaries
separate-compilation summaries
```

§ 5(2) A Semantic IR module must not contain LLVM type objects or LLVM instructions.

§ 5(3) Imported semantic facts must be validated/version-compatible before being used as proof.

---

## § 6 Symbol identity

§ 6(1) Every declaration receives a unique semantic symbol identity.

§ 6(2) Symbol identity distinguishes declarations with identical source names in different scopes/modules.

§ 6(3) Semantic IR references use symbol identities rather than repeated name lookup.

§ 6(4) Display names remain available for diagnostics/debugging.

§ 6(5) Stable cross-compilation identities may additionally exist for:

```text
exported symbols
public types
concrete generic specializations
compiler-known declarations
linker-visible symbols
incremental compilation artifacts
generated platform artifacts
```

§ 6(6) Cross-compilation identity must not depend on process-local pointer values or nondeterministic map order.

---

## § 7 Type identity

§ 7(1) Semantic IR uses canonical Sec type identities.

§ 7(2) Canonical types include all Sec 0.1 scalar, aggregate, reference, callable, interface, collection, shaped, error, unit, register, platform, and compiler-known types.

§ 7(3) Type identity remains semantic even when multiple types later share one machine representation.

§ 7(4) Named/distinct types must not be silently reduced to their carrier/base type.

§ 7(5) Physical representation must not replace semantic identity before all semantic consumers are complete.

---

## § 8 Type facts

§ 8(1) A canonical Semantic IR type record or equivalent service preserves where relevant:

```text
TypeID
nominal identity
base/carrier relationship
signedness
semantic numeric width
target-sized status
mutability semantics
copy classification
move-only status
destruction classification
defaultability
field/variant definitions
generic arguments
interface/conformance facts
unit semantics
register bit layout
reference category
collection/shaped metadata
ABI/layout requirements
unsafe-callable status
callable receiver/parameter ownership modes
```

§ 8(2) Plan-resolved physical layout may be referenced rather than embedded directly.

---

## § 9 Values

§ 9(1) Every Semantic IR value has:

```text
ValueID
canonical type
defining operation or parameter origin
ownership/value classification where relevant
source provenance where applicable
```

§ 9(2) Values may represent:

```text
function/block parameters
constants
owned values
borrowed references
raw pointers
aggregate values
Result/Option values
closure values
task/thread/process handles
Arena state values
collection/shaped descriptors
control-flow merge values
compiler-known semantic tokens
```

§ 9(3) Semantic IR should use SSA-style values where practical.

§ 9(4) Source mutability does not require mutable SSA values.

---

## § 10 Places and semantic locations

§ 10(1) Semantic IR must preserve canonical Place/location identity wherever ownership, borrowing, mutation, destruction, races, storage validity, or diagnostics depend on it.

§ 10(2) A Place identity consists conceptually of:

```text
root semantic identity
projection path
storage identity where materialized
```

§ 10(3) Projections may include:

```text
field
constant index
dynamic index
range/view
variant payload
dereference
compiler-known projection
```

§ 10(4) Place identity must not be reconstructed from source spelling after Sema.

§ 10(5) Place relationship facts use the one canonical relationship domain `Same`, `Disjoint`, `Contains`, `ContainedBy`, `PotentiallyOverlapping`, or `Unknown`; borrowing and later ownership/data-race passes consume this common result.

§ 10(6) Semantic IR distinguishes value, storage, Place, reference, and raw pointer. A Place is an addressable semantic path, never a runtime numeric address.

§ 10(7) Place roots use stable compiler root identities; source spelling is diagnostics metadata only. A root may be a local, parameter, static, addressed storage, allocation, declared foreign storage, or another compiler-recognized storage domain.

§ 10(8) Projection information includes stored field identity, constant index, dynamic index identity, union variant payload identity, and safe-reference dereference. Constant Place indexes use arbitrary precision and are never truncated to a host integer width.

§ 10(9) A known Place/root may carry a storage identity distinct from numeric address, source name, allocation size, and epoch value. Address reuse does not silently reuse stale semantic identity.

§ 10(10) A reference may depend on an invalidation domain whose semantic identity is independent of address; a validity epoch describes one live incarnation of that domain.

§ 10(11) Struct fields and fixed-array elements can be borrowed without copying the whole aggregate. Dynamic fixed-array element Places require the fixed-array bounds semantics, evaluated on one array Place and one index. A union payload Place is valid only under the active-variant proof for the same union storage. Physical offsets are not selected.

§ 10(12) *Static Place roots (MD-116, 2026-10-27; `rules/corrections/applied/MD-116-static-place-root-mlir-correction-20261027.md`).* A `place.static-root` names a `Static` by its module-local `StaticID`. It keeps its own independent `PlaceRootID` and `StorageIdentityID`. None of the three is derived from another, from a source name or from a symbol. In Sec MLIR the root is `sec.place.static` (dialect v11.41.3), a zero-operand root that creates no storage, temporary or pointer and reads no value.

---

## § 11 Constants

§ 11(1) Semantic IR constants use Sec semantics, not host-language arithmetic.

§ 11(2) Constants may include:

```text
integer
decimal
floating-point
bool
char/rune
string
enum
aggregate
unit
address
compiler-known identity
target-sized constant
```

§ 11(3) Integer constants retain arbitrary precision as needed until checked target/value conversion.

§ 11(4) Target-sized constants use the selected target, never compiler-host width.

§ 11(5) `null` is represented only where the owning raw/FFI semantics permit it.

---

## § 12 Compile-time values

§ 12(1) Compile-time-only values do not become runtime operations unless they intentionally materialize runtime data.

§ 12(2) Semantic IR may retain compile-time metadata for:

```text
specialization identity
generic value substitution
layout/target selection
units
registers
attributes
diagnostics
debug information
constant proof
```

§ 12(3) Semantic CTE consumes canonical typed Semantic IR preserving resolved
callable/member identities, control flow, ownership/borrow legality, effects,
concrete generic identity, and source provenance. It must not redo source Sema
from raw AST. Because semantic CTE is a service used while semantic facts are
formed, its requests may occur before the whole program's Semantic IR is
complete; lowering does not rerun it.

§ 12(4) Compile-time declarations with no runtime representation may be omitted from runtime lowering.

---

## § 13 Struct definitions

§ 13(1) Struct representation uses canonical semantic field identities.

§ 13(2) `StructFieldID` is a declaration-order semantic identity local to one nominal struct definition.

§ 13(3) `StructFieldID` is not a physical byte offset.

§ 13(4) A struct definition retains where relevant:

```text
TypeID
SymbolID
concrete generic arguments
declaration-order stored fields
field tags/annotations
copy/destruction/defaultability facts
optional ResolvedLayout identity
source provenance
synthetic-origin metadata where compiler-generated
```

§ 13(5) Properties and non-storage members are excluded from stored-field layout.

§ 13(6) A definition from `extern "C"` retains its foreign ABI, and whether the C type is incomplete. An incomplete definition has no fields and no layout, and no by-value operation may use its type (`rules/platform/ffi.md` §§ 15–17).

§ 13(7) A raw pointer in a field may have the definition's own type as pointee. The type table then holds a cycle through that pointer; every such cycle passes a raw pointer.

---

## § 14 Struct construction plans

§ 14(1) Struct literals are built from immutable Sema-resolved plans.

§ 14(2) A plan preserves source evaluation order independently of declaration-order final field materialization.

§ 14(3) Every stored field has exactly one final semantic origin such as:

```text
explicit source field
spread field
canonical default
```

§ 14(4) Transfer action per field must already be resolved.

§ 14(5) Semantic IR must not depend on synthesized legacy AST default nodes.

§ 14(6) Construction exposes no uninitialized semantic field.

---

## § 15 Struct operations

§ 15(1) Semantic IR supports distinctions equivalent to:

```text
StructConstruct
StructSpreadFields
StructExtractField
StructBorrowField
StructReplaceField
StructMoveField
StructCopyField
StructDestroyRemaining
```

§ 15(2) Exact operation names are implementation details.

§ 15(3) Field extraction/replace uses semantic field identity rather than physical offset.

§ 15(4) Functional aggregate replacement must remain distinct from in-place storage replacement when ownership/destruction behavior differs.

---

## § 16 Arrays, slices, and ranges

§ 16(1) Arrays retain element type and compile-time length.

§ 16(2) Safe slices/views retain:

```text
element type
storage/reference origin
length/extent
mutability authority
bounds
lifetime/storage dependency
```

§ 16(3) Index operations distinguish checked, proven-safe, and explicitly unsafe/unchecked forms.

§ 16(4) Range values preserve inclusive/exclusive bound semantics until canonical iteration/index lowering has made them explicit.

§ 16(5) Slice/view creation does not imply ownership of backing storage.

§ 16(6) The detailed borrowed-slice value, range, validity, Place and verifier contract is § 126. Owning dynamic `T[]` remains a separate semantic category.

---

## § 17 Strings

§ 17(1) Strings remain semantically distinct from byte arrays and foreign C strings.

§ 17(2) String values retain encoding/semantic identity, ownership/materialization facts, and required storage/reference dependencies.

§ 17(3) String literals may reference immutable static backing.

§ 17(4) String materialization/allocation effects remain explicit.

§ 17(5) Conversion to foreign strings remains an explicit FFI operation.

§ 17(6) A runtime string concatenation or interpolation is one materialization operation, with its source-selected failure mode (`try` or panic, MD-039), producing one `string`, represented from the frontend `StringConcatPlan`. Semantic IR must not introduce observable intermediate strings for individual concatenation steps, and it must represent the materialization's failure as the mode the source selected: the ordinary error flow under `try`, otherwise a non-returning panic for `+` and `+=`.

§ 17(7) A concatenation or interpolation fully resolved at compile time is represented as static string data and carries no runtime failure.

§ 17(8) Runtime string materialization uses the canonical active allocation context of `rules/memory/allocation.md`; Sec 0.1 defines no string-specific allocator or allocation domain. The frontend resolves that context before Semantic IR, and Semantic IR preserves the resolved allocation domain or context together with the ordinary failure channel (`AllocationError`), ownership facts, and lifetime facts required by lowering. Lowering consumes these facts and must not choose an allocator independently, and it must not repair an insufficient allocation lifetime by silently reallocating the result into another domain. Until Semantic IR represents string materialization, a runtime materialization is an explicit unsupported-lowering case (MD-004; `rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md` §§ 5.10–5.17).

§ 17(9) A string range (MD-126, `rules/corrections/applied/MD-126-borrowed-string-ranges-rune-iteration-applied-20261105.md`) is represented as a resolved `StringView` plan carrying the source origin, the normalized rune range, the range-validity and failure plan (`panic.bounds`/`slice-range` or `try` `RangeError`), the hidden byte cursor or boundaries where needed, and non-owning, non-allocating effects. Its endpoints are UTF-8 scalar boundaries. Returned-slice origin metadata may be reused where valid, but a view is never represented as `ref rune[]` or as contiguous stored `rune` elements.

§ 17(10) Iteration over a `StringView` uses the same string-family scalar decoding and loop lowering path as `string` iteration and yields `rune` values. `StringView.ToString()` is an explicit materialization under § 17(8); range creation and traversal are not.

---

## § 18 Collections

§ 18(1) Semantic IR must represent compiler-known collection semantics explicitly until safely lowered.

§ 18(2) Relevant collection categories include at least:

```text
list
map
set
vector
```

and other canonical Sec collection categories.

§ 18(3) Collection values retain where relevant:

```text
collection kind
element/key/value type
ownership classification
backing-storage identity
length/capacity semantics
allocation context/domain
mutation/invalidation contract
iterator/view dependency
effects
```

§ 18(4) A compiler-known collection operation must not be reconstructed from a generic method name after Sema.

§ 18(5) Structural mutation that can invalidate references/iterators must remain distinguishable from element mutation.

---

## § 19 Shaped values

§ 19(1) Semantic IR must represent shaped types without flattening their semantic structure prematurely.

§ 19(2) Relevant categories include:

```text
matrix
tensor
tensor_view
other canonical fixed/dynamic shaped forms
```

§ 19(3) Shaped values retain where relevant:

```text
element type
rank
shape
strides
layout
memory space
ownership/view relationship
bounds
broadcast status
allocation/materialization effects
```

§ 19(4) Scalar indexing that changes rank and range indexing that preserves dimensions must remain semantically distinguishable.

§ 19(5) Borrowed shaped views remain non-owning and retain backing-storage/reference dependency.

§ 19(6) Shape compatibility checks and their recoverable/panic semantics remain explicit until proven/eliminated.

---

## § 20 Units

§ 20(1) Unit semantics remain attached until every unit-sensitive operation has been validated and made explicit.

§ 20(2) Semantic IR preserves where relevant:

```text
carrier
unit identity
structural factors
dimension
category
kind/system
transform
scale
offset/origin
log parameters
point/difference role
conversion plan
exactness
```

§ 20(3) Named and structurally equivalent units may remain semantically distinct.

§ 20(4) Unit erasure is permitted only after all unit-dependent semantics are explicit/proven.

§ 20(5) An affine or logarithmic unit conversion is an explicit conversion plan and never a scale-only operation. The plan carries the facts of `rules/types/units.md` § 22.4(1): source and target unit identity and role, transform kinds, canonical dimension and Kind, origin compatibility, exact Scale and Offset, source and destination base and factor, `Reference` presence and reference domain, normalized exact reference values, source and target numeric carriers, the effective numeric strategy, any explicit rounding mode, the known domain and representability proofs, and the compile-time or runtime error classification. Exact normalized mathematical constants are semantic values; a public `decimal` projection or a source-text string never serves as plan identity.

§ 20(6) The plan keeps its failure and effect information (`ConversionError.OutOfRange`, `PrecisionLoss`, `NonFinite` and `InvalidDomain` where the conversion remains runtime-fallible) and its source positions. Lowering consumes the validated plan: it may fold and compose conversions but performs one final rounding, never two independently rounded intermediates, and it cannot bypass a required check. A plan with an unresolved or invalid logarithmic relationship is rejected before lowering and is never turned into a scale-only plan.

*Implementation note (2026-12-14).* An unnamed quantity is a named type over its numeric carrier whose identity is `unit::<carrier><<unit>>` and which carries the facts of § 20(2) (unit identity, factors, dimension, categories, Kind, transform, exact scale and offset, origin, logarithmic parameters, role); unit identity has no bits, so `named.convert` reads and publishes the carrier. An implicit fixed conversion is `unit.convert` and a rounded one `unit.to-integer`, each on the carriers with its explicit plan (exact factor and offset, proof or rounding, proven interval, source and target quantities), and Sec MLIR keeps them as `sec.unit.convert` and `sec.unit.to_integer` until SecToLLVM computes them exactly. An operator over quantities works on the carriers and publishes the result quantity Sema derived. A runtime `duration(q)` is `unit.to-integer` into the nanosecond field; its kind `exact` (no rounding mode) adds the `PrecisionLoss` reason after `OutOfRange` (temporal.md § 5.7(2)). `unit.round` (`sec.unit.round`, 2026-12-26) is the same exact transform into a decimal or binary-float carrier, or from a binary float into an integer. Its reasons are, in order, `NonFinite` (a binary-float source of another target), `OutOfRange` (absent for an exact decimal target) and `PrecisionLoss` (kind `exact` only); a conversion Sema proved has the candidate as its only result.

*Implementation note (2026-12-26).* The core temporal types `date`, `time`, `datetime` and `duration` are the structs `sec/core` declares (`rules/types/temporal.md` § 2). One evaluation of the core-only `_now` is `clock.read-utc`: no operands, the `int32` epoch day and the `uint64` nanoseconds since midnight as results, followed by the `struct.construct` of `datetime`. The builder requires `UTCWallClock` to be supported and enabled in the selected plan and reports `S1318` otherwise; only reachable bodies are built, so a program that does not read the clock needs no capability.

---

## § 21 Registers

§ 21(1) Register types retain their semantic bit layout and access contracts.

§ 21(2) Semantic IR preserves:

```text
register width
field identities/bit ranges
reserved ranges
field units
permissions
special read/write semantics
volatile/hardware contract
address/resource identity where bound
```

§ 21(3) Register field access is represented as semantic register/hardware operations, not inferred later from integer masks.

§ 21(4) *Register value and hardware operation distinction (MD-077, 2026-10-22; `rules/corrections/applied/md077-register-semantic-ir-final-decision-20261022.md`).* A nominal `register[N]` used as a detached value is represented by typed, effect-free field extraction and update operations preserving register type identity, field paths, bit layout, enum and range facts. A hardware-bound register is represented by a distinct resolved binding/resource identity and effectful logical hardware operations through an authorized type-owned implementation. These operations preserve field permissions, specialized read/write behaviors, shadow intent/knowledge, physical access plan, resource/endpoint aliases, footprints, ordering, completion, access authority, fault behavior and provenance. External hardware register endpoints are not ordinary `Place` roots and do not permit `ref` or `ref mut` to their bits. Separately allocated ordinary implementation state remains eligible for regular Place/reference operations. The compiler validates logical register operations before target-aware lowering; lower stages shall not reconstruct field behavior from integer bit masks or numeric addresses.

§ 21(5) The canonical operation families are:

| Operation | Inputs → outcome | Effects |
|---|---|---|
| `register.value.extract` | detached `T`, validated field path → field value | pure |
| `register.value.update` | detached `T`, field path, range-validated value → `T` | pure |
| `register.hw.bind` | binding, nominal `T`, resource/endpoint → `HardwareInstance[T]` identity | authority association; no physical I/O |
| `register.hw.observe` | instance, read projection, verified plan → observed value or fault continuation | external observation; may be destructive |
| `register.hw.request_write` | instance, field path, validated request, verified plan → completion/intent or failure continuation | hardware write or pending intent |
| `register.hw.shadow_observe` / `shadow_intent` / `shadow_invalidate` | instance/shadow group → updated knowledge / pending intent | software shadow state |
| `register.hw.commit` | instance/shadow group, pending intents, verified plan → completion or failure | hardware operation only when intents are pending |

§ 21(6) *Register bit-pattern conversions (MD-110, 2026-10-25; `rules/corrections/applied/md110-register-bit-pattern-conversion-ir-20261025.md` § 7).* The detached value family also has three pure operations:

| Operation | Inputs → outcome | Effects |
|---|---|---|
| `register.value.fits-bits` | resolved primitive integer, destination `RegisterTypeID` and width `N` → bool satisfying the bit-pattern fit rule (`registers.md` § 12.3) | pure |
| `register.value.from-bits` | resolved integer, established fit proof (`constant`, `source-domain`, or `guarded` by a dominating successful `fits-bits` of the same operand and destination) → detached `T` | pure on its verified success path |
| `register.value.to-bits` | detached `T`, signed or unsigned integer result of width `W >= N` → integer: zero-extended or sign-extended from bit `N-1` | pure, total |

`from-bits` is exact and never an unchecked truncation. A runtime-checked conversion branches on `fits-bits`: the false edge reaches the already resolved checked-conversion failure continuation, before any register value exists. `bit[N](x)` stays the integer bit extraction (§ 59) and is not lowered through `from-bits`. All three operations keep the nominal identity, source and result types and widths (resolved through the `CompilationPlan` for target-sized integers), the signedness of the integer endpoint, the proof or interpretation, and provenance. None touches a hardware binding, resource or physical access plan.

Value operations keep `RegisterTypeID`, field-path identities, bit width/offset, allocation order, byte-order contract at serialization boundaries, field value type, enum/unit/range facts and provenance. Hardware operations additionally keep or losslessly reference the identity, field, request, transfer, safety, effect, shadow, authority, failure and trace data of the correction's § 10(2). Builders consume Sema's immutable resolved plans and never re-derive hardware meaning from syntax. The verifier checks category, type and field identity, payload presence, value-width and enum facts, the linkage between resource and instance, effect and plan capability, and that no ordinary Place root is fabricated for a physical resource. It is not a second planner.

§ 21(7) *Register MLIR serialization (MD-114, 2026-10-27; `rules/corrections/applied/MD-114-canonical-register-value-mlir-contract-correction-20261030.md`).* The detached value facts of §§ 21(4)–21(6) are serialized as follows (dialect v11.41.1a; lowering v11.30):
- the module register table, field definitions with their ordinals, offsets, types, effective access, shadow and units, and reserved fields become `sec.registers`;
- the resolved field steps become `sec.field_path`;
- `RegisterWriteProof` becomes `sec.write_proof` (`typed`, `constant` or `interval`).

Semantic IR remains the source of truth. Lowering reconstructs no names, layout or proofs. Since 2026-10-30, `register.value.fits-bits` carries its destination as the `register_type` of `sec.register.fits_bits`, and `int.bit-extract` with the `bit-extraction` basis is transported as `sec.int.bit_extract` (dialect v11.41.2 amendment).

§ 21(8) *Specialized hardware write requests (MD-112, 2026-10-30; `rules/corrections/applied/MD-112-specialized-register-write-non-trigger-and-multibit-correction-20261030.md` § 7).* A `register.hw.request_write` for a `write-one-*`/`write-zero-*` field carries Sema's resolved logical action — clear, set or toggle — and its width-`N` action mask (`registers.md` § 11.3), never the written source pattern for later reinterpretation. A request whose constant mask is all neutral is a logical no-op: the builder emits no `register.hw.request_write` and no `register.hw.shadow_intent` for it. A request whose mask depends on a runtime value keeps that dependence explicit: the physical effect or pending intent is reached only on the path where the mask is nonzero (explicit control flow or an equivalent verified mechanism), and a zero mask never produces an otherwise unrequested write. Pending intent records the action and mask. The verifier rejects a request or intent with an all-zero constant mask, a specialized request without a resolved mask or explicit value dependence, and a plan whose write mask was inferred from the register width; it does not recompute trigger semantics from integer patterns. Explicit whole-register `Write(value)` and ordinary `read-write` field writes are never reclassified as neutral requests. No new operation family is introduced. The MLIR form is `sec.write_action` (`sec_mlir_dialect.md` v11.41.1b; lowering v11.31).

§ 21(9) *Shadow knowledge (MD-113, 2026-10-30; `rules/corrections/applied/MD-113-shadow-knowledge-across-calls-decision-20261030.md` §§ 7, 10).* `register.hw.shadow_known` takes a hardware instance, its `RegisterTypeID` and the complete resolved `RegisterFieldID` path of a field with an effective `shadow` policy, and yields `bool`: whether software holds a complete value for the field from a valid observation or an ordinary intended assignment. It reads only compiler-managed per-instance shadow availability, performs no physical I/O, needs no access plan, and is distinct from `register.hw.observe` and from the `shadow_observe` / `shadow_intent` / `shadow_invalidate` / `commit` transitions, which keep the MD-112 distinction between intended ordinary values and pending action masks. It carries its source location and the availability fact Sema resolved for it (proven known, proven unknown, or runtime). Builders consume Sema's per-member knowledge summaries (`RequiresKnown`, `EnsuresKnown`, conditional `return == true => ShadowKnown`, invalidations, pending-intent and hardware effects) and the per-read availability proof; they never re-derive knowledge. The verifier rejects a shadow field read without an established availability fact, a query on a `noshadow` or reserved field or a non-hardware receiver, and any lowering of the query to a hardware observation. A query may become a constant only where the recorded fact proves its value; otherwise it is a test of bounded compiler-managed metadata such as a known mask. The MLIR form is `sec.hw.shadow_known` (`sec_mlir_dialect.md` v11.41.1c; lowering v11.32).

§ 21(10) *Hardware facts (MD-111, 2026-10-30; `rules/corrections/applied/MD-111-hardware-facts-approved-decision-20261030-20261121.md` § 13(1)).* Hardware operations reference the frozen `CompilationPlan`'s canonical hardware facts by separate identities for address domain, region, resource, endpoint, binding, physical operation and verified operation plan, together with the plan's compatibility, capability, effect, footprint and alias evidence. `register.hw.bind` records the binding's endpoint identity and alias acknowledgement; no operation carries a raw address in place of an endpoint, and no physical operation is lowered without a verified plan. Detached register values stay pure, physical register bits are never `Place`s, and the MD-110/MD-114 register table stays the only register-definition encoding.

§ 21(11) *Binding roots (2026-10-31).* A module's hardware register bindings form its `hardware` table, separate from `statics`: each record is one `register.hw.bind` root with a dense ID, the binding symbol and mutability, the nominal register type `T` (which must have a register definition) and the interned `hardware-instance<T>` type, the alias acknowledgement, the resolver-owned endpoint, resource and region identities (`root:path::name`), the endpoint kind, address domain, domain address, extent, alignment and read/write transfer widths taken from Sema's resolved endpoint fact. The record establishes authority only. A use of the bound instance requires the `register.hw.*` operations of § 21(2) with a verified plan; until those exist it is an explicit unsupported boundary, never an addressed `Place`. The verifier checks identity order, unique symbols, the register/instance pairing, non-empty identities, an admitted endpoint kind (`MemoryMapped` in 0.1), a positive extent and transfer widths within it. Sec MLIR emits each record as a module-level `sec.hw.binding` (dialect v11.41.5); the instance-yielding `sec.hw.bind` comes with the first `register.hw.*` use (MD-077 § 19(5)).

§ 21(12) *Hardware variants and operations (2026-10-31).* A member of `impl T` called on a hardware instance runs its hardware variant `T.M[hardware]`, which is built on demand once per member. Its `self` is the `hardware-instance<T>` authority, passed with the call argument action `hardware-instance` (lent, neither copied nor moved). The call site obtains the authority with `register.hw.bind #N` from the binding root. A hardware-only member, one that calls `Read()`/`Write()`/`IsShadowKnown`, has no software body, and a software-only member is never called on a hardware instance. Inside a hardware variant, and for a binding field reached directly inside `impl T`, Sema's resolved logical requests become:
- a field read: `register.hw.observe field=#k`, followed by `register.hw.shadow_observe` for a shadowed field;
- a field write: `register.hw.request_write`, or `register.hw.shadow_intent` for a shadowed field, with the write proof. A `no-op` request emits no operation (MD-112 § 3(1)), and the value is still evaluated;
- `Read()`: a whole-register `register.hw.observe`, followed by `register.hw.shadow_observe` when the register has shadowed fields;
- `Write()`: `register.hw.commit`;
- `Write(value)`: a whole-register `register.hw.request_write` with `request=write-register`;
- `IsShadowKnown(T.F)`: `register.hw.shadow_known field=#k`, of type bool.

Every request records the request kind, effect, shadow policy, MD-112 action mask and value dependence, and `plan=unverified`, the only plan state admitted until verified MD-111 operation plans exist. The verifier checks the instance operand and its register definition, accessible non-reserved fields, value and result types, the shadow policy of each shadow operation, no write to a read-only field, and the plan state. Nested register field paths, compound assignments and properties on a hardware instance remain explicit unsupported boundaries. Sec MLIR emission rejects any `register.hw.*` operation until its plan is verified (MD-077 § 11(4)).

---

## § 22 Enums

§ 22(1) Enum values retain enum identity and selected member/value semantics.

§ 22(2) String-backed enums preserve their string representation contract rather than being forced to integer representation.

§ 22(3) Bit-backed/open hardware enum semantics remain distinct from closed ordinary enum semantics.

§ 22(4) Enum-to-carrier and carrier-to-enum conversions are explicit.

§ 22(5) Checked conversion validity is preserved until proven/lowered.

---

## § 23 Tagged unions

§ 23(1) Tagged unions retain active-variant semantics independent of later physical layout.

§ 23(2) Semantic operations include construct/test/extract/borrow/move/copy/destroy-active-payload distinctions.

§ 23(3) Safe payload access occurs only after validated variant selection.

§ 23(4) Reachable compiler-known empty state for mutable unions is represented explicitly when canonical union rules permit it.

§ 23(5) Foreign untagged-union access remains an explicit unsafe/FFI operation. The struct definition of a C union is marked as overlapping, so an extraction, replacement or place of one of its fields is a foreign union access. `foreign-union.construct` builds the value from one member; `struct.construct` and field spreading do not apply to it (`rules/platform/ffi.md` § 18).

§ 23(6) The struct definition of a C struct or union lists its bitfields: field identity, base type, width, storage field and first bit. Bitfields that share bytes are fields of one compiler-made register type, which is the type of the first of them; the others keep their field identity with the type `uint8[0]`. A read is `register.value.extract` of the storage field followed by `register.value.to-bits`, and a write is `register.value.update`. No place of a single bitfield exists (`rules/platform/ffi.md` §§ 20, 50).

§ 23(7) A C flexible-array member is the final field of its struct definition, has an array type of length 0 and is marked `flexible`. Its address is `raw-pointer.field` followed by `raw-pointer.element` with index 0 (`rules/platform/ffi.md` § 22).

---

## § 24 Result and Option

§ 24(1) `Result[T,E]` and `Option[T]` retain their semantic alternatives until representation lowering.

§ 24(2) Semantic IR supports explicit construct/test/project operations.

§ 24(3) Consuming `.Ok()`/`.Err()` projections preserve ownership transfer.

§ 24(4) Borrowed projections preserve reference origin/borrow semantics.

§ 24(5) `Option` must not be assumed to be a nullable pointer unless a verified representation pass selects that optimization.

§ 24(6) Result representation must not be replaced by an arbitrary integer/error-code convention before ABI/target lowering.

---

## § 25 Error-root identity

§ 25(1) The compiler-known `error` root remains a semantic assignability relation, not an object-oriented base-class representation.

§ 25(2) Semantic IR preserves:

```text
specific error identity
payload identity
widened/open error-root identity where applicable
precise versus open Result channel
```

§ 25(3) Widening must not lose specific payload/identity facts required by later matching, diagnostics, or lowering.

§ 25(4) Physical error representation is deferred to verified ABI/layout lowering.

§ 25(5) A specialization with `E: error` (MD-120) preserves the exact instantiated error channel: `E = IOError` and `E = error` are distinct specializations, a generic `E` is never treated as an implicitly open `error`, and no representation is invented for it.


---

## § 26 Properties

§ 26(1) Property access remains semantically distinct from field access.

§ 26(2) Semantic IR distinguishes:

```text
property read
infallible property write
fallible property write
compound property update
```

or an equivalent expanded form preserving one receiver evaluation.

§ 26(3) Property operations preserve receiver evaluation order, ownership/borrow effects, setter error edges, cleanup, and defer behavior.

§ 26(4) Lower stages must not infer property semantics from field loads/stores.

---

## § 27 Spread and variadic packs

§ 27(1) Spread semantics remain explicit until normalization preserves:

```text
source evaluated exactly once
destination context
source expansion order
copy/borrow/move action per expansion
struct override order
default application order
no hidden allocation
```

§ 27(2) Native variadic packs remain distinct from arrays/slices/foreign varargs until legal lowering.

§ 27(3) Native variadic packs are call-lifetime, structurally read-only, non-escaping, and do not permit individual move-out unless a canonical rule says otherwise.

§ 27(4) Lowering must not introduce semantic heap allocation merely to materialize a pack.

### § 27A Heterogeneous variadic type packs (MD-117)

§ 27A(1) For a function using a type pack `[...Types]` (`rules/declarations/functions.md` § 38A), Semantic IR preserves at least: the type-pack generic parameter, its ordered resolved type sequence and resolved pack length; each expanded value's concrete type, source position, by-value/shared/exclusive mode and origin; source-order evaluation, spread provenance and the call-transfer-commit boundary; whole-pack ownership transfer and source invalidation (`<-values...`) versus non-consuming spread; the non-escaping pack lifetime, referent lifetime/provenance and return-origin sets; statically expanded loop iterations with their source-level control-flow effects; per-element copy/move/borrow/destruction obligations; and a canonical specialization identity sufficient for incremental compatibility.

§ 27A(2) These facts are verified before lowering. MLIR/LLVM may choose registers, stack slots, direct arguments or other legal physical representations, but never reinterpret source ownership or control flow from the machine representation.

§ 27A(3) A CompilationPlan or target ABI may affect lowering and reuse compatibility, never the pack's semantic type identity; cache reuse fails closed when the specialization or relevant target facts differ.

§ 27A(4) A type-pack template has no executable form of its own. Each selected call demands one concrete function whose identity includes the ordered type sequence, so order and arity select distinct specializations and an identical sequence shares one. Each expanded position is an ordinary concrete parameter, and `values.Len` is that specialization's exact length (2026-10-30).

§ 27A(5) *Pack loops (2026-10-31).* A `for` over the specialization's pack is one `for-pack` loop record. A compiler-generated position cursor of type `uint` starts at 0; the condition is `cursor < N`; the body loads the position and advances the cursor before user code, so `continue` returns to the condition; a dispatch on the position selects one body per position k, each built from the template body with the loop's opaque element `Types[value]` bound to the concrete element k and the loop binding bound to position k's expanded parameter (the index binding is the constant k). Every generic call in that body therefore demands its own specialization per position. `break`, `continue`, `return` and evaluation order use the ordinary loop edges; unrolling is a later optimization. An empty pack yields a loop whose condition is the constant false and that has no body. `for ref mut` reborrows the position's `ref mut` parameter at each use with Sema's plan; `for ref` over an owned position forms `place.value-root` over the parameter and `ref.borrow-shared` with the loop's resolved borrow.

§ 27A(6) *Constant pack indexing (2026-11-01).* `values[k]` has the element type `Types[k]`, bound to the concrete element for the whole specialization, and selects position k's expanded parameter: a reference position is passed, reborrowed or copied like a named holder, and `ref values[k]` over an owned position forms a read-only `place.value-root`. Sema has proved that k exists in every selected call, so no bounds check or runtime index exists.

§ 27A(7) *Pack forwarding (2026-11-01).* A call expanding the specialization's pack through `values...` or `<-values...` is an ordinary direct call of the callee Sema selects for the concrete expanded argument types, including an overload selected per specialization, with one operand per expanded argument in source order after any receiver, so order and arity select the callee's specialization and no runtime sequence exists. The call records `PackForwardFacts`: the pack name, one entry per operand holding the pack position it reads or -1 for an ordinary argument, and whether the spread is the consuming whole-pack transfer. A copied or moved element is its expanded parameter; a move of a trivial element is a copy in the operand, and the source pack ends in Sema. An owned position lent to a `ref` parameter forms `place.value-root` and `ref.borrow-shared`; a shared holder is copied with `ref.copy-shared`; a `ref mut` holder is reborrowed with `ref.reborrow-shared` or `ref.reborrow-mut`. Each expanded reference has its own borrow and lifetime identity. The verifier rejects facts disagreeing with the operand count or the pack, and a consuming position that is not an owned element's expanded parameter.

§ 27A(8) *Owners and holders (2026-11-01).* A pack method of a generic owner is one specialization per owner argument, method generic argument and ordered sequence; the owner's arguments join the canonical identity. A reference element of an owned pack is a by-value generic argument holding a reference: it has the same named lowering boundary as `T = ref int` and never takes the facts of a `...ref Types` position, whose sequence holds referents.

§ 27A(9) *Returned references (2026-11-01).* A returned-origin root naming a pack parameter stands for every expanded position, so a specialization's `returns-from` lists each of them; the finite set may be wider than the position a specialization actually returns from and never narrower, and `verifyReturnOrigins` traces the returned value through the callee's summary to a listed parameter. An owned position's storage ends with the invocation and is never a returned origin.

---

## § 28 Static storage and associated values

§ 28(1) Semantic IR preserves static/value-associated semantics independently of instance representation.

§ 28(2) Relevant semantic entities/operations include:

```text
StaticStorage
StaticLoad
StaticStore
StaticInitialize
StaticDestroy
TypeAssociatedImmutable
InstanceAssociatedImmutable
StaticMethod
StaticProperty
```

§ 28(3) `let` versus `static let` lookup semantics in `impl` must remain distinguishable where lookup/visibility matters.

§ 28(4) Static members never become instance fields.

§ 28(5) Static initialization semantics must not imply hidden runtime startup/lazy functions unless the owning rule explicitly requires them.

§ 28(6) *Static identity (MD-116, 2026-10-27).* Every `Static` has a nonzero module-local `StaticID` and an `AddressTaken` fact.
- Lowering emits them on the static's single `sec.static.global` as `sec.static_id` and, for a referenced static, `sec.address_taken = true`. Static loads, stores and Place roots resolve through that same declaration.
- A function-local `static let` remains one static and never becomes per-call storage.
- A `static@N` return origin names `StaticID` N in its own module. Equal IDs in different modules never alias, and an imported static origin that cannot be linked fails closed.

§ 28(7) **Amendment MD-130 (2026-11-30, Sec 0.1 and 0.1.1, `rules/corrections/applied/MD-130-static-storage-ownership-correction-2026-11-30-20261130.md` § 6(4)).** Static storage stays valid throughout its active lifetime (`rules/declarations/static.md` § 5A). Semantic IR keeps the resolved static storage identity (§ 28(6)), replacement semantics and destruction authority. The verifier rejects facts that authorize an ordinary destructive extraction (move-out or `discard`) from a `place.static-root` Place or its owned projections. Lowering never synthesizes default initialization, implicit copies or a runtime availability flag in place of source validation. Legal initialization, reads, borrows, replacement and shutdown are unchanged. No new opcode is required.

---

## § 29 Default initialization provenance

§ 29(1) Semantic IR preserves the semantic reason for initialization.

§ 29(2) Provenance may include:

```text
explicit source initialization
implicit mutable default
omitted-field default
aggregate default
array-element default
empty collection default
explicit type default
range-derived default
compiler-generated canonical default
```

§ 29(3) All defaults come from canonical compiler-owned default resolution.

§ 29(4) Default lowering must never expose poison/undefined data as a readable Sec value.

---

## § 30 Storage locations

§ 30(1) Semantic IR distinguishes semantic SSA values from materialized storage locations.

§ 30(2) Storage locations may include:

```text
automatic/local
parameter/result storage
static
thread-local
field/element substorage
Arena-backed storage
allocator-backed storage
mapped storage
externally owned storage
MMIO/register storage
```

§ 30(3) Canonical storage classification follows `storage.md`.

§ 30(4) Local materialization does not imply dynamic allocation.

§ 30(5) Storage-domain identity and numeric address remain distinct.

---

## § 31 Storage operations

§ 31(1) Semantic IR supports distinctions equivalent to:

```text
EstablishStorageDomain
AdvanceStorageEpoch
EndStorageDomain
ConstructObject
EndObjectLifetime
InitializeStorage
Load
Store
Replace
Reinitialize
BindBackingStorage
RebindBackingStorage
RelocateStorage
AcquirePin
ReleasePin
AcquireReclamationProtection
ReleaseReclamationProtection
```

§ 31(2) Exact names are implementation details.

§ 31(3) Allocation, initialization, replacement, destruction, reclamation, relocation, and invalidation must not be collapsed into one generic store/free sequence before their semantics are resolved.

---

## § 32 Ownership classification

§ 32(1) Semantic IR distinguishes ownership/reference categories including:

```text
owned value
shared reference
mutable reference
RawPtr
non-owning immediate
compiler-owned temporary
resource/control token where applicable
```

§ 32(2) Ownership classification is distinct from physical storage ownership.

§ 32(3) Ownership must not be inferred later from low-level loads/stores.

---

## § 33 Availability

§ 33(1) The canonical ownership-availability dimension is:

```text
Uninitialized
Available
PartiallyAvailable
Unavailable
ConditionallyAvailable
```

§ 33(2) Unavailability reason/provenance is a separate fact.

§ 33(3) Reasons may include:

```text
Moved
Discarded
Detached
Destroyed
NeverInitialized
VariantInactive
```

§ 33(4) Control-flow joins may retain multiple possible reasons without collapsing the availability lattice.

§ 33(5) `ConditionallyAvailable` must not be represented as `Option`, nullability, or reference generation state.

---

## § 34 Copy

§ 34(1) A semantic copy duplicates a copyable value and leaves the source available.

§ 34(2) Copy operations are explicit until a semantics-preserving optimization eliminates them.

§ 34(3) Semantic IR must not contain a copy of a move-only value.

§ 34(4) A by-value non-consuming call argument uses copy semantics where the source requires copy.

§ 34(5) Every Semantic IR copy of a Sec value is a trivial copy (`copy_move.md` §§ 3.2–3.3); Semantic IR has no type-defined or semantic-copy-plan copy operation (2026-12-06).

---

## § 35 Move

§ 35(1) Move transfers ownership.

§ 35(2) A move identifies:

```text
source Place/value
destination/result
moved type
move-marker provenance where source syntax is relevant
commit behavior
source location
```

§ 35(3) After committed move, the source Place becomes unavailable.

§ 35(4) A move is not represented as an ordinary load when ownership changes.

§ 35(5) Physical relocation is not implied.

§ 35(6) Every ownership-sensitive value use carries one canonical transfer action: `construct`, `copy-trivial`, `copy-semantic-infallible`, `move`, `borrow-shared`, `borrow-mutable` or `non-consuming`. A fallible clone-like operation is an ordinary call, never a copy action (P17-03, 2026-11-03; `rules/mlir/semantic-ir/sec_semantic_ir_ownership_destruction_v1.md` § 2).

---

## § 36 Delayed ownership commit

§ 36(1) Semantic operations with multiple evaluated operands preserve Sec's transactional ownership behavior.

§ 36(2) For calls, arguments evaluate left-to-right.

§ 36(3) Transfer into consuming callee parameters commits only after all arguments have evaluated successfully and the call is ready to enter.

§ 36(4) Earlier temporaries/borrows must be cleaned correctly if a later argument fails.

§ 36(5) The same principle applies to constructors, aggregate formation, task/channel transfer, foreign transfer, and other multi-step consuming boundaries where their owning rules define a commit point.

---

## § 37 Partial ownership

§ 37(1) Semantic IR represents partial aggregate ownership at Place/sub-Place granularity.

§ 37(2) Moving a supported sub-Place leaves the aggregate `PartiallyAvailable`.

§ 37(3) Still-owned disjoint sub-Places remain available.

§ 37(4) Whole-value operations requiring full availability remain invalid.

§ 37(5) Destruction must skip already moved/discarded subobjects.

§ 37(6) Types whose canonical lifecycle forbids partial move must not receive partial-move IR.

---

## § 38 Conditional ownership

§ 38(1) Control-flow joins may produce `ConditionallyAvailable`.

§ 38(2) Availability tests may refine the state on branches.

§ 38(3) Semantic IR preserves enough state to lower conditional destruction/reinitialization where the selected policy permits it.

§ 38(4) A target/profile that forbids dynamic availability bookkeeping may reject an unprovable source program before lowering.

§ 38(5) `own.is-available` is an availability test that control flow does not decide (2026-12-27; `ownership.md` § 21.3). Its leading operands are `bool` states, one for each part of the Place that some continuing path ends, and the result is their conjunction. When the tested value needs destruction, a last operand names its Place or value for verification only. A test that control flow decides is a constant and creates no state. The states are compiler temporaries of the function; they never change a public type or ABI layout.

---

## § 39 Discard

§ 39(1) Validated discard is an explicit terminal ownership action.

§ 39(2) The canonical conceptual operation is:

```text
DiscardValue
```

§ 39(3) It records at least:

```text
consumed Place/value
type
destruction/trivial classification
resulting availability state
discard provenance
source location
```

§ 39(4) Discard provenance distinguishes at least explicit source discard, legal implicit call-result discard, and compiler temporary cleanup.

§ 39(5) Unavailable discard is a legal no-op where ownership rules define convergence.

§ 39(6) Lower stages must not infer semantic discard from an unused SSA result.

---

## § 40 Replacement and reinitialization

§ 40(1) Assignment to an Available mutable Place is semantic replacement.

§ 40(2) Replacement performs required cleanup of the old value before the new lifetime is established.

§ 40(3) Assignment to an Unavailable mutable Place is reinitialization.

§ 40(4) Reinitialization performs no cleanup for an absent old value.

§ 40(5) Conditional availability may require conditional cleanup.

§ 40(6) Semantic IR must preserve the distinction until cleanup/ownership semantics are fully materialized.

§ 40(7) Successful replacement of an Available owned Place destroys the old owned incarnation according to the resolved destruction plan and associates the prepared new value with the **same active cleanup registration identity/ordering position** as the destination. It does **not** create a later-ordered final cleanup registration (MD-125, 2026-11-05; `rules/corrections/applied/MD-125-replacement-cleanup-registration-point-applied-20261105.md`).

§ 40(8) Successful reinitialization of an Unavailable mutable Place establishes a new cleanup registration identity and position. An ownership action that terminates or transfers the existing responsibility cancels that obligation under the ordinary move/discard/return rules.

§ 40(9) A conditional replacement/reinitialization retains path-sensitive information about whether a prior active obligation is inherited or a new obligation is registered. Semantic IR cleanup plans, verifier checks and lowering must preserve the canonical execution order without double-destruction, stale cleanup entries or use-after-destruction at a later `defer`.

§ 40(10) Source-level `defer` capture retains the binding/Place identity and performs its ordinary read when the deferred body runs (§ 44; `defer.md` § 9). The current value after a valid replacement must still be available to a deferred read that is ordered before that Place's inherited final cleanup. The optimizer may not move that cleanup ahead of the deferred read.

---

## § 41 Construction

§ 41(1) Lifecycle construction remains distinct from conversion.

§ 41(2) A resolved construction retains:

```text
target type
selected explicit init or implicit constructor path
arguments
ownership actions
exact construction error type
partial-initialization state
cleanup plan
effects
source provenance
```

§ 41(3) Success produces exactly one fully initialized target value.

§ 41(4) Failure cleans only initialized/acquired state.

§ 41(5) Completed-value custom `free` must not run on failed partial construction.

§ 41(6) `new Type(...)` by itself must not imply hidden dynamic allocation.

---

## § 42 Destruction

§ 42(1) Required deterministic destruction is explicit or represented through a canonical cleanup plan.

§ 42(2) Destruction identifies:

```text
Place/value
type
destruction plan
trivial/nontrivial classification
conditional/partial state
source/synthesized provenance
```

§ 42(3) Each owned value requiring destruction is destroyed exactly once unless ownership is transferred/discarded according to the owning rule.

§ 42(4) Observable destruction order must not be reordered.

---

## § 43 Cleanup plans

§ 43(1) Cleanup behavior is explicit on every relevant exit edge.

§ 43(2) Cleanup may include:

```text
local destruction
defer execution
temporary cleanup
resource release
error propagation cleanup
return cleanup
break/continue cleanup
match/switch arm cleanup
task/thread completion cleanup
compiler-known lifecycle termination
```

§ 43(3) Cleanup plans preserve registration/source ordering required by Sec.

§ 43(4) Cleanup must not depend on LLVM exception handling unless a canonical Sec/FFI rule explicitly requires such a mechanism.

---

## § 44 Defer

§ 44(1) Every `defer` is represented explicitly.

§ 44(2) Semantic IR preserves:

```text
registration order
captured binding/Place identities
owning execution scope
cleanup registration identity
effects
borrows/lifetimes
```

§ 44(2a) A defer captures the identity of each binding/Place its body reads and reads it when the defer executes (`defer.md` § 9); capture never copies the current value, and the captured Place stays valid until execution. A registration inside a loop captures the binding instance of its own iteration (`defer.md` § 13) (P17-03, 2026-11-03).

§ 44(3) Deferred cleanup and automatic destruction participate in the common registration-time LIFO order defined by `defer`/destruction rules.

§ 44(4) A defer inside a lambda belongs to that lambda invocation.

§ 44(4a) A defer body may end an outer owner that it captures and assign that owner again. `cleanup.restore` names the owner's existing registration and makes it responsible for the new value, in its original position (2026-12-27; `defer.md` § 10, `destruction.md` § 13). It is valid only in a defer body and only for a registration of the enclosing invocation; it never registers a second cleanup.

§ 44(4b) A defer body is a region of its own. Its loops, matches and block expressions are recorded and numbered in the region, and the allocation context is an input of the region when the body uses it (2026-12-29).

§ 44(5) `free` cannot contain defer in Sec 0.1; such IR must not be generated.

---

## § 45 References

§ 45(1) Safe references retain or reference canonical facts from `reference_model.md`.

§ 45(2) Relevant facts include:

```text
reference category
referenced type
source storage identity
origin/provenance
bounds
borrow authority
validity epoch dependency
address space
mapping/platform dependency
source location
```

§ 45(3) Semantic IR does not require source-visible lifetime parameters.

§ 45(4) Reference facts may be reduced only after every downstream consumer has equivalent proof.

§ 45(5) `ref T` and `ref mut T` are distinct non-null, non-owning Semantic IR types. `ref T` is copyable; `ref mut T` is move-only.

§ 45(6) A direct reference is not defined as a machine address, address plus generation, fat pointer, capability, or side-table key; those are lowering choices.

§ 45(7) Direct-reference validity policy is `proven` (with proof provenance) or `dynamic-epoch` (with the required invalidation-domain/epoch dependency).

§ 45(8) Dereferencing a safe reference produces a Place: read-only for `ref T`, read/write for `ref mut T`; dynamic validity guards the dereference with the same validity predicate.

§ 45(9) A whole-value read through a reference is explicit and never silently moves from a shared reference. A write through `ref mut T` is replacement. Package-scoped executable support may restrict reads to copy-trivial and writes to trivially replaceable types until later packages define non-trivial replacement and destruction.

§ 45(9a) The source spelling of that explicit whole-value access is prefix `*r` (MD-063; `rules/memory/references.md` § 3.4). Sema resolves `*r` to the referent Place before Semantic IR generation; `read(*r)` lowers to `ref.deref-place` + `place.read`, `*r = v` to `ref.deref-place` + `place.write`, and `*r op= v` reads and writes the single formed Place, writing only after the operator's checks pass. A bare holder never lowers as a whole-referent access.

§ 45(9b) A call-lifetime borrow of a fresh owned argument or receiver (MD-076; `rules/memory/borrowing.md` § 5.4) uses this vocabulary unchanged. The producer is evaluated once into its own compiler-materialized Place, which has its own root and storage identity: a read-only value root for a shared borrow, or address-taken local storage for a mutable borrow. That Place is borrowed with `ref.borrow-shared` / `ref.borrow-mut`, and a reference returned through the borrow carries that storage identity among its origins. Cleanup of a temporary that is not trivially destructible follows `destruction.md` § 8 and is an explicit lowering boundary until the package that owns non-trivial destruction.

§ 45(10) Reference equality compares the same live storage identity and the same referenced location, not raw addresses; dynamic references must satisfy their required validity before comparison.

§ 45(11) After a CFG merge a reference may carry a finite compile-time set of possible origins, which implies no runtime provenance tag. A reborrow that needs precise provenance may be rejected when the origin set becomes unknown.

§ 45(12) Function metadata preserves enough origin information to instantiate returned-reference facts at call sites; returning a local-origin direct reference remains invalid.

§ 45(12a) *Return-origin steps (MD-115, MD-116; 2026-10-27).* `ReturnOrigin` is the only return-origin representation. It has a root (a parameter, the receiver, or `static@N` with N the `StaticID` of § 28(6)) and an ordered `ReturnOriginStep` path.
- Besides field and element steps, the path may contain a slice-range step. That step has exactly one of two cases: `ExactRange(start, endExclusive)`, with arbitrary-precision bounds `0 <= start <= endExclusive`, or `UnknownRange`, which carries no bounds.
- Steps are detached, immutable facts. Big integers are deep-copied on publication, query and clone. Equality, printing and caching compare canonical values, never pointer identity.
- Ranges come from Sema's slice plans. Exact nested ranges are normalized relative to the original origin (§ 126.22).

§ 45(12b) A path may contain a dereference step, printed `.deref`. It goes from a stored reference, slice or view to what it refers to, so a function that returns `view.items` has the origin `param#0.field#0.deref`. The storage that holds the reference is not the origin: the root may then be a parameter passed by value, and a local struct value is followed to the reference it was built from. A mutable result needs a mutable reference at every such step. A returned reference that is read back from storage the trace does not follow, such as a mutable local struct, stops at a named boundary.

§ 45(12c) A mutable slice may be moved out of a field of an aggregate that the function holds as a value, by `return m.cells` or `let cells :<- m.cells`. It is a holder read of the field Place followed by `slice.move-mut`, and the exclusive access passes to the result. The verifier accepts the move only when field steps lead from the holder read to a `place.value-root`. Moves out of storage, elements and captures stop at a named boundary.

§ 45(13) The `CompilationPlan` records the logical epoch policy (default 64 bits); the source reference type does not include epoch width.

---

## § 46 Borrow operations

§ 46(1) Borrow creation/reborrow remains explicit while ownership/alias/lifetime-sensitive transformations depend on it.

§ 46(2) Conceptual operations include:

```text
BorrowShared
BorrowMutable
ReborrowShared
ReborrowMutable
EndBorrowDependency
```

§ 46(3) Borrow operations are generated only after validation.

§ 46(4) The Semantic IR verifier need not rerun the full borrow solver but must reject structurally contradictory borrow state.

§ 46(5) NLL/final-use facts may be retained as explicit dependency endpoints or equivalent metadata.

§ 46(6) Reference creation consumes a valid borrowable Place and records BorrowID, LifetimeID, origin, storage identity, authority, validity policy, and address-stability class; no ownership of the referent transfers.

§ 46(7) Reborrow is explicit and may only narrow authority, spatial extent, and lifetime while preserving compatible provenance, address space, and epoch dependency; shared never becomes mutable.

§ 46(8) A shared-reference copy preserves non-owning referent identity and compatible validity facts. Moving `ref mut T` transfers the holder and its borrow obligation, not referent ownership.

§ 46(9) Resolved borrow end is represented explicitly or through equivalent canonical lifetime metadata. It is compile-time structure: no operation requires a runtime borrow counter, owner lock, or alias tag.

§ 46(10) An explicit source reborrow `ref r` / `ref mut r` over a reference holder (`rules/memory/borrowing.md` § 11.4) lowers from Sema's resolved reborrow plan to `ReborrowShared` / `ReborrowMutable` of the holder's reference value: a new BorrowID derived from the holder's borrow, the same referent, provenance, storage dependency and validity policy, and result type `ref T` / `ref mut T`. The builder never reinterprets the expression (MD-061, 2026-10-15, `rules/corrections/applied/md015-md061-duration-reborrow-correction-20261015.md` § 3(6)).

§ 46(11) Source borrow legality and last-required-use boundaries are fixed at Sema/Semantic IR level before any machine-oriented optimization. No later pass redefines what `ref r`, `ref mut r` or a final use means: a legal program must not become invalid because a pass extends an internal holder's lifetime, and an illegal program must not become legal because dead-code elimination hides a violation. Semantic IR keeps, or carries equivalent canonical facts for, borrow and reborrow kind, referent Places, provenance, holder identity, parent/child authority, last-use boundaries, generation/epoch dependence, storage invalidation and retained or escaping uses, using the existing operations of § 46(2) rather than new duplicates.

§ 46(12) Sec MLIR lowering and every later transformation either preserve each safety-relevant dependency in operations, effects, ordered tokens, verifier-visible metadata or equivalent constraints that downstream passes honor, or remove it only after proving that every dependent access, alias/lifetime assumption, runtime validity check, invalidation and cleanup stays correct without it. A pass that can do neither fails closed or declines the transformation; metadata an unmodified downstream optimizer may ignore does not satisfy this. No pass moves a referent access across a destructive or invalidating event, or a generation/epoch validation away from its dependent access, without proof, and no stronger `noalias`, dereferenceability, lifetime or non-null assumption is emitted than the Sec proof supports. A last-use fact need not be a runtime instruction; LLVM lifetime intrinsics, debug locations and lexical blocks are never the basis of borrow correctness. Address stability, pinning, relocation, `free()`/destructor/defer order, Arena reset/release, pool-slot reuse, retention, volatile/MMIO, FFI callbacks, atomics and synchronization keep their own rules across every boundary.

§ 46(13) Verification rejects contradictory borrow/reborrow plans and missing or invalid required dependencies at the defined IR and lowering boundaries; it does not require a second source-level borrow checker in MLIR. A lowering or optimization that involves reference validity establishes the proof its target pipeline needs and reruns the applicable verifier afterwards; where a proof cannot be expressed at the next level the pass keeps the operation or check, or refuses the lowering. No source-validity guarantee depends on the optimization level (MD-061 § 6).

---

## § 47 Raw pointers

§ 47(1) `RawPtr[T]` operations remain distinct from safe references.

§ 47(2) Semantic IR supports explicit distinctions for:

```text
raw construction
raw read/write
volatile raw read/write
Offset
AddBytes
Difference
safe-reference to raw conversion
raw to safe-reference conversion
raw/integer conversion
raw equality
```

§ 47(3) Unsafe/trust provenance and target address-space facts remain attached.

§ 47(4) Raw-pointer operations do not imply ownership, non-nullness, lifetime, bounds, or safe provenance.

---

## § 48 Reference invalidation and handles

§ 48(1) Semantic IR represents invalidation events where reference correctness depends on them.

§ 48(2) Events may include:

```text
allocation end
Arena Reset
Arena Release
collection backing replacement
slot reuse/removal
mapping remap/unmap
owner-domain retirement
```

§ 48(3) Direct references, stable handles, weak handles, and RawPtr remain semantically distinct.

§ 48(4) Stale ordinary safe-reference failure remains panic/trap behavior when dynamically checked.

§ 48(5) Stale stable/weak-handle resolution remains fallible.

§ 48(6) Semantic IR provides a total validity predicate. A dynamic validity use is guarded, and the false path of ordinary direct safe-reference use reaches the canonical invalid-reference-generation failure endpoint (panic reason `InvalidReferenceGeneration`, `panic.invalid-reference-generation`); it does not return `Result`, does not use `try`, and does not resume.

§ 48(7) The invalidation identities established for direct references (destroy, free, Arena Reset/Release, collection storage replacement, relocation, foreign invalidation) are the common model later packages reuse.

---

## § 49 Allocation operations

§ 49(1) Allocation remains an explicit semantic operation/effect.

§ 49(2) Semantic IR records:

```text
allocation domain/context
provider/origin where resolved
requested type/size/count
alignment/layout
failure channel
ownership/result relationship
effects
source location
```

§ 49(3) Copy, move, borrow, reference creation, return, and escape repair must not silently synthesize allocation.

§ 49(4) Allocation-context requirement is distinct from `MayAllocate`.

---

## § 50 Arena representation

§ 50(1) Arena semantics remain explicit until Arena-specific ownership, epoch, dependency, capacity, effects, and physical planning are complete.

§ 50(2) Semantic IR distinguishes:

```text
Arena owner state
ArenaDomain identity
Arena state version
Arena validity epoch
backing/provider policy
growth policy
allocation context
Arena dependency
capacity proof
```

§ 50(3) Arena state version and validity epoch are distinct facts.

§ 50(4) Ordinary Arena allocation advances state version but not epoch.

§ 50(5) `Reset()` advances state version and validity epoch while preserving ArenaDomain.

§ 50(6) `Release()` consumes Arena owner state and terminates ArenaDomain.

---

## § 51 Arena operations

§ 51(1) Semantic IR supports distinctions equivalent to:

```text
ArenaCreateBorrowed
ArenaCreateOwnedFixed
ArenaCreateGrowable
ArenaNew
ArenaAlloc
ArenaReset
ArenaRelease
ArenaDestroy
```

§ 51(2) Allocation success/failure produces one continuing Arena state, never duplicate owners.

§ 51(3) Failure leaves the physical Arena state equivalent to input according to Arena atomicity rules.

§ 51(4) Growable Arena planning must preserve prior live allocation addresses.

§ 51(5) Arena dependency across task/thread/FFI/result boundaries remains explicit or canonically recoverable.

§ 51(6) (MD-140; `rules/corrections/applied/MD-140-arena-epoch-exhaustion-correction-2026-11-24-20261125.md`.) `ArenaReset` keeps its name and has no ordinary source result. It records the epoch-advance form fixed by Sema: a dynamic checked advance, a proof-eliminated check, or proof-eliminated epoch metadata, with the proof provenance for either elimination, the resolved logical width and representation policy, and the canonical exhaustion reason `panic.arena-epoch-exhaustion` (`rules/memory/arena.md` § 39(9)). Its success path keeps the `AdvanceEpoch` effect, the state-version transition and the cursor reset.

§ 51(7) A dynamic checked advance has an exhaustion path that terminates through that registered panic with the Reset provenance, without committing the transition and without a normal successor. An equivalent checked-arithmetic form is valid when failure ordering and commit semantics are preserved; no new opcode is required.

§ 51(8) The verifier rejects: an unchecked retained advance without valid proof; an omitted required check without proof; an elimination without adequate provenance; any other panic reason; a fallible Reset result; a rekey or other unauthorized exhaustion strategy; a normal continuation from the exhaustion endpoint; and a cursor reset, invalidation or publication ordered before an unresolved check. Construction never invents a proof or reads absent metadata as elimination.

---

## § 52 Effects

§ 52(1) Semantic IR retains compiler-owned effects and verified guarantees from `effect_analysis.md`.

§ 52(2) Effects are not inferred later from operation names.

§ 52(3) Relevant effects may include:

```text
MayPanic
MayAllocate
MayBlock
MaySuspend
MaySpawn
MayIO
MayAccessVolatile
MayMutateExternalState
MayUseNondeterministicInput
```

and other canonical effect identities.

§ 52(4) Effects may be attached to operations, calls, functions, generated helpers, cleanup, and execution roots.

§ 52(5) Verified guarantees such as `noPanic`, `noAlloc`, and `noBlock` remain distinguishable from absence of locally observed effect sites.

§ 52(6) Unsafe does not suppress effects.

§ 52(7) **Amendment MD-138 (2026-11-24, Sec 0.1.1, `rules/corrections/applied/MD-138-callable-execution-requirements-v0.1.1-correction-2026-11-24-20261124.md` § 10(4)).** Execution requirements are a separate fact from effects and guarantees. Semantic IR preserves the requirement set of callable values and function types, invocation contracts, call-site context proofs and spawn-boundary validation, and the verifier rejects a call or assignment that would erase or fail to satisfy a contract. No runtime requirement mask, extra source parameter, hidden ABI parameter or dynamic assertion is mandated.

---

## § 53 Ordered effects

§ 53(1) Effects whose order is semantically observable remain ordered.

§ 53(2) Examples include:

```text
volatile accesses
hardware register transactions
Arena create/allocate/reset/release
synchronization
FFI/syscalls
external I/O
cleanup/destruction with effects
panic checks
```

§ 53(3) An unordered summary is insufficient when operation order changes meaning.

---

## § 54 Runtime checks

§ 54(1) Required runtime checks are explicit or introduced by a defined semantic lowering.

§ 54(2) Checks may include:

```text
bounds
narrowing conversion
division by zero
invalid shift
overflow
enum/representation validity
raw/FFI null or alignment validation
reference epoch/generation
shape compatibility
hardware mapping/access validation
assertion
```

§ 54(3) Each check retains:

```text
condition
failure mode
stable reason/error identity
source location
effect contribution
```

§ 54(4) A check may be removed only after proof it cannot fail.

---

## § 55 Panic

§ 55(1) Panic-producing semantic operations are explicit in control/effect semantics.

§ 55(2) Panic is distinct from `Result` propagation.

§ 55(3) Semantic IR preserves where relevant:

```text
panic reason identity
source/check origin
static message or message identity
panic domain/context
containment boundary
cleanup policy requirements
noPanic effect facts
```

§ 55(4) Lowering must not silently convert panic into `Err`.

§ 55(5) Lowering must not invent exception unwinding when the selected panic policy does not provide it.

---

## § 56 Assertion

§ 56(1) Validated source forms:

```sec
assert condition
assert condition, "message"
```

lower to explicit assertion/check semantics.

§ 56(2) The condition is already typed `bool`.

§ 56(3) A proven-true assertion may be eliminated and may refine analysis facts.

§ 56(4) A dynamically failing assertion produces the canonical assertion panic reason.

§ 56(5) Assertion message is the validated static/string-literal diagnostic payload defined by panic rules.

§ 56(6) `assert` must not be represented as optimizer-only `assume`.

---

## § 57 Checked unreachable

§ 57(1) Source/compiler-known checked unreachable semantics remain defined panic behavior unless Sema proves the edge impossible.

§ 57(2) Backend `unreachable` may be emitted only after:

```text
a non-returning Sec panic/termination operation
or proof that the edge is semantically impossible
```

§ 57(3) Compiler-generated exhaustive residual blocks may use a synthesized semantic unreachable reason before later proof/lowering.

§ 57(4) Semantic IR must not expose backend UB for a source path that Sec defines as checked failure.

---

## § 58 Arithmetic

§ 58(1) Arithmetic operations retain resolved Sec arithmetic mode.

§ 58(2) Semantic IR distinguishes:

```text
signed/unsigned integer
decimal
floating point
unit-aware
checked
wrapping where explicitly defined
saturating where explicitly defined
```

§ 58(3) Checked builtin integer arithmetic may produce conceptual:

```text
result
failed
reason: ArithmeticFailureReason
```

§ 58(4) Failure reasons preserve at least canonical overflow, division-by-zero, and invalid-shift identities where applicable.

§ 58(5) Backend default overflow/UB behavior must not redefine Sec arithmetic.

§ 58(6) Decimal arithmetic (MD-066/MD-067, 2026-10-28) consumes Sema's immutable resolved decimal plan, which carries the concrete decimal type and width, the exact operands and mathematical result basis, the preferred and selected actual scale, the exact versus rounded-division classification, the rounding mode, the divisor-zero proof classification, the specific failure reason, the typed error identity, source provenance and `try`/panic effects. The builder does not reconstruct these decisions.

§ 58(7) Semantic IR preserves the selected scale and the approximation status. A rounded decimal quotient is a successful value and never sets a failure flag. Decimal failure reasons map onto the one `core::ArithmeticError` identity with its five variants `Overflow`, `DivisionByZero`, `InvalidShift`, `ScaleOverflow` and `PrecisionExhausted`; an internal decimal reason may distinguish precision from scale failures before that mapping, but no second nominal decimal error type exists. Verification rejects a decimal representation that uses binary float, loses the selected scale, rounds the quotient again, leaves an error candidate unguarded or invents another error type.

---

§ 58(8) *Binary floating point.* Float
constants retain the resolved source scalar identity, selected binary32/binary64
format (for `c::long_double` also x87's 80 bits or binary128), canonical exact bit pattern and source lexeme/provenance. The bits come
from one direct nearest-even rounding of the exact source value. The lexeme is
never a replacement for the bits during lowering. `float` uses the selected
CompilationPlan width (`types.md` § 11).

§ 58(9) Floating arithmetic, comparisons and core member operations retain
`rounding = nearest-even`, `fast-math = none`, `subnormals = preserve` and
`contraction = forbidden`, plus their operation/member kind. Comparisons are
ordered except `!=`, which is unordered-or-not-equal; remainder is truncation
based. Core operations preserve NaN, signed-zero, Clamp failure and classification
semantics from `operators.md` §§ 24–26, 44 and `core-library.md` § 9. MD-150's
property forms, named/unit identities and contract obligations remain distinct.

§ 58(10) Constant folding must match these runtime semantics. These scalar
operations are allocation-free and memory-effect-free and require no allocation
context. Their verification checks format, canonical bits, operation kind and
policies; optional optimization may not weaken them.

---

## § 59 Conversions

§ 59(1) Every non-identity semantic conversion is explicit.

§ 59(2) Conversion classes include:

```text
numeric widening/narrowing
signedness
integer/float
named/distinct type
unit
enum
reference/raw pointer
ABI
representation reinterpretation
address-space conversion
```

§ 59(3) A conversion retains source/target type, validation mode, runtime-check requirement, unsafe/trust status, and source provenance.

§ 59(4) Lower stages may not invent implicit conversions.

§ 59(5) *Register bit-pattern conversions (MD-110, 2026-10-25).* Explicit `T(integer)` and `IntegerType(register)` for a detached register are the register value operations of § 21(6). Their validation mode is the bit-pattern fit rule, a source-domain or constant proof, or a guarded runtime check with a failure edge. Register-to-integer is total for `W >= N`. Neither is a representation reinterpretation of native memory or bytes.

§ 59(6) *Named integer conversions (2026-11-04).* An explicit conversion between a named integer and its carrier, or between two named types over one carrier, is `named.convert`. It keeps the value and changes only the nominal identity, and it has no check. An integer constant shapes into the target's carrier first. A unit-bearing or contract-bearing endpoint, or a carrier change, uses its own conversion. Integer operations on a named integer keep the named type on their operands and result and apply the carrier's semantics (§ 7(4)); the identity is erased only in physical lowering (§ 7(5); Sec MLIR dialect v11.41.7).

---

§ 59(7) *Binary numeric conversion.* A resolved
numeric conversion plan retains source/target semantic types, resolved formats
and widths, exactness proof or runtime checks, explicit rounding mode when
present, CompilationPlan compatibility and source provenance. `numeric.convert-exact`
has a proven exact result and no failure edge. `numeric.convert-checked` retains
a candidate, failure outcome and reason information; candidate use is success-only.

§ 59(8) The no-mode conversion checks are those of `types.md` § 25.3.
Float-to-integer must establish finite, range and integrality before a backend
cast; integer-to-float establishes representability and finite range; finite
float narrowing establishes range and exactness. Explicit rounding follows
`units.md` § 30, never an invented default. Float-to-bool preserves false for
both signed zeros and true for NaN/nonzero/infinity. Decimal has its own plan.

§ 59(9) Internal numeric reasons distinguish success, nonfinite, out-of-range
and precision loss; success has no failure reason and failure has a non-success
reason. Public errors are the existing `ConversionError` cases, in priority
`NonFinite`, `OutOfRange`, `PrecisionLoss`; other conversion and contract failures
retain their owning rules. The historical `NumericConversionError` proposal is
superseded by MD-012. Reason flags or typed reason metadata must preserve the
same outcome and priority. Known failures are compile-time diagnostics.

§ 59(10) Verification rejects a missing/mismatched conversion plan, weakened
checks/policies, inconsistent reasons and any unguarded candidate use. Folding
and runtime conversion apply the same rules. Literal shaping (§ 58(8)) does not
construct a runtime conversion error.

---

## § 60 Function representation

§ 60(1) A Semantic IR function retains at least:

```text
symbol identity
source/display name
linker identity where applicable
parameters
parameter ownership modes
receiver metadata where relevant
return type/ownership mode
unsafe-callable status
calling convention
generic specialization identity
interface/effect contracts
attributes
entry block/CFG
cleanup plan
source provenance
```

§ 60(2) Parameters preserve by-value, shared-borrow, mutable-borrow, and explicit consuming mode.

§ 60(3) Receiver syntax may be normalized to an explicit parameter while preserving receiver capability metadata.

---

## § 61 Calls

§ 61(1) A call operation identifies a resolved callable target or a resolved indirect-call contract/target set.

§ 61(2) It retains:

```text
target identity
calling convention
arguments
argument ownership actions
return type/action
unsafe/FFI status
effect summary/cause
error/panic behavior
commit point
source location
```

§ 61(3) Default/named arguments and method syntax are already resolved before Semantic IR.

§ 61(4) Borrowed arguments use validated references/reborrows.

---

## § 62 Indirect calls

§ 62(1) Semantic IR distinguishes at least:

```text
function value call
interface dispatch
closure call
extern callback call
resolved finite-target indirect call
open-contract indirect call
```

§ 62(2) Indirect calls retain the resolved callable type, ownership modes, effect contract, unsafe status, and target-set/summary provenance.

§ 62(3) Unknown/open target behavior remains conservative according to the owning analysis rulebooks.

---

## § 63 Interfaces

§ 63(1) Semantic IR preserves interface identity and explicit conformance relationships needed after Sema.

§ 63(2) A resolved interface call must not rerun member/conformance lookup.

§ 63(3) Interface method calls retain:

```text
interface identity
concrete implementation identity where statically known
resolved method identity
receiver capability
argument ownership contract
result/effects
dispatch class
```

§ 63(4) A generic interface contract remains parameterized until concrete specialization/conformance is resolved.

§ 63(5) Interface representation must not silently imply one universal runtime vtable when static resolution is sufficient.

§ 63(6) A borrowed interface view (`rules/declarations/interfaces.md` § 7.2) uses three operations. Each carries the resolved interface instance, conformance, slot, authority, validity and call contract it needs, and is verified against them; a lower stage never finds them again by name.

```text
interface.view     form a view from a valid reference and its resolved conformance
interface.upcast   project a view to a parent interface, keeping reference and borrow facts
interface.call     call a method or property accessor through its slot
```

§ 63(7) A call through a generic constraint resolves to the concrete callable and uses none of these operations.

§ 63(8) The callee of `interface.call` is the declaration of the slot: a function without a body that has the requirement's signature with the view as receiver. Ownership, borrow, effect and call ABI rules apply to it as to any direct call. The slot carries the hidden allocation context unless the requirement is `@noAlloc`. A table entry whose method takes no context is an adapter that drops the context and calls the method.

§ 63(9) The slot carries the effect guarantees its requirement declares, in canonical order, `@noBlock` included (`rules/declarations/interfaces.md` § 7, MD-053). They are the declared contract, kept apart from what is proven about an implementation: the slot's own effect facts are exactly that contract, and a stronger implementation adds nothing to it. The verifier checks every function in a table against the slot's `@noAlloc` and `@noPanic` from that function's own facts and body, so a proof made for another body cannot satisfy the contract. Blocking has no operation here; `@noBlock` stays proven by Sema. The guarantees add no run-time check, flag or dispatch kind.

---

## § 64 Compiler-known `Iterator[T]`

§ 64(1) `Iterator[T]` is a compiler-known generic interface used by the canonical Sec iteration protocol.

§ 64(2) Semantic IR represents an iterator loop only after Sema has resolved:

```text
concrete iterator value/type
concrete `Iterator[T]` conformance
yielded T
resolved `Next()` implementation
ownership/borrow mode of iterator state
termination via Option[T]
effects of `Next()`
source loop-binding mode
```

§ 64(3) Iterator discovery by naming convention must not occur in Semantic IR.

§ 64(4) Semantic IR must not require a runtime dynamic-dispatch object solely because the protocol is expressed as an interface.

§ 64(5) When the concrete iterator/conformance is statically known, `Next() Option[T]` is represented as a statically resolved call or equivalent canonical iterator-step operation.

§ 64(6) Compiler-known collection/range/string iteration may specialize directly, but the resulting semantics must remain equivalent to the resolved iteration contract.

§ 64(7) Lower stages must not reintroduce a closed whitelist of user-visible iterable types as the language rule.

§ 64(8) A loop over a borrowed `ref mut Iterator[T]` calls `Next` with the ordinary `interface.call` of § 63(6). It has no dispatch of its own.

---

## § 65 `for` iteration

§ 65(1) Source `for` is normalized to explicit loop CFG plus resolved iteration semantics.

§ 65(2) Semantic IR distinguishes:

```text
infinite for
numeric range iteration
compiler-known specialized iteration
Iterator[T]-based iteration
```

only as needed for semantics/lowering.

§ 65(3) Loop bindings preserve:

```text
by-value copy
shared borrow
mutable borrow
discard
```

according to the resolved iteration contract.

§ 65(4) Ordinary iteration does not silently consume collection elements.

§ 65(5) Iterator state lifetime/destruction is explicit.

§ 65(6) Each `Next()` result is tested as `Option[T]`; `None` exits the loop and `Some` produces the next yielded value.

---

## § 66 Loop CFG

§ 66(1) Loops have explicit:

```text
entry
condition/step
body
continue target
break target
exit
loop-carried values/state
cleanup edges
```

§ 66(2) Loop-carried ownership/availability state must be unambiguous.

§ 66(3) A Place moved in one iteration is unavailable in the next unless reinitialized on every continuing path.

§ 66(4) Iterator state itself may be loop-carried SSA state when its `Next()` contract mutates logical iterator position.

---

## § 67 `if` and `while`

§ 67(1) `if` becomes explicit conditional control flow and merge state.

§ 67(2) Value-producing branches merge through typed block parameters or equivalent.

§ 67(3) Ownership/availability/cleanup state must join consistently.

§ 67(4) `while` becomes explicit condition/body/continue/exit CFG with canonical bool condition.

---

## § 68 `switch`

§ 68(1) `switch` semantics are resolved before lowering.

§ 68(2) Semantic IR may use a semantic switch operation or explicit comparisons/branches.

§ 68(3) Case ordering/overlap/range semantics are not rediscovered by the backend.

§ 68(4) Branch cleanup/ownership state remains explicit.

---

## § 69 `match`

§ 69(1) Resolved `match` is represented as explicit CFG or an equivalent form preserving identical semantics.

§ 69(2) The subject is evaluated exactly once.

§ 69(3) Semantic IR preserves:

```text
subject Place/value identity
source arm order
pattern kind
resolved variant/member/value identity
bindings
binding actions
candidate guard state
guard-false continuation
guard-success ownership commit
branch-scoped borrow begin/end
arm result
cleanup
post-arm availability
exhaustiveness proof
```

§ 69(4) Binding actions include the canonical copy/move/borrow/discard/temporary-forward categories resolved by Sema.

§ 69(5) Backend must not perform match exhaustiveness analysis.

§ 69(6) Guarded move-only bindings commit ownership only on selected guard-success edges.

---

## § 70 Exhaustive residual paths

§ 70(1) A compiler-proven exhaustive residual path may terminate with a synthesized semantic unreachable operation.

§ 70(2) The operation retains reason/provenance such as `exhaustive-match-fallthrough`.

§ 70(3) It becomes backend unreachable only after Semantic IR verification establishes the proof.

---

## § 71 `try`

§ 71(1) `try` consumes an immutable Sema-resolved handler plan.

§ 71(2) Semantic IR preserves:

```text
source handler order
specific/catch-all pattern identity
handler-local binding type
where guard
guard-false continuation
binding copy/move/borrow action
guard-success ownership commit
recovery-value merge
unmatched propagation
terminating/returning handler flow
cleanup on every edge
```

§ 71(3) Success alternatives are implicit according to the owning fallible type/operation and do not become user-specified Ok/Some handler arms.

§ 71(4) `try` does not catch panic.

§ 71(5) Checked arithmetic may enter the same resolved error-handler machinery without constructing an unnecessary temporary `Result`.

§ 71(6) MD-029/MD-042/MD-102 facts (2026-10-28, `rules/corrections/applied/md029-md042-md102-pattern-reachability-some-correction-20261028.md` §§ 15, 18(6)). For `try` handlers and `match` arms Semantic IR consumes Sema's immutable error-pattern plan and preserves: the protected carrier or failure context; the concrete error identity where an open `error` channel is narrowed (identity test before variant test before payload access); the variant identity; the payload shape (variant-only, single payload, shallow fields); each selected field binding with its copy/move/borrow action; guard presence; and coverage. A contextual `Err(.Variant...)` reaches IR only as its resolved qualified variant. For MD-042 it preserves the distinction between the declared variant domain, the soundly proven reachable subset with its proof provenance, and source-order coverage; a proven-inactive arm keeps its type-checked body and ownership facts and is not treated as an invalid arm. For MD-102 the chosen concrete `Option[T]` and the payload construction are recorded before IR building. Lowering preserves first-match selection, guard-false continuation, exactly-once subject and payload evaluation, copy/move/borrow actions, destruction obligations and residual `try` propagation; the backend never rediscovers variant names by string comparison or re-infers the error type from an ABI layout. Missing backend support is an explicit capability limitation, never wrong semantics or an undefined payload read.

---

## § 72 Result propagation

§ 72(1) Error propagation is explicit control flow.

§ 72(2) Propagation executes required cleanup before returning/forwarding failure.

§ 72(3) `return try expr` is represented as the appropriate resolved success/failure forwarding semantics.

§ 72(4) Fallible property assignment and other language-defined fallible operations retain explicit failure edges.

§ 72(5) Failure sets used internally must not become anonymous inferred source error unions.

---

## § 73 Function return

§ 73(1) Return operations provide explicit resolved return value where applicable.

§ 73(2) Required cleanup occurs before control leaves the function, while preserving the returned value/ownership transfer.

§ 73(3) Owned return transfers ownership to caller.

§ 73(4) Returning a reference preserves validated origin/lifetime/storage relationship.

§ 73(5) Optional source move marker on terminal return may be retained only as provenance; semantic ownership transfer is the same where both source forms are legal.

---

## § 74 Closures and lambdas

§ 74(1) Semantic IR preserves:

```text
lambda source identity
concrete callable signature
callable receiver/capability if applicable
captures
capture modes
capture types
environment ownership/copy/move
escape class
environment lifetime
construction
invocation
consumption
destruction
effects
allocation requirement if materialization allocates
```

§ 74(2) Capture modes include owned copy, owned move, shared borrow, mutable borrow, and canonical static/raw/foreign forms.

§ 74(3) Semantic IR must not force every closure to one universal `{code_ptr, env_ptr}` representation.

§ 74(4) Escaping closure allocation remains explicit and must not be introduced to repair illegal lifetime.

§ 74(5) A lambda body is a function of its own. It receives its captures as its last parameters, after the source parameters. `callable.function` makes a value without environment and `callable.closure` a value with one; the latter takes the captured values in source order with their capture modes. `callable.strengthen` gives a value a callable type that asks more of its caller. None of them states a physical environment; the offsets a layout plan gives the captures, and the frame an environment lies in, are layout facts. A capture that calls of the closure change is received as a mutable reference to its place in the environment.

§ 74(6) Every callable type has one declaration without a body, `callable-slot:<identity>`. A call through a value is a direct call of it, with the value as the first source operand. Each function used as a value has one adapter, `callable-adapter:<function>`, that receives the context and the environment, reads the captures with `callable.capture` and calls the function once.

§ 74(7) A call through a value receives the active allocation context. When the caller has none, because no target of the call needs one, it receives `alloc-context.absent` instead. That operation is valid only as the context of such a call.

---

## § 75 Generics

§ 75(1) Semantic IR retains generic declarations/templates only when required by the selected specialization pipeline.

§ 75(2) Concrete specialization identity is compiler-owned and deterministic.

§ 75(3) A concrete specialization retains:

```text
generic declaration identity
concrete type/value arguments
resolved constraints/conformances
CompilationPlan-sensitive facts where applicable
specialized callable/type identity
```

§ 75(4) Generic specialization must not erase ownership, effect, interface, layout, storage, or target constraints.

§ 75(5) Template-to-concrete Semantic IR lowering is owned by
`rules/compiler/generics_lowering.md`; specialization discovery, worklists, and
deduplication scheduling remain owned by
`rules/compiler/monomorphization.md`.

§ 75(6) Semantic IR may retain generic templates and concrete specialization
views, including compatible imported lowering-ready templates. Every
specialization passed to executable Sec MLIR must nevertheless have complete
concrete substitution and concrete targets for all constraint-dependent
operations.

§ 75(7) Generic template provenance may remain in executable IR metadata, but
unresolved generic semantics may not.

---

## § 76 Collection/iterator specialization

§ 76(1) Generic algorithms constrained by `Iterator[T]` preserve resolved conformance in Semantic IR.

§ 76(2) Monomorphized code may statically bind `Next()` to the concrete iterator implementation.

§ 76(3) The optimizer may inline/specialize iterator steps after semantic resolution.

§ 76(4) This optimization does not make `Iterator[T]` a naming convention or a compiler-only closed list of iterable nominal types.

---

## § 77 Tasks

§ 77(1) Task operations remain explicit semantic concurrency operations until execution/lifecycle/ownership semantics are lowered.

§ 77(2) Semantic IR represents distinctions equivalent to:

```text
TaskSpawn
TaskAwait
TaskJoin
TaskCancelRequest
TaskOutcome
TaskDetach where canonical
```

§ 77(3) Task creation preserves the canonical fallible result
`Result[Task[T], TaskSpawnError]`; creation failure occurs before a task handle
exists.

§ 77(4) Spawn captures/arguments retain copy/move/borrow transfer actions and commit behavior.

§ 77(4a) **Amendment MD-128 (2026-11-24, Sec 0.1 and 0.1.1, `rules/corrections/applied/MD-128-spawn-transactional-ownership-correction-2026-11-24-20261124.md` § 7(2)–(3)).** For every execution kind, spawn Semantic IR keeps prepared input Places, transfer modes, the creation commit boundary, success and failure paths, cleanup obligations and the handle owner, and the verifier rejects a consumed source still available on success, a lost uncommitted source on failure, duplicate destruction, user entry before commit and a creation error with an unresolved child lifecycle (`rules/concurrency/spawn.md` § 26(5)).

§ 77(4b) **Amendment MD-129 (2026-11-24, Sec 0.1 and later compatible versions, `rules/corrections/applied/MD-129-spawn-parent-cancellation-correction-2026-11-24-20261124.md` § 8(2)).** Task spawn and detach keep the structured cancellation relationship, the child's initial request-state initialization, the link removal at detach and the creation outcome; an unknown request is runtime state, not a guessed constant (`rules/concurrency/spawn.md` § 26(6)).

§ 77(4c) **Amendment MD-133 (2026-11-24, Sec 0.1 and 0.1.1, `rules/corrections/applied/MD-133-spawn-block-return-type-correction-2026-11-24-20261124.md` § 6(3)).** A spawn block keeps its resolved child callable identity, inferred complete normal `T`, explicit return edges and distinct void fallthrough edges; an unused final expression is ordinary evaluation and disposal, never a synthetic return (`rules/concurrency/spawn.md` § 26(7)).

§ 77(5) Task completion occurs only at the canonical semantic completion point after required result transfer and cleanup.

§ 77(6) Await consumes the owning handle and produces exactly
`TaskOutcome[T]`, while join preserves the terminal handle for inspection.
Flow proof may optimize representation but must not change the static await type
to `T`.

§ 77(7) Semantic IR preserves distinct terminal categories for
`Completed(T)`, `Cancelled`, `Panicked(PanicInfo)`, and `Failed(TaskError)`,
including ownership transfer of the active payload.

§ 77(8) `Completed(Err(E))` remains normal completion of
`Task[Result[V, E]]` and must not be represented as `Failed(TaskError)`.

§ 77(9) Task-boundary argument/capture transferability and ownership facts
remain explicit through lowering.

§ 77(10) The concrete task IR operation vocabulary is owned here. An await
operation must represent facts equivalent to `TaskAwait`, an await-commit
boundary, caller-cancellation registration/state, and a first-commit race
between completion and caller cancellation. Older literal opcode lists in
other rulebooks are not normative.

§ 77(11) A pre-commit caller-cancellation path retains the consumed lifecycle,
records the child `RequestCancel`, waits/drives the child to a terminal state,
acquires the complete outcome internally, and destroys its active payload
exactly once before caller cancellation completes. It produces no
source-visible `TaskOutcome[T]`, does not restore the handle, and does not
detach.

§ 77(12) Await IR preserves the concrete `Task[T]` and `TaskOutcome[T]`, outcome
category and payload ownership, suspension/resumption continuation, live
borrows, completion synchronization, source provenance, and resolved
target/profile requirements through lowering.

---

## § 78 Threads

§ 78(1) Physical thread operations remain distinct from tasks.

§ 78(2) Semantic IR preserves:

```text
physical thread execution kind
callable, return type, arguments, and captures
ThreadConfig and ThreadSetting classification
target-resolved configuration decisions
explicit ThreadStorage identity, capacity, and borrow
creation transaction and ThreadID
eager/deferred start state
one-shot join capability
selectable join readiness and commit
join cancellation race
result, panic, and termination availability and ownership
observer metadata retention
detach and explicit result discard
RequestCancel and ThreadContext
thread-local dependency
publication and completion-synchronization edges
blocking effects, target requirements, and source provenance
```

§ 78(3) Task migration and physical-thread affinity must remain distinguishable where relevant.

§ 78(4) Thread-local references/capabilities retain physical-thread dependency.

§ 78(5) Verification rejects duplicated join capability, result extraction more
than once, terminal payload access without the matching joined terminal status,
premature explicit-storage borrow release, and observer acquisition of owning
lifecycle or terminal-payload authority.

§ 78(6) `Thread.Yield()` remains a physical scheduler hint distinct from task
scheduling, cancellation observation, and memory synchronization.

---

## § 79 Transfer boundaries

§ 79(1) Transferability-validated boundaries retain enough facts to distinguish:

```text
owned task transfer
borrowed task transfer
owned thread transfer
borrowed thread transfer
process adapter transfer
ISR handoff
foreign callback-context transfer
```

§ 79(2) Exclusive ownership transfer is not concurrent sharing.

§ 79(3) Process transfer is not ordinary pointer/value bit-copy unless the process/IPC contract explicitly defines such representation.

§ 79(4) Lowering must preserve source ownership commit/failure semantics.

---

## § 80 Channels and synchronization

§ 80(1) Channel send/receive/select and synchronization operations remain explicit where order/ownership/blocking semantics matter.

§ 80(2) Ordinary-channel Semantic IR preserves channel identity, endpoint
identity, capacity/options, sender identity and generation, message/ticket
generation, optional-capability facts, and selected target requirements.

§ 80(3) A consuming send preserves its exact result type and conditional
ownership: ownership commits only for the outcome defined as committed by
`rules/concurrency/channels.md`, while `Closed(T)`, `WouldBlock(T)`, and every
non-selected branch retain or return the source value as specified there.

§ 80(4) Receive, revocable send, ticket-owned revoke, expiration, discard,
close, and statistics preserve their exact result/outcome, deadline, terminal
disposition, counter, destruction, and generation facts.

§ 80(5) Select readiness remains separate from commit. Readiness inspection
must not move a message, remove a receive value, create a ticket, increment a
counter, or change a queue/message terminal state.

§ 80(6) Channel wait cancellation classification and send-publication /
receive-acquire synchronization remain explicit until equivalent lowering
contracts exist.

§ 80(7) Mutex/guard operations retain scoped capability semantics.

§ 80(8) Atomic operations retain memory-order/target requirements defined by concurrency rules.

§ 80(9) Volatile access must not be lowered as synchronization.

§ 80(10) Semantic IR and concurrency analysis share canonical memory-location identity.

§ 80(11) Select remains an explicit source-ordered operation with canonical
candidate kinds and identities, exact operand/result types, source provenance,
target requirements, one-time prepared values, conditional ownership, resource
identity, readiness state, selected-branch identity, atomic commit state,
non-selected rollback/release, optional monotonic deadline, optional final
default, and current-execution cancellation state.

§ 80(12) IR verification rejects more than one committed branch, ownership
transfer by a non-selected branch, consumption of a non-selected join
capability or task-await handle, ticket creation or guard/permit acquisition by
a non-selected branch, and simultaneous selected commit and pre-commit select
cancellation.

§ 80(13) The selected operation contributes its ordinary synchronization edge;
select itself adds no generic synchronization edge.

---

## § 81 Cancellation and structured concurrency

§ 81(1) Cancellation request is distinct from task/thread completion.

§ 81(2) Structured-concurrency scopes preserve child lifecycle and cleanup obligations.

§ 81(3) A scope may discharge dependencies only after canonical child completion and result/dependency handling.

§ 81(4) Detached execution remains an explicit escape/transferability boundary.

§ 81(5) `Task.Yield()` preserves logical execution kind, real task-context
availability, scheduling-point identity, migration permission/restriction, and
the first-commit state between normal yield and current-task cancellation. It
creates no memory-synchronization edge.

§ 81(6) Semantic IR must not manufacture a root task context for ordinary
program entry merely because lowering uses executor machinery.

---

## § 82 Thread-local storage

§ 82(1) Thread-local storage retains its key identity, concrete value type,
initializer kind/value or callable identity, initializer effects, and one
physical-thread attachment-generation identity.

§ 82(2) Task migration does not move thread-local storage identity.

§ 82(3) References into thread-local storage carry key, generation, lifetime,
and shared-versus-mutable provenance.

§ 82(4) Semantic IR must not treat thread-local as ordinary process-global static storage.

§ 82(5) Semantic IR preserves lazy first access, initialization-in-progress and
failed state, successful initialization-order registration, `Replace`
ownership exchange, exact-once destruction, and foreign attachment ownership.

§ 82(6) Verification rejects duplicate initialization or destruction,
conflicting TLS borrows, cross-generation references, a user factory executing
twice for one key/generation, and `ThreadAttachment` cleanup on another
physical thread. Concrete operation names remain owned by this rulebook rather
than the source-language TLS rulebook.

---

## § 83 Platform operations

§ 83(1) Platform-specific operations remain explicit.

§ 83(2) Examples include:

```text
raw syscalls
fixed-address access
target intrinsics
interrupt operations
architecture-specific instructions
platform error access
runtime mappings
```

§ 83(3) Each operation retains selected-target applicability and semantic contract.

§ 83(4) Unsupported selected-target operations are rejected before incompatible lowering.

---

## § 84 Volatile access

§ 84(1) Volatile read/write are explicit semantic operations.

§ 84(2) Semantic IR retains:

```text
external storage identity
access width/type
address space
ordering constraints
physical access contract
effects
source provenance
```

§ 84(3) Volatile read produces an ordinary detached snapshot value after the physical access.

§ 84(4) Copy/move of that snapshot must not repeat the physical access.

§ 84(5) Volatile remains distinct from atomics/synchronization.

---

## § 85 Hardware register operations

§ 85(1) Hardware register accesses remain explicit semantic operations or immutable verified plans until target-aware lowering materializes them.

§ 85(2) Semantic IR preserves at least:

```text
logical register operation
hardware resource identity
endpoint/physical operation identity
selected physical plan
read/write projections
transaction footprints
shadow observations/invalidations/pending writes
specialized field effects
compiler ordering
hardware ordering/completion
access-context requirements
fault behavior
```

§ 85(3) Lowering must not reconstruct these facts from address/width/naming convention.

§ 85(4) (MD-077, 2026-10-22) These facts travel in the § 21(5) operation families. Hardware operations are effect-ordered relative to every operation their hardware or compiler contracts order, and volatile access is never reinterpreted as atomic synchronization. A logical operation realized by several physical transactions remains one coherent operation, with explicit sub-operation ordering, completion, collateral effects and a partial-failure contract. When no semantics-preserving plan exists for the selected target, the operation fails closed with an operation-specific capability diagnostic.

---

## § 86 Interrupts and ISR roots

§ 86(1) Resolved interrupt bindings retain canonical named/logical interrupt identities and target binding facts.

§ 86(2) ISR entry remains distinct from ordinary callable entry.

§ 86(3) Semantic IR preserves generated claim/dispatch/completion/wrapper operations where the selected platform requires them.

§ 86(4) `@isr`/`@interruptSafe` constraints preserve transitive `noPanic`, `noAlloc`, and `noBlock` proof.

§ 86(5) Unsafe does not erase ISR context requirements.

§ 86(6) Interrupt return must not bypass required ordinary cleanup.

---

## § 87 FFI calls

§ 87(1) Extern calls retain:

```text
foreign symbol identity
ABI/calling convention
safe versus unsafe-extern caller contract
ABI parameter/return types
ownership/retention/nullability
foreign type identity
varargs/callback adaptation
effect/trust provenance
target restrictions
native dependency identity
```

§ 87(2) An extern call does not automatically create `Result`, `Option`, or ownership semantics.

§ 87(3) Safe wrappers remain ordinary Semantic IR around the extern operation.

§ 87(4) Foreign retention/callback-thread facts remain explicit where needed by lifetime/transferability.

---

## § 88 Unsafe operations

§ 88(1) Unsafe operations remain marked with operation identity and trust provenance.

§ 88(2) Unsafe metadata supports verification, auditing, diagnostics, and generated-code inspection.

§ 88(3) Unsafe does not alter ordinary ownership/type/effect rules.

§ 88(4) A compiler-proven invalid operation must not become valid IR merely because the source used `unsafe`.

§ 88(5) Safe-wrapper boundaries may retain internal trust provenance without making callers unsafe.

---

## § 89 Inline assembly boundary

§ 89(1) Inline assembly remains a semantic trust/effect boundary until the canonical inline-assembly rulebook lowers its complete contract.

§ 89(2) Semantic IR must preserve at least the information supplied by that rulebook for:

```text
inputs/outputs
register constraints
clobbers
memory access
volatile/ordering behavior
control flow
stack behavior
possible trap/abort
blocking/I/O/external mutation
target applicability
```

§ 89(3) This rulebook does not define inline-assembly source syntax.

§ 89(4) The `asm` operation keeps the template with its `{alias}` names and the
resolved contract: inputs, outputs and their aliases, immediate values, the function
or static of each symbol, clobbers, the access, address and size of each memory
range, the stack bound, trusted effect claims and `noreturn`. A symbol is a link
dependency of the function. An `asm` with `noreturn` is followed by a synthesized
`unreachable` with the reason `asm-noreturn`, and no other operation has that reason.

§ 89(5) For a direct LLVM IR payload the operation keeps the instruction and
declaration texts with their source mapping, the SSA aliases of inputs and
outputs, consuming transfers, typed results, symbol identities, memory, stack and
effect contracts, `noreturn` and the unsafe origin
(`rules/platform/inline_assembly.md` § 159). Passes treat the payload as opaque:
it is removed or changed only with a sound proof.

---

## § 90 Source locations

§ 90(1) Every user-originating operation should retain a source location.

§ 90(2) Synthesized operations retain:

```text
originating source construct
synthesized marker
optional reason/provenance
```

§ 90(3) Source mapping must survive Semantic IR transformations and lowering as required by diagnostics/debug information.

§ 90(4) Source provenance, semantic declaration identities, Place and projection
identities, availability transitions, concrete specialization identities, and
synthesized-origin relations required by
`rules/compiler/debug_information.md` remain available until all requested
debug consumers are complete. A pass must not discard or coarsen them merely
because source semantic analysis no longer needs them.

§ 90(5) Debug lowering consumes the canonical Semantic IR availability facts;
it does not define a second debug-specific availability lattice. Synthesized
operations retain their origin relation for stepping policy, and concrete
specialization identity remains independent of machine address and backend
symbol spelling.

§ 90(4) Diagnostics prefer the original user location over synthetic helper locations.

---

## § 91 Semantic plans versus AST

§ 91(1) Semantic IR builders consume immutable resolved semantic plans/facts rather than mutating/requerying AST where a canonical plan exists.

§ 91(2) Examples include:

```text
ResolvedMatchPlan
ResolvedStructLiteralPlan
ResolvedStructMemberPlan
resolved try-handler plan
resolved call/ownership commit plan
resolved iterator plan
resolved hardware register plan
resolved allocation/Arena plan
```

§ 91(3) Exact plan type names are implementation details.

§ 91(4) AST nodes must not be used as the canonical identity of a Semantic IR operation.

---

## § 92 Resolved iterator plan

§ 92(1) Sema should provide an immutable resolved iteration plan or equivalent facts.

§ 92(2) The plan records:

```text
iteration category
source expression identity
iterator construction/selection if any
Iterator[T] conformance identity where used
resolved Next() target
yield type
loop binding modes
iterator mutation/ownership mode
structural-stability dependency
effects
cleanup/destruction
source location
```

§ 92(3) Semantic IR generation must not discover iteration by probing method names.

§ 92(4) Iterator protocol lowering must be deterministic across compiler/LSP builds.

---

## § 93 Basic blocks

§ 93(1) Semantic IR control flow consists of basic blocks or equivalent structured regions.

§ 93(2) Each block contains:

```text
BlockID
block parameters
ordered operations
exactly one terminator
```

§ 93(3) Fallthrough is not implicit.

§ 93(4) Terminators include semantic branch, conditional branch, switch, return, propagation, panic/termination, and verified unreachable forms as needed.

---

## § 94 Branch arguments

§ 94(1) Values/state crossing block boundaries use block arguments or an equivalent explicit mechanism.

§ 94(2) Branch arguments match destination types.

§ 94(3) Ownership/availability/storage state must also join compatibly.

§ 94(4) Mutually exclusive branches may carry the same pre-branch owner to different successors, but a join must not create duplicate live owners.

§ 94(5) Conditional cleanup/drop state must join conservatively.

---

## § 95 Function-local semantic records

§ 95(1) Semantic IR may retain function-local records for complex source constructs after CFG expansion.

§ 95(2) Records may support diagnostics/tooling for:

```text
match arms
iterator loops
try handlers
closure captures
Arena operations
spawn/call transfers
hardware plans
```

§ 95(3) Such records retain semantic identity/provenance and must not retain AST as authority.

---

## § 96 Semantic verifier

§ 96(1) Semantic IR has a dedicated verifier.

§ 96(2) The verifier checks structural and semantic consistency without rerunning all source analyses.

§ 96(3) It must reject at least:

```text
unresolved/invalid types
invalid operands/results
invalid block targets/terminators
branch argument mismatch
ownership duplication
use after move/discard/release
invalid whole-value use of partial availability
invalid conditional state
duplicate/missing destruction
invalid initialization
invalid reference origin/dependency
invalid Arena state/domain/epoch sequence
invalid call/receiver/iterator target
invalid Result/Option projection
invalid error/try flow
invalid effect/guarantee contradiction
invalid panic/check reason
invalid target/platform applicability
invalid transfer/synchronization state
invalid source/synthetic provenance where required
```

§ 96(4) Verifier failures are internal compiler errors.

§ 96(5) For Places and direct references the verifier additionally rejects inconsistent root/projection types, increased authority, invalid field/array/union projections, an array element Place that is not bounds-proven or guarded, a union payload Place without variant proof, a copied `ref mut`, a reborrow that does not narrow, malformed dynamic validity guards, incompatible reference comparison, inconsistent BorrowID/LifetimeID, use after a resolved borrow end, invalid returned-reference origin, and a Place escaping as a language value.

---

## § 97 Verification schedule

§ 97(1) Verification runs:

```text
after initial Semantic IR generation
after each Semantic IR transformation in debug/assertion compiler builds
before Sec MLIR lowering
before serialization/caching when required
after deserialization/cache load
```

§ 97(2) A release compiler may reduce intermediate verifier frequency but must not skip required boundary verification.

---

## § 98 Semantic IR transformations

§ 98(1) Semantic IR transformations preserve Sec semantics.

§ 98(2) Permitted examples include:

```text
control-flow canonicalization
cleanup insertion/normalization
try/Result propagation expansion
match CFG canonicalization
iterator-loop canonicalization
ownership-state normalization
constant folding using Sec semantics
unreachable-block removal after proof/diagnostics
trivial copy elimination
proven check elimination
generic specialization
Arena capacity/check specialization
reference-check elimination after proof
```

§ 98(3) Transformations may become target-plan-aware only when explicitly classified and must preserve target-independent semantic contracts.

---

## § 99 Forbidden semantic transformations

§ 99(1) A transformation must not without proof:

```text
alter evaluation order
alter observable cleanup/destruction order
introduce hidden allocation
introduce hidden ownership transfer
change allocation domain/provider
remove required check
change Result/panic behavior
change unsafe/trust boundary
convert fallible handle resolution to trap
convert panic to Err
reconstruct iterator discovery by method name
replace Iterator[T] semantics with a closed user-visible iterable whitelist
relocate live Arena allocations during growth
erase storage/reference/ownership facts before downstream consumers finish
introduce stronger backend alias/lifetime assumptions
```

---

## § 100 Optimization boundary

§ 100(1) Semantic IR optimization focuses on transformations requiring Sec semantic knowledge.

§ 100(2) General machine-oriented optimization belongs primarily in Sec MLIR/standard MLIR/LLVM.

§ 100(3) Semantic simplification may use ownership, type, effect, reference, iterator, error, Arena, or platform proofs.

§ 100(4) Observable Sec behavior must remain unchanged.

---

## § 101 Observable behavior

§ 101(1) Observable behavior includes where applicable:

```text
returned values
externally visible writes
volatile/MMIO transactions
FFI/syscalls
errors/Result propagation
panic/termination behavior
allocation failure/domain behavior
destruction/defer order
synchronization/atomic effects
task/thread lifecycle
hardware ordering/completion
inline assembly effects
required runtime checks
```

§ 101(2) Optimizers may remove unobservable implementation artifacts only after proof.

---

## § 102 Lowering boundary

§ 102(1) Semantic IR lowering to Sec MLIR occurs only when every semantic distinction needed by lower stages is either explicitly represented or proven irrelevant.

§ 102(2) Lowering must not:

```text
re-run source name lookup
re-run overload/member resolution
invent iterator conformance
invent ownership actions
invent allocation
invent panic/error channels
invent target ABI semantics
weaken reference/storage safety
```

§ 102(3) Lowering may select physical representation from plan-resolved facts.

§ 102(4) Generic lowering readiness includes complete concrete substitution,
constraint discharge, and concrete ownership/destruction facts as required by
`rules/compiler/generics_lowering.md`. This check precedes
representation-dependent executable lowering.

---

## § 103 Sec MLIR relationship

§ 103(1) Sec MLIR is a lowering representation, not the source of language semantics.

§ 103(2) High-level Sec MLIR may preserve semantic operations such as:

```text
ownership/move/copy
struct/union/Result/Option operations
Arena state/domain operations
checked arithmetic
reference/storage operations
task/thread operations
hardware-register operations
panic/check operations
```

§ 103(3) The exact Sec dialect schema/version is implementation-governed.

§ 103(4) Semantic IR may support a concept before Sec MLIR has a corresponding executable lowering; governance tracks that gap.

---

## § 104 Layout boundary

§ 104(1) Target-independent Semantic IR may retain unresolved plan-sensitive layout requirements.

§ 104(2) Before layout-sensitive lowering, a concrete `CompilationPlan` provides canonical `ResolvedLayout` facts.

§ 104(3) Semantic IR types remain semantic even after attaching resolved layout identity.

§ 104(4) LLVM/MLIR data layout is not a competing Sec layout authority.

§ 104(5) Written struct layout modifiers (`pack`, `minAlign`, `byteOffset`; MD-019) reach Semantic IR as typed, source-located requirements of the struct or field. `ResolvedLayout` computes the final field alignments, exact offsets, aggregate alignment, size, padding and stride from them under `layout.md` §§ 27–29; natural alignment, type and field minima, packing, offsets and ABI requirements stay distinct resolved facts, and no lowering pass recomputes their precedence.

---

## § 105 Incremental compilation

§ 105(1) Semantic IR structure supports the canonical incremental-compilation
contract in `rules/compiler/incremental_compilation.md` without transferring
Semantic IR meaning or verifier ownership to that rulebook.

§ 105(2) Potential cache boundaries include:

```text
resolved module interface
canonical type declarations
conformance/specialization summaries
validated function Semantic IR
resolved semantic plans
target-plan-specific derived facts
```

§ 105(3) Cached Semantic IR includes sufficient schema/rulebook/compiler/target/profile dependency identity to reject incompatible reuse.

§ 105(4) Incremental reuse must not weaken verification.

---

## § 106 Versioning

§ 106(1) Semantic IR has an internal schema/version.

§ 106(2) The version changes when incompatible operation/type/invariant/serialization semantics change.

§ 106(3) The compiler rejects incompatible serialized Semantic IR.

§ 106(4) No long-term external compatibility guarantee is required before the format is declared stable.

§ 106(5) This rulebook's document revision (2.0) is distinct from the executable Semantic IR schema version (currently 1). A new section here does not itself require an executable schema bump. The Sec MLIR dialect and lowering versions are a third, independent numbering; they neither change the document revision nor promote the compiler's default emission schema.

---

## § 107 Determinism

§ 107(1) Equivalent source plus equivalent `CompilationPlan` must produce deterministic semantic identities/order where those artifacts are persisted, tested, or compared.

§ 107(2) Determinism includes:

```text
symbol/type/value IDs where stable form exists
generic specialization identities
interface/conformance resolution
iterator plan identity
effect ordering
generated platform artifact identities
serialized record order
diagnostic cause ordering
```

§ 107(3) Compiler-host map iteration, address layout, or thread scheduling must not determine semantic output.

---

## § 108 Textual debug form

§ 108(1) The compiler should expose a readable textual Semantic IR form.

§ 108(2) It may show:

```text
modules
types
symbols
functions
blocks
values
Place/ownership state
cleanup
effects
references/storage
iterator/Arena/concurrency operations
source locations
```

§ 108(3) The textual form is compiler/debugging syntax, not Sec source syntax.

§ 108(4) It must not be accepted as user Sec source.

§ 108(5) Place and reference output prints the stable Place/root ID, the structured projection path, arbitrary-precision constant indexes, reference kind, BorrowID/LifetimeID, validity policy, epoch dependency identity, and address-stability class; source display spelling is never the semantic identifier.

---

## § 109 LSP and tooling

§ 109(1) LSP, `sec analyse`, compiler diagnostics, and IR inspection consume the same canonical semantic facts.

§ 109(2) Tooling must not implement a second iterator/interface/ownership/reference/effect model.

§ 109(3) Tooling may expose:

```text
resolved target/conformance
Iterator[T] resolution
ownership/availability transition
borrow/reference origin
effect cause
allocation/Arena domain
panic/check reason
task/thread transfer
hardware plan
source-to-synthesized operation mapping
```

§ 109(4) Tooling facts belong to one compilation snapshot/plan.

---

## § 110 Diagnostics

§ 110(1) Semantic IR itself is not normally the user-facing diagnostic stage, but it preserves enough provenance to explain validated semantic plans and lowering failures.

§ 110(2) Internal verifier diagnostics identify operation identity, semantic invariant, source/synthetic provenance, and relevant canonical IDs.

§ 110(3) When surfaced to users, diagnostics follow the mentor-compiler principle and point back to source constructs rather than exposing internal op names unnecessarily.

---

## § 111 Implementation boundary

§ 111(1) The Semantic IR implementation belongs in a dedicated compiler subsystem.

§ 111(2) It provides or references canonical:

```text
type records
symbol/value/Place identities
operation definitions
module/function/block records
builder APIs
verifier
printer/serializer
semantic-plan bridge
transform interfaces
traversal utilities
```

§ 111(3) AST nodes are not reused as Semantic IR nodes.

§ 111(4) LLVM types/instructions are forbidden from becoming Semantic IR representation dependencies.

§ 111(5) Builder APIs require resolved types and validated semantic plans/operands.

---

## § 112 Required test families: core

§ 112(1) Required tests include:

```text
module/symbol/type/value identity
named/distinct type preservation
constants/target-sized constants
struct plans/spread/default provenance
arrays/slices/strings
enums/unions/Result/Option
properties/static members
units/registers
```

§ 112(2) Tests verify deterministic printing and verifier rejection of malformed records.

---

## § 113 Required test families: ownership and memory

§ 113(1) Required tests include:

```text
copy
move
delayed transfer commit
partial move
conditional availability
is available refinement
discard convergence
replacement
reinitialization
construction failure cleanup
destruction
defer/common LIFO cleanup
reference/borrow origin
raw pointer operations
storage epoch/invalidation
Arena create/alloc/reset/release
```

§ 113(2) No lower representation may reconstruct these semantics from dead/unused SSA values.

---

## § 114 Required test families: control/error/panic

§ 114(1) Required tests include:

```text
if/while/switch CFG
match one-evaluation and guarded commit
try handler ordering/guards/unmatched propagation
Result/Option projections
checked arithmetic reasons
return try
fallible property assignment
assert
panic reason/provenance
checked unreachable
cleanup on all applicable exits
```

§ 114(2) `try` must not absorb panic.

---

## § 115 Required test families: Iterator[T]

§ 115(1) Required tests include:

```text
user-defined concrete type explicitly conforms to Iterator[T]
generic Iterator[T] specialization
resolved Next() Option[T]
static Next target identity
None loop termination
Some value binding
by-value copy binding
shared borrow binding
mutable borrow binding
move-only yielded value rejection for plain copy iteration where applicable
iterator state destruction
iterator effect propagation
structural mutation conflict
no naming-convention iterator discovery
no mandatory runtime dispatch solely for Iterator[T]
compiler-known collection specialization remains semantically equivalent
```

§ 115(2) Compiler and LSP must resolve the same Iterator conformance/Next target.

---

## § 116 Required test families: collections/shaped

§ 116(1) Required tests include:

```text
collection kind/element metadata
backing invalidation operation
collection iteration dependencies
shaped rank/shape/stride/layout
scalar versus range indexing
tensor_view borrowing
broadcast/materialization effects
shape check preservation/elimination
```

---

## § 117 Required test families: concurrency

§ 117(1) Required tests include:

```text
task spawn/await/join
fallible spawn
owned/borrowed transfer
thread creation/join
task migration/thread-local affinity
channel ownership commit/failure
mutex guard capability
atomic operation identity/order
cancellation versus completion
structured concurrency cleanup
result dependency transfer
```

---

## § 118 Required test families: platform/unsafe

§ 118(1) Required tests include:

```text
FFI ABI/ownership/retention
unsafe provenance
RawPtr volatile operations
fixed-address operations
hardware-register plans
interrupt identity/root/generated wrapper
ISR effect guarantees
inline assembly semantic contract bridge
unsupported target rejection
```

---

## § 119 Required test families: lowering

§ 119(1) Required tests include:

```text
Semantic IR verification before Sec MLIR
semantic type identity survives until allowed lowering
no hidden allocation
no ownership inference in lowering
no iterator rediscovery in lowering
Arena domain/state/epoch preserved
panic versus Result preserved
reference/handle failure semantics preserved
hardware transaction semantics preserved
backend metadata no stronger than Sec proof
```

---

## § 120 Completion criteria

§ 120(1) Core Semantic IR support is complete when every Sec 0.1 source construct that survives semantic analysis has one canonical representation or resolved semantic plan consumable by lowering.

§ 120(2) Ownership/memory support is complete when Place identity, availability, copy/move, cleanup, references, storage, allocation, Arena, and destruction are explicit/proven through the IR.

§ 120(3) Error/panic support is complete when Result/Option/try/checked operations/assert/panic/cleanup remain distinct and verified.

§ 120(4) Iterator support is complete when `Iterator[T]` conformance and `Next() Option[T]` resolution are represented canonically without runtime-dispatch or closed-whitelist assumptions.

§ 120(5) Collections/shaped support is complete when their semantic descriptors, storage/view relationships, effects, and checks survive to appropriate lowering.

§ 120(6) Concurrency support is complete when task/thread/channel/synchronization/transfer/completion semantics are represented explicitly.

§ 120(7) Platform support is complete when FFI, volatile, hardware, interrupts, target operations, and inline-assembly contracts retain exact semantics.

§ 120(8) Verification/tooling support is complete when compiler, LSP, `sec analyse`, serialization, and Sec MLIR consume the same semantic identities/facts.

§ 120(9) Semantic IR must not be marked complete merely because one current Sec MLIR package can lower a subset of operations.

---

## § 121 Core summary

§ 121(1) Semantic IR is the canonical typed meaning of a validated Sec program before lowering.

§ 121(2) It is independent of source spelling and LLVM representation.

§ 121(3) Every ownership-changing, availability-changing, failure, panic, cleanup, allocation, and execution-boundary operation remains explicit until safely lowered or proven irrelevant.

§ 121(4) Canonical Place/storage/reference identities are shared with ownership, borrowing, lifetime, concurrency, and platform analyses.

§ 121(5) Amendments from earlier implementation packages are integrated into the relevant semantic sections rather than remaining separate historical layers.

§ 121(6) `Iterator[T]` is represented as a resolved compiler-known generic interface contract; `for` uses Sema-resolved `Next() Option[T]` semantics and does not rediscover iteration by naming convention.

§ 121(7) Statically resolved iterator conformance does not require runtime dynamic dispatch.

§ 121(8) Arena state/domain/epoch semantics remain explicit and distinct.

§ 121(9) Result/error propagation and panic remain separate control/failure mechanisms.

§ 121(10) Semantic IR preserves compiler-owned effects and verified guarantees.

§ 121(11) Tasks, threads, collections, shaped values, hardware, interrupts, and unsafe/FFI operations are first-class semantic concerns rather than lowering-only accidents.

§ 121(12) Sec MLIR implements Semantic IR meaning; it does not redefine the language.

## § 122 Concurrency v2 synchronization facts

Semantic IR preserves, without forcing the owning language rulebooks to define
duplicate opcode lists:

- atomic storage identity, resolved `Atomic[T]`, load/store/RMW kind,
  successful-versus-failed `CompareExchange`, success/failure orders, explicit
  fences, target requirements, synchronization/publication, provenance;
- mutex identity and protected `T`, acquisition kind and duration/Context
  input, exactly-one outcome, guard identity/execution owner, forwarding,
  release, cancellation/deadline registration, synchronization, provenance;
- distinct Task/Thread cancellation identity, request/observation, terminal
  `cancel`, inferred callable requirement, cancellation-point winner, Context
  and source/parent/deadline/first-cause identity, and Context error versus
  terminal execution cancellation;
- process execution kind, callable entry, `Process[T]` and creation-error
  identity, transfer adapters, startup prepare/commit/rollback, lifecycle,
  observer/wait/join/detach/termination/reaping, terminal payload, and target
  requirements.
- IPC operation kind, logical resource identity distinct from capability owner
  and native handle identity, shared backing and synchronization identities,
  monomorphic message/transfer identity, and route-specific transfer adapter;
- prepared capability transfer or typed materialization, semantic commit,
  rollback cleanup, and conditionally consumed sources that remain owned on
  failure, including `IPCSender.Send`, Command Resource configuration, and
  process startup transfer;
- selectable IPC readiness without destructive commit, waiting effects,
  process-shared atomic order/scope, and the source provenance required by
  diagnostics and cross-process race/deadlock analysis.

Successful compare-exchange is a modification/RMW; failure is read-only.
Lowering consumes these verified facts and the immutable `CompilationPlan` and
may erase IPC semantics only after ownership, commit/rollback, cleanup, target
adapter, readiness, lifecycle, synchronization scope, and error mapping are
concretely preserved.

---

## § 123 Atomic fence operation

§ 123(1) An explicit fence (`atomic.Fence(order)`, `rules/concurrency/atomics.md` §§ 26, 40) is the Semantic IR operation `OpAtomicFence`, printed as:

```text
atomic.fence order=Acquire
atomic.fence order=Release
atomic.fence order=AcqRel
atomic.fence order=SeqCst
```

§ 123(2) It has a typed `AtomicOrder` field, **no operands, no results and no successors**. The admitted orders are exactly `Acquire`, `Release`, `AcqRel` and `SeqCst`; `Relaxed`, a missing order or any other spelling is rejected by the verifier. The order stays explicit through verification, printing, serialization and transformations.

§ 123(3) The operation exists in Semantic IR independently of the numbered Sec MLIR package level: this assigns atomics to no package and widens no package inventory. Schema 20 emits it as `sec.atomic.fence`; an older schema cannot, and emission then fails closed with an explicit unsupported-lowering diagnostic and never omits, replaces or weakens a fence. Source-level `MemoryOrder` semantics and platform atomic capability validation (MD-095) remain owned by `atomics.md` (MD-096, 2026-10-18).


---

## § 123A Atomic object operations

§ 123A(1) An operation on an `Atomic[T]` object (`rules/concurrency/atomics.md` §§ 12–25) is one of four Semantic IR operations, built only from Sema's validated memory-operation plan:

```text
atomic.load %ref operation=Load element=!T order=Acquire ...
atomic.store %ref %value operation=Store element=!T order=Release ...
atomic.rmw %ref %value operation=FetchAdd element=!T order=AcqRel ...
atomic.compare-exchange %ref %expected %desired operation=CompareExchange element=!T order=AcqRel failure-order=Acquire ...
```

`atomic.rmw` covers `Swap`, `FetchAdd`, `FetchSub`, `FetchAnd`, `FetchOr` and `FetchXor`, named by its `operation` field.

§ 123A(2) Operand 0 is the object: a reference of type `ref atomic<T>`, or the Place of its storage (a local, a static, a field or element below one, or the referent of a checked reference). The Semantic IR type is `atomic<T>` with the identity `core::Atomic`. The object is never read as a value to reach an operation, and a value without storage is refused, since each operation would then have its own copy. The reference or Place carries the storage identity; `storage=resolved` records that Sema resolved it to a canonical Place, and `storage=unknown` that it may alias any atomic object. Value operands and the load/RMW result have type `T`; the compare-exchange result is the resolved outcome union. An omitted source order is retained as `SeqCst` (atomics.md § 25).

§ 123A(3) Each operation lists its normal outcome paths with order, read, modify, read-modify-write and release-sequence effect (start, continue, break). The verifier enforces the atomics.md § 24(1) order matrix and the classification: a load only reads; a store only modifies and breaks predecessor release sequences; an RMW reads and modifies; a compare-exchange has an `Exchanged` RMW path with the success order and a read-only `NotExchanged` path with the failure order, which is never `Release` or `AcqRel`. A read-only path cannot affect a release sequence, and no other operation may carry atomic facts.

§ 123A(4) Like § 123(3), these operations belong to no numbered Sec MLIR package. They require package-15 references and Places. Schema 20 emits them (`rules/mlir/dialect-versions/sec_mlir_dialect_v20.md` § 16); an older schema rejects the `atomic` type and the operations with an explicit unsupported-lowering diagnostic. No stage erases, reorders or weakens them.

§ 123A(5) `atomic.new %value : atomic<T>` is the constructor `Atomic(value)`: one object that no other thread can reach yet, holding a value of type `T`. It is the only operation that yields an `atomic<T>` value, and it carries no capability evidence. Its result initializes storage, so a local or parameter that holds an atomic object always has storage of its own. Static storage starts as the constant of its element instead (atomics.md § 11(4)).

---

## § 123B Atomic capability evidence (MD-095)

§ 123B(1) Integrated 2026-11-24 from `rules/corrections/applied/MD-095-atomic-capability-requirements-correction-2026-11-24-20261124.md` (`rules/concurrency/atomics.md` §§ 37A, 46(7)). The operations of §§ 123–123A keep their names, operands and printing; no opcode is added, no Sec MLIR package is assigned and atomics are never inferred from ordinary load/store patterns.

§ 123B(2) Each atomic object operation preserves, besides its §§ 123A(2)–(3) facts, its capability requirement: semantic source type, concrete carrier and storage representation, access extent and guaranteed storage alignment (or the outstanding layout facts), operation and requested orders, the canonical execution-context categories with `NoBlocking`/`InterruptSafe` and relevant target refinements, the plan identity and source provenance. A fence carries the same without carrier and layout. A callable reachable from several contexts keeps one requirement per applicable invocation contract.

§ 123B(3) Each requirement carries either the supported capability evidence (implementation identity, provenance and guarantees from the canonical plan capability service) or an explicit unresolved obligation (`Unknown`) with its missing fact. Proven `Unsupported` is a diagnostic, never an IR state. An unresolved obligation is valid in analysis-only Semantic IR; executable lowering requires every relevant operation to have a complete layout, resolved contexts and supported evidence, and otherwise fails closed (`atomics.md` §§ 37A(12), 47(9)–(10)). Evidence stays bound to the plan and its fingerprints and is never rewritten by a later pass.

---

## § 124 Exact integer conversion

§ 124(1) A built-in integer-to-integer conversion that Sema has **proved exact** is `numeric.convert-exact` (`NumericConvertExactOp`), lowered to Sec MLIR `sec.numeric.convert_exact`; it is the operation of § 59(7)–(10) for every proved-exact binary numeric conversion, and no second integer-only operation exists. It has one operand, one result and no failure edge. The integer proof contract of MD-104 (2026-10-18) holds unweakened within it.

§ 124(2) The operation may be emitted only from a Sema-resolved, plan-compatible conversion contract (`ResolvedIntegerConversion`). The contract retains the source and target semantic types, their integer domains, widths and signedness, the CompilationPlan the proof was made for, the proof basis (compile-time constant or source type domain) and whether exactness is proven. The builder and verifier never rediscover enum domains or target widths from lowered bits, and lowering never weakens the proof (`rules/types/types.md`, "Exact integer conversion proof").

§ 124(3) The proof is made for the **selected CompilationPlan** (Option A): `int`, `uint` and other target-sized types use that plan's widths, never the host's, a universal `int64` or an unresolved layout. A proof made for another plan, or with missing plan facts, is not reused; it is recomputed or the conversion fails closed. A conversion that is not proven exact is a checked conversion with `ConversionError` (MD-012) and is never lowered as `numeric.convert-exact`; where checked conversion is not lowerable yet the track rejects it with an unsupported-lowering diagnostic instead of truncating.

---

## § 125 Character comparison through integer comparison

§ 125(1) Comparison of two `char` or two `rune` operands (`==`, `!=`, `<`, `<=`, `>`, `>=`) reuses `int.compare`. Sema may record character-specific operator kinds for typing and diagnostics; Semantic IR keeps the `char`/`rune` operand types and provenance on `int.compare`, and its verifier admits same-type character operands under this contract while rejecting mismatched character types. Sec MLIR `sec.int.cmp` likewise admits `!sec.char` / `!sec.rune`, and lowering via `char -> ui8` and `rune -> ui32` makes relational predicates unsigned; the result is `bool`. No separate character comparison operation exists, and this adds no character arithmetic (`rules/foundations/operators.md`, "Rune ordering"; MD-105, 2026-10-18).


---

## § 126 Slice semantic values

This section is the normative representation contract of slices, not a claim of
complete implementation. §§ 45–48 own Place and reference semantics.

### § 126.1 Slice semantic category

A slice is a bounded direct safe reference over a contiguous sequence.

Canonical source categories:

```text
shared slice:  ref T[]
mutable slice: ref mut T[]
```

They are distinct from owning dynamic `T[]`.

---

### § 126.2 Slice value facts

A slice value retains:

```text
element TypeID
shared/mutable authority
runtime length
normalized spatial range
origin Places
storage identities
BorrowID
LifetimeID
validity policy
epoch dependency
address stability and separate pin dependency
address space
```

These facts may be attached to the value or stored in an analysis side table.

---

### § 126.3 Runtime length

Slice runtime length is semantic value data.

It is not part of type identity.

Two slices of the same element type and authority but different lengths have
the same source type.

---

### § 126.4 Normalized range

Every valid slice range uses canonical half-open form:

```text
[start, endExclusive)
```

Static endpoints use arbitrary precision.

Dynamic endpoints use stable compiler analysis identity.

---

### § 126.5 Empty slices

Length-zero slices are valid.

They retain origin/borrow facts even though no element can be accessed.

No element Place may be produced without a successful bounds proof/check.

---

### § 126.6 Explicit construction

Semantic IR produces a source slice only from an explicit source borrow or
reborrow plan.

A bare source SliceExpression is not enough.

---

### § 126.7 Fixed-array slice borrow

Slice borrow from a fixed-array Place records:

```text
source Place
normalized start
normalized length
BorrowID/LifetimeID
shared/mutable authority
reference validity facts
```

It does not copy the array.

---

### § 126.8 Slice reborrow

Reborrow from another slice:

```text
preserves storage identity
narrows/equal spatial extent
narrows/equal lifetime
preserves or weakens authority
preserves compatible epoch/address-stability/pin/address-space facts
```

Shared cannot become mutable.

---

### § 126.9 Shared slice copy

Shared slice copy is explicit semantic reference-value copy.

It does not copy elements.

---

### § 126.10 Mutable slice move

Mutable slice transfer is move-only.

It transfers holder/exclusive-reference value semantics.

It does not move elements.

---

### § 126.11 Range normalization

Semantic IR distinguishes:

```text
proven range normalization
runtime range check
```

A proven range produces normalized start/length with proof provenance.

A runtime check additionally produces:

```text
failed
RangeError
```

---

### § 126.12 Range error identity

Fallible slice range uses the canonical core `RangeError`.

No slice-specific error representation is introduced.

---

### § 126.13 Ordinary range failure

Ordinary unhandled range failure reaches the canonical bounds panic path with
slice-range provenance.

---

### § 126.14 Slice length

`SliceLength -> uint` represents both source `.Len` and compiler-known
`len(slice)`. Both observe the same non-consuming element count. Length
observation evaluates its operand once, does not allocate and retains the
reference-validity obligations of that operand.

There is no signed `SliceLengthInt` operation, implicit narrowing or signed
representability gate. A signed offset requires a separate explicit checked
conversion under the ordinary conversion rules
(`rules/corrections/applied/md051-md074-md088-length-numeric-string-correction-20261017.md`
§§ 1–3).

---

### § 126.15 Element indexing

Slice indexing produces a semantic Place.

It does not inherently copy/move/borrow the element.

Element use context consumes the Place through the place and reference model of §§ 45–48.

---

### § 126.16 Index bounds

Slice index validity:

```text
0 <= index < runtime slice length
```

Semantic IR distinguishes proven-safe and runtime-checked access.

Runtime-checked element Place formation is control-flow guarded.

---

### § 126.17 Index error identity

Fallible slice index uses:

```text
IndexError.OutOfBounds
```

Ordinary failure uses:

```text
panic.bounds
```

No parallel BoundsError type.

(MD-124, integrated 2026-12-03, `rules/corrections/applied/MD-124-fallible-sequence-element-assignment-correction-2026-11-30-20261203.md` § 7.) A fallible element
replacement `try writable[index] = value` or `try writable[index] <- source`
uses the same index guard, guarded element Place and write operations (§ 45) as the
ordinary write, with the spatial failure lowered to the normal typed
`IndexError.OutOfBounds` error edge, never to `panic.bounds` followed by
recovery. The failure edge evaluates no replacement, forms or accesses no
element Place, destroys no old element, consumes no direct source and publishes
no store; the required validity checks (temporal before spatial) dominate the
success edge's Place access, and only an established proof may omit the check.
The verifier rejects an unchecked index or premature source consumption.
Fixed arrays, slices, dynamic arrays and dynamic lists run natively, with owned
elements too (2026-12-28). A bounded list `list[T, N]` remains a named
fail-closed boundary until its storage is lowered.

---

### § 126.18 Temporal before spatial validity

When a source slice requires dynamic reference validation, that validation
dominates the spatial range/index operation.

`try` converts only the spatial failure.

---

### § 126.19 Element read/write/borrow

Semantic IR does not add separate ownership operations for slice elements.

The operations of §§ 45–48:

```text
PlaceRead
PlaceWrite
ReferenceBorrowShared
ReferenceBorrowMutable
```

apply to the slice element Place.

---

### § 126.20 Ownership boundary

A whole-value read copies a trivially copyable element. A replacement destroys
the old element.

Moving an element out of a slice is not introduced.

---

### § 126.21 Borrow end

Slice lifetime end reuses the canonical direct-reference borrow-end marker.

Slice destruction does not destroy elements or backing storage.

---

### § 126.22 Returned slices

Function return metadata extends direct-reference origin summary with:

```text
slice element type
authority
origin storage class
known normalized range where available
conservative unknown range where not
epoch/address-stability/pin dependencies
```

Returning local-origin slices remains invalid.

§ 126.22(1) *Canonical range origins (MD-115, 2026-10-27; `rules/corrections/applied/MD-115-returned-slice-origin-projections-correction-20261027.md`).*
- **Known range.** The known normalized range is the `ExactRange` step of § 45(12a), serialized `[A..<B]`.
- **Unknown range.** The conservative unknown range is `UnknownRange`, serialized `[?]`. It is used only when a bound is genuinely not statically expressible. It keeps the origin and its containment, and proves no disjointness.
- **Whole views.** An unchanged whole view is the bare origin. A full-open reborrow keeps any existing narrowing.
- **No weakening.** An exact range that Sema established is never weakened because a later stage cannot yet carry it. That path stays unsupported.
- **What is not serialized.** A compiler-local `SliceRangeID` is never serialized as a bound. Epoch, address-stability and pin facts stay in reference metadata, not in the range step.

---

### § 126.23 Dynamic owning sequence boundary

Owning `T[]` is not represented as a slice.

The owner is the dynamic array of § 127; a slice of it borrows its current backing
(§ 127.16).

---

### § 126.24 Physical layout separation

Semantic IR does not define:

```text
base pointer field
length field storage type
epoch field
fat-pointer struct
FFI layout
```

Profile lowering decides the descriptor representation later.

---

### § 126.25 Verifier

Semantic IR verifier must validate:

```text
shared/mutable slice kind
range normalization/proof
range failure/error CFG
range narrowing on reborrow
shared/mutable authority
shared copy / mutable move
runtime length type
slice index guard
element Place type/authority
reference validity ordering
BorrowID/LifetimeID
returned-origin legality
no owning dynamic array conflation
```

---

### § 126.26 Deterministic printer

Print:

```text
slice kind
element type
BorrowID/LifetimeID
validity policy
storage identity
known normalized range
dynamic SliceRangeID
```

Do not print physical address assumptions.

---

## § 127 Owning dynamic arrays

This section is the normative representation contract of owning dynamic arrays,
not a claim of complete implementation. §§ 45–48 own Place and reference
semantics and § 126 borrowed slices; owning `T[]` stays a separate semantic category.

The implemented Semantic IR spells the operations `dynamic-array.empty`,
`dynamic-array.allocate`, `dynamic-array.length`, `dynamic-array.has-backing`,
`dynamic-array.has-capacity`, `dynamic-array.index-in-bounds`,
`dynamic-array.element-place`, `dynamic-array.append-prepared`,
`dynamic-array.append-range-prepared` (compact range-segment Append;
its count equals the ensured capacity),
`dynamic-array.grow-backing` and `storage.establish-domain`,
`storage.advance-epoch`, `storage.end-domain`, `storage.reclaim`; schema 14
carries them as the `sec.dynamic_array.*` and `sec.storage.*` operations
(`rules/mlir/dialect-versions/sec_mlir_dialect_v14.md`). `dynamic-array.data-ptr`
(`slice.data-ptr` for a slice) is the unsafe `.Ptr`: the address of the first element, without a borrow or a
lifetime fact (`rules/mlir/dialect-versions/sec_mlir_dialect_v25.md` § 16).

A direct element borrow or a slice of an owning `T[]` depends on the owner's
current backing incarnation (§ 127.5). Because Sema rejects
growth while such a borrow is live (S1162), the reference stays `proven`
(`lexical-borrow`) and names the owner's backing InvalidationDomainID as its
`invalidation_domain`, without an `epoch_dependency`; the verifier requires a
borrow of a `dynamic-array.element-place` to name exactly that Place's
backing domain (2026-11-23).


§ 127(MD-135) (2026-11-30, `rules/corrections/applied/MD-135-transactional-collection-ownership-correction-2026-11-30-20261130.md` § 8.) A dynamic-array Append keeps its resolved transaction facts: the prepared reusable source or temporary, the conditional transfer, success and failure edges, live-element count, cleanup obligations, provider and backing-transition plan. A destructive source is consumed only on the edge where capacity is ensured, immediately before `dynamic-array.append-prepared`; on the failure edge it stays in its Place with its cleanup obligation, and an unaccepted temporary is cleaned there.

### § 127.1 Dynamic-array type

Semantic IR adds:

```text
DynamicArrayType(Element TypeID)
```

Source spelling:

```text
T[]
```

Length/capacity/backing facts are value state, not type identity.

---

### § 127.2 Ownership

Every `T[]` is MoveOnly.

No ordinary copy operation is valid.

Whole-value transfer uses the move operations of § 35.

---

### § 127.3 Default

Semantic IR provides a non-allocating empty owning value:

```text
length 0
capacity 0
backing none
```

No element default is required.

---

### § 127.4 Value invariant

Every readable dynamic array satisfies:

```text
0 <= length <= capacity
live initialized elements = [0,length)
capacity-only slots are not live T objects
```

---

### § 127.5 Backing facts

A backed array retains/reference facts equivalent to:

```text
storage identity
allocation identity/context
backing relation
reclamation authority
reclamation plan
invalidation domain
epoch
address stability
(relocation class withdrawn; address stability above, MD-084)
memory space
```

---

### § 127.6 Allocation

Allocation is explicit Semantic IR.

Potentially failing allocation produces:

```text
failed
AllocationError
```

and establishes backing only on success.

---

### § 127.7 Partial construction

A partially constructed array remains safe by exposing only the initialized
prefix as logical length.

Cleanup destroys only that prefix.

---

### § 127.8 Internal append

A prepared element may be appended only when capacity is available.

Ownership transfers into the array after successful element initialization.

The logical length increments last.

---

### § 127.9 Growth

Backing growth is explicit and transactional.

Failure preserves the original owner.

Success identifies whether backing invalidation is:

```text
none
epoch advance
domain replacement
```

---

### § 127.10 Storage transitions

Semantic IR explicitly represents:

```text
EstablishDomain
AdvanceEpoch
EndDomain
ReclaimStorage
```

Destruction and reclamation remain separate.

---

### § 127.11 Relocation

Physical backing relocation is not source-level value move.

Element ownership remains with the owning dynamic array.

Relocation invalidates direct dependencies according to the storage domain.

---

### § 127.12 Destruction

Dynamic-array destruction:

```text
destroys initialized elements in reverse logical index order
ends backing domain
reclaims backing only through resolved reclamation authority/plan
```

---

### § 127.13 Arena-backed owner

Arena-backed dynamic arrays still own element object lifetimes.

Array destruction destroys elements.

Arena policy owns raw backing reclamation.

---

### § 127.14 Indexing

Dynamic-array indexing produces a Place (§ 45).

Bounds use runtime length.

Reads, replacement and borrowing then follow §§ 35 and 45–48.

---

### § 127.15 Indexed move boundary

Runtime-index move-out of move-only elements remains unsupported.

No per-index partial ownership mask is introduced.

---

### § 127.16 Slice borrowing

A slice borrow (§ 126) takes a dynamic-array owner Place as contiguous source.

The resulting slice depends on the current backing incarnation.

---

### § 127.17 Length

Semantic IR distinguishes:

```text
DynamicArrayLength -> uint
DynamicArrayLengthInt -> int
```

No implicit narrowing between them.

---

### § 127.18 Internal capacity

Capacity exists as compiler/internal semantic state.

It is not source member semantics.

---

### § 127.19 Effects

Dynamic-array operations may explicitly contribute:

```text
AllocateStorage
RelocateStorage
ReclaimStorage
EstablishDomain
AdvanceEpoch
EndDomain
```

---

### § 127.20 Verifier

Semantic IR verification checks:

```text
MoveOnly classification
length/capacity invariant
initialized-prefix invariant
allocation success/failure use
allocation/reclamation pairing
growth transactional behavior
storage transitions
index guard
element Place backing dependency
slice origin
borrow exclusion for invalidating growth
destruction/reclamation order
```

---

### § 127.21 Physical separation

Semantic IR does not define descriptor field order, pointer shape, allocator ABI,
or physical capacity policy.

---

### § 127.22 Deterministic printer

Print high-level dynamic-array state/provenance deterministically:

```text
element type
logical length identity/value
capacity identity/value where internal
storage/invalidation IDs
allocation/reclamation plan IDs
transition kinds
```

Do not print assumed physical pointer layout.

---

## § 128 Scale-bearing decimal constants and fixed-scale facts (MD-049)

§ 128(1) Integrated 2026-11-22 from `rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md` (MD-049, owner-locked 2026-11-21). The correction holds the full normative text and test vectors T01–T65; this section is its owning summary. A known decimal constant is a pair `(coefficient, scale)` with carrier width, nominal identity, provenance and, where available, the source lexeme. A cached exact rational may accompany it but never replaces the scale; equal rationals may carry different scales, and the lexeme is never the authority for a computed value.

§ 128(2) Semantic IR builds decimal constants, range bounds and defaults only from immutable Sema-resolved coefficient/scale facts and the frozen type-level fixed scale (origin `explicit`, `inherited` or `inferred`, with preferred scale and limiting bound for inferred scales). It never re-parses a default lexeme or re-infers a scale from the AST.

§ 128(3) Construction of a fixed-scale nominal value is checked (exact placement at the scale, coefficient width, contracts in source order). A schema or lowering path that cannot carry the required guard rejects the program explicitly; no optimization may change an observable `.Scale` or turn a nominal value into a plain carrier.

## § 129 Block expressions (MD-157)

§ 129(1) Semantic IR represents a block expression (`rules/foundations/grammar.md` § 67A) with a local result continuation distinct from callable return and spawn completion: each continuing predecessor supplies one compatible initialized result after the block cleanup, a noncontinuing one supplies none, and existing CFG, Place, ownership and cleanup operations express it (a join value or destination storage). The verifier rejects a local return lowered to a callable return, a continuing edge without a result, use of the result before required cleanup and loss of unsafe or effect provenance. No new opcode or schema is mandated.

## § 130 Owner and prepared reservations

§ 130(1) Semantic IR retains enough resolved facts to distinguish an initialized `Owner[T]` from an uninitialized `PreparedOwner[T]` reservation, transfer (`Commit`, `Take`, moves) from termination, allocation failure from initializer failure, payload destruction from backing lifetime, and the two reservation-cleanup outcomes (restored eligible tail capacity or mutation-free termination) (`rules/memory/owner.md` §§ 10(4), 6(8)–(13)). At `AbandonPrepared` the verifier requires the same-ArenaDomain proof and legal mutation authority; the same authority governs any local restoration during automatic cleanup. Ordinary call transfer and cleanup ordering are preserved. Lowering consumes these resolved facts and never invents alias permissions, commit points, initializer selection or provider facts. Exact operation names and physical realization are implementation matters under the canonical verifier requirements.

---

## § 131 MLIR function bodies

§ 131(1) A function with an MLIR body records its signature, parameters and ownership
modes, return and origin contracts, unsafe status, effect and call facts, an
explicit body kind and the authored payload with its provenance. The MLIR
instructions are not duplicated as Semantic IR operations.

§ 131(2) Facts that analyses consume (call graph, effects, boundary ownership,
specialization and cache keys) are obtained through MLIR-supported inspection
before they are used; a fact that cannot be determined is unknown, never
optimistically assumed.

§ 131(3) Verification has four mandatory levels: the Sec declaration, scope, signature,
unsafe and boundary obligations; MLIR syntax, types, SSA, control flow and
operations; Sec-dialect ownership, lifetime, representation, effect and cleanup
facts; and target layout, ABI, dialect and capability after early target
selection. Release optimization disables none of them.

---

## § 132 Callable copy classification and reference validity

§ 132(1) A callable value carries its resolved copy and move classification; transfer,
borrow and cleanup facts follow it, and a shared physical representation never
authorizes a copy.

§ 132(2) A reference or slice whose validity is checked carries its selected policy,
proven or dynamic, with its origin, authority, lifetime and epoch dependency
(`rules/memory/reference_model.md` § 91). Guards validate only the selected domain,
and verification rejects a forged proven state, missing metadata or a missing
guard.

§ 132(3) A structured assembly operation carries its resolved contract: typed outputs, operand classes, symbol identities, stack bound, memory footprint, effect claims with provenance and whether it returns (`rules/platform/inline_assembly.md` § 158).
