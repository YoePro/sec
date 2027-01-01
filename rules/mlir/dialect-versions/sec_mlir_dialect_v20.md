# Sec MLIR Dialect Amendment — Schema v20

- **Status:** Implemented for package 24 (2026-12-22); the sections below name what stays refused
- **Created:** 2026-10-16
- **Last updated:** 2027-01-01 (§ 1 processor metadata); 2027-01-01 (§ 16 atomic objects and fences); 2027-01-01 (§ 13(4) contracts of structured assembly); 2026-12-22
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Canonical path (proposed):** `rules/mlir/packages/sec_mlir_dialect_package24.md`
- **Replaces:** None; additive amendment, preserve existing numbered paragraphs
- **Package:** `SEC-MLIR-P24`

---

## § 1. Schema version and predecessor

Planned v20 after P23 planned v19; checked-in `rules/mlir/sec_mlir_dialect.md` was at v11 when publicly reviewed. New emitter must not claim executable v20 until prerequisites and verifiers work. Compiler-generated module marker: `sec.dialect_version = 20 : i32`.

### Processor metadata

The compiler may carry the selected plan's already-resolved code-generation
processor as optional module strings `sec.processor_cpu`,
`sec.processor_features` and `sec.processor_tune`. Each present value is nonempty;
features use the resolved LLVM feature string, including explicit disabling.
Absence means no explicit processor override, not native-host discovery. These
facts come from the same frozen CPU model used by Sema and object emission;
they do not select a second CPU or grant a source operation any new capability.

Final lowering transfers them to standard LLVM per-definition `target-cpu`,
`target-features` and `tune-cpu` attributes, including generated definitions,
before removing Sec metadata. Declarations acquire no implementation CPU claim.
This preserves target requirements when inlining or LTO no longer has the
original object-command options (inline_assembly.md §§ 110–117;
platform_model.md §§ 6, 8–9). Tuning alone grants no instruction features.
The high-level prohibition on premature call-ABI `llvm.*` attributes remains.

## § 2. Layout reference attribute

Add a typed plan-scoped layout-reference attribute, conceptually `#sec.layout<"L-id", "plan-key">`, or reuse existing `sec.layout_ref` typed metadata. It names one immutable canonical `ResolvedLayout`; it cannot contain a second backend-derived field list.

Implemented 2026-12-18 (MD-019, struct.md § 15A): a complete struct record whose offsets come from `pack`/`minAlign`/`byteOffset` carries `placement = "explicit"`; the dialect accepts the key only on complete struct records with `field_offsets`. It tells native lowering that these resolver offsets may be realized with explicit padding; it is not a second field list.

## § 3. Optional representation transition type

If necessary use `!sec.layout_value<T,layout-id>` as a transient internal wrapper only; prefer existing type+typed layout ref where sufficient. Never make it a new Sec source type, physical ABI or runtime token.

## § 4. Static query operations

`sec.layout.size_of`, `.align_of`, `.stride_of`, `.field_offset`: resolved compile-time results for active plan. Exact result width is the corresponding resolved Sec `uint`/target constant; verifier checks completeness and representability.

## § 5. Representation operations

`sec.repr.materialize`, `.project_field`, `.project_element`, `.project_variant`, `.load_validated`, `.store_validated`, `.check_validity`, `.discharge`. Operands/results must use existing `!sec.place`/value and approved lower storage types without losing authority, provenance, validity or ownership.

## § 6. Field and array proof requirements

Projection from struct requires exact `FieldIdentity` and recorded offset, not ordinal arithmetic. Element projection requires matching base/index/guard and recorded stride. Zero-length source cannot manufacture an element reference.

## § 7. Variant proof requirements

Variant projection requires matching active-variant guard and selected tag/payload layout. Inactive payload bytes have no semantic value.

## § 8. Reference/descriptor representation

Reference/slice/dynamic-array/string/Arena physical layout uses selected plan policy and required epoch/provenance/authority representation; verifier rejects unspecified/mismatched policy and metadata erasure.

## § 9. Typed obligation discharge

Every erased high-level check produces an explicit proof record: `StaticallyDischarged`, `RuntimeMaterialized`, `TransferredToLowerLevel`. `sec.repr.discharge` names the source obligation and exact proof/lower op.

## § 10. Verifiers

Register `--sec-verify-resolved-layouts`, `--sec-verify-representation-lowering`, `--sec-verify-layout-obligations`; run after previous ownership/place/guard verifiers and before dropping high-level metadata.

## § 11. No duplicate layout or ABI engine

Dialect operations do not choose target padding, sret, register calling classes or universal fat pointer. Missing layout facts block materialization.

## § 12. Schema acceptance

All types/attrs/ops roundtrip; required guards dominate; plan mismatch fails; bit-pattern validity is enforced; no high-level obligation disappears without proof; schema v19 predecessors remain tests.

## § 13. Raw pointers and inline assembly

Implemented 2026-12-18 (raw_pointers.md §§ 9, 17(7), 32-33; inline_assembly.md §§ 10, 15, 18, 22-25, 29-30, 37-42, 73). Schema 20 is the first schema with:

1. `!sec.raw_ptr<T>`: an unchecked address with its pointee interpretation only; no ownership, non-null, bounds, provenance, lifetime or alignment facts. A module below schema 20 that names it anywhere is rejected. Native lowering makes it an opaque `!llvm.ptr`.
2. `sec.string.data_ptr` (`!sec.string` → `!sec.raw_ptr<ui8>`): `string.Ptr`, the descriptor's data field. The address of an empty string is never readable.
3. `sec.raw_ptr.to_uint` (`!sec.raw_ptr<T>` → the target-sized `uint`, or its resolved carrier): `uint(ptr)`, `ptrtoint` at the plan's index width; never truncated.
4. `sec.asm` with `text`, `inputs`, `outputs` and `clobbers` string arrays: one structured inline-assembly operation. It has unknown side effects (observable). The verifier resolves every register against the module target (amd64 general-purpose registers and the baseline scalar `xmm0`..`xmm15` class; `rsp` never) and refuses duplicates. A general-register operand must be a fixed-width integer or `!sec.raw_ptr` of exactly the register's width. A scalar XMM operand must be `f32` or `f64`; its scalar representation is independent of the 128-bit register container (inline_assembly.md §§ 22, 24). Other float representations, integer/pointer XMM operands, floating-point general-register operands and unqualified extended XMM registers are rejected. Target-sized `!sec.int`/`!sec.uint` (§ 25) and unresolved `!sec.float` are not fixed machine operands. Clobbers may name known general or baseline XMM registers, `memory` or `flags`. Lowering produces one `has_side_effects` AT&T `llvm.inline_asm` whose constraints come only from these lists; no default clobber is added. Optional attributes carry the contracts of inline_assembly.md § 158: `input_aliases` and `output_aliases` (one name, possibly empty, for each), `immediates` (name to integer), `symbols` (name to symbol reference), `memory` (`read`, `write` or `readwrite`, each with an address and a size after the inputs), `trusted_claims`, `stack` and `noreturn`. An input may have the class `reg`, `mem` or `addr` and an output the class `reg`. An alias is declared once; `noreturn` has no results, and its block neither returns nor branches. Lowering replaces `{alias}` by the operand of the target, ties a fixed output to the input in the same register when the compiler chooses another input register, and turns memory ranges into the memory clobber.
5. `sec.raw_ptr.cmp` (`eq`/`ne` only) on two raw pointers of one type → `i1`: pointer identity (§ 16), lowered to pointer `icmp`.
6. `sec.raw_ptr.read` / `sec.raw_ptr.write` on a `!sec.raw_ptr<T>` with a plain-data pointee (bool, byte, fixed-width or target-sized integers, float, raw pointer, named types over them, and structs and fixed arrays made only of plain data): one load or store of exactly the pointee's placed physical type (§§ 11-12; for an aggregate the placement sec-lower-tagged-values selects) with ABI alignment and no non-null, dereferenceable, alias or invariant facts. bool moves as one byte (zero-extended on write, truncated on read). Read is `MemRead`, write `MemWrite`. Because scalar resolution rewrites a stored aggregate's field types but not the pointee inside `!sec.raw_ptr`, the verifier matches aggregates structurally (same identity and length, each part carrying the pointee part).
7. `sec.raw_ptr.offset` (count: target-sized `int`) scales by the pointee size through a non-`inbounds` GEP over the pointee; `sec.raw_ptr.add_bytes` is defined only on `!sec.raw_ptr<ui8>` and is a byte GEP; `sec.raw_ptr.difference` (same pointee type) is the address distance divided by the pointee's target size, as `int` (§ 14). None of them asserts the result stays inside an allocation (§ 15).
8. `sec.raw_ptr.from_uint` (target-sized `uint` → `!sec.raw_ptr<T>`): `RawPtr[T](uint)`, `inttoptr` at the plan's index width (§ 9).
9. `sec.raw_ptr.null` → `!sec.raw_ptr<T>`: the unsafe `null` sentinel, lowered to the zero pointer; `is null` / `is not null` are `sec.raw_ptr.cmp eq/ne` against it (§ 7(9a)).
10. `sec.storage.address` (`!sec.storage<T>` of a plain-data local, or after trivial-core lowering its rank-0 memref → `!sec.raw_ptr<T>`, or for a fixed array also `!sec.raw_ptr` of its first element): `.Ptr` of a local binding (§ 17(7)-(9)). A memref slot's address leaves through `ptrtoint`/`inttoptr`, so LLVM treats the slot as escaped and every raw write stays visible to later reads of the binding; a RawPtr slot (sec-lower-strings) and a struct/array slot (sec-lower-tagged-values) are their `llvm.alloca` directly. Sema likewise never treats such a binding as a stable constant.
11. `sec.raw_ptr.field {field = ordinal}` (`!sec.raw_ptr<struct>` → `!sec.raw_ptr` of that field's type) and `sec.raw_ptr.element` (`!sec.raw_ptr<array>`, target-sized `int`/`uint` index → `!sec.raw_ptr` of the element): `.Ptr` of a field or element Place, chained from the root's `sec.storage.address`. They lower to non-`inbounds` GEPs over the placed physical type, at the field's placed position. Neither checks anything; the Semantic IR keeps the source index's ordinary bounds check before the element address is formed.
12. `sec.raw_ptr.from_place` (amendment 2026-12-22; a `!sec.place` dereferenced from a safe reference → `!sec.raw_ptr` of its type, or for a fixed array also of its first element): `.Ptr` through a safe reference (§ 17(7)). Since 2026-12-29 the Place may also be an element of a dynamic array or slice (`sec.dynamic_array.element_place`, `sec.slice.element_place`). It keeps no borrow authority. The address of local storage stays `sec.storage.address`.
13. `sec.ref.from_raw` (amendment 2026-12-22; `!sec.raw_ptr<T>` → `!sec.ref<T>` or `!sec.ref_mut<T>`): `RawPtr[T].AsRef` and `AsRefMut` (§ 18A). It carries the ordinary reference metadata with `validity_policy = "proven"`, `validity_proof = "unsafe-caller-contract"` and `provenance = "raw-pointer"`. The proof names the unsafe caller's assertion and must never be read as a compiler proof, so no other proof text is accepted. Semantic IR spells the operation `ref.from-raw` and also requires the unsafe authorization. Lowering gives the same bare address and adds no null, alignment or liveness check.

Every CLI route emits schema 20 since 2026-12-22 (P24-59), so each module carries `sec.layouts`; a test may still select an older schema explicitly.

## § 14. Owning dynamic arrays in native lowering

Implemented 2026-12-22 (layout.md § 21(7); package 18 §§ 20-37, 49-54, 63-73, 85-97; compiler_known_members.md §§ 59-61, 73).

1. `--sec-lower-dynamic-arrays` runs after `--sec-check-lowering-support` and `--sec-lower-destruction` (§ 15). It replaces `!sec.dynamic_array<T>` in slots, signatures, calls, branches and aggregate payloads with the descriptor `{data, len, capacity, allocator}`, and the package 18 operations with address arithmetic over the strides and field offsets of `sec.layouts`.
2. Three operations are internal to that lowering: `sec.lowered.typed_address` (a computed address with its semantic pointee), `sec.lowered.int_carrier` (a source integer as its signless carrier) and `sec.lowered.grow_dynamic_array` (growth status 0 success, 1 OutOfMemory, 2 InvalidSize). Only this pass creates them and `--sec-lower-strings` discharges them. The emitter never writes them, and the support gate refuses them as input.
3. The backing belongs to the Arena of the allocation context, so ending or reclaiming a domain and destroying an array whose elements need no destruction emit no code. Elements with their own destruction plan are handled by § 15.
4. `sec.string.materialize` accepts a `builtin-formatted` segment that is a `!sec.place` of an owning char or rune array. It only reads through the Place: the array is neither moved nor copied. The text is measured first and encoded directly into the single allocation.

## § 15. Destruction plans in native lowering

Implemented 2026-12-22 (destruction.md §§ 6-13, 16-17; package 17 §§ 19-27, 38-44; package 18 §§ 28-31).

1. `--sec-lower-destruction` runs directly after `--sec-check-lowering-support`. It expands `sec.own.destroy_value`, `sec.own.destroy_place`, `sec.own.discard`, `sec.own.replace_place` and `sec.dynamic_array.clear` whose plan in `sec.destruction_plans` reaches an owned Arena through a struct, a fixed array, the active variant of a union or Result, or an owning dynamic array. Each plan becomes one module-private function `__sec_destroy_<n>(value)`: fields in reverse declaration order, elements in reverse index order, only the active payload. The leaves are `sec.own.destroy_value` of the Arena itself, which `--sec-lower-strings` lowers to its Release.
2. A plan with a custom `free` or another resource is refused at the gate.
3. `--sec-lower-cleanups` keeps one `i1` flag per moved path below a tracked owner (`field#i`, `payload#k`), beside the owner's registration flag. The cleanup destroys the parts whose flag is clear. The same flags decide `if_owned` destruction, discard and replacement and the `unless_active` registrations. A `per_execution` registration is still refused.
4. A payload Place of a stored tagged value addresses a copy of the active payload. It may be read, moved out of or destroyed; a write or borrow through it is refused at the gate.

## § 16. Atomic objects and fences

Implemented 2027-01-01 (atomics.md §§ 7-26, 37A, 40, 47; semantic_ir.md §§ 123-123B; layout.md § 47.6). Schema 20 is the first schema with:

1. `!sec.atomic<T>`: the storage of one `Atomic[T]` object, where `T` is a bool, an integer, an integer-backed enum, a raw pointer or a named type over one. A module below schema 20 that names it anywhere is rejected.
2. `sec.atomic.new` (`T` → `!sec.atomic<T>`): `Atomic(value)`.
3. `sec.atomic.load`, `sec.atomic.store`, `sec.atomic.rmw` and `sec.atomic.compare_exchange` on an object operand, which is a `!sec.place`, `!sec.ref` or `!sec.ref_mut` of `!sec.atomic<T>`. `order` is the source order; a compare-exchange has `success_order` and `failure_order`. `access` of a read-modify-write is `Swap`, `FetchAdd`, `FetchSub`, `FetchAnd`, `FetchOr` or `FetchXor`; a fetch operation needs an integer element. The verifier enforces the order matrix of atomics.md § 24(1), the failure orders of § 20 and the element type of every value. A compare-exchange yields the union with `Exchanged` and `NotExchanged(T)`.
4. `sec.atomic.fence` with `order` `Acquire`, `Release`, `AcqRel` or `SeqCst`.

Each operation except `sec.atomic.new` both reads and writes memory as far as other passes know, so none is removed, merged or moved across another, also when its result is unused.

`--sec-lower-atomics` runs before the support gate and before any pass that changes types. It replaces `!sec.atomic<T>` by `T` in storage, fields, elements, references and layout records, makes a static that holds an atomic object writable, and turns each access into one `sec.lowered.atomic` at the object's address. Where `T` already has a layout record the two must have the same size and alignment. The compare-exchange union is built from the flag and the observed value of that one access. `--sec-lower-strings` turns `sec.lowered.atomic` into LLVM `load atomic`, `store atomic`, `atomicrmw` and `cmpxchg` and the fence into `fence`, with the source order unchanged, natural alignment and `i8` for a bool. `sec.lowered.atomic` is internal to those two passes: the emitter never writes it.
