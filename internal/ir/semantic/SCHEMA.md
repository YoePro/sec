# Semantic IR schema ownership

The `semantic` Go package owns the executable Semantic IR schema. Its single
version authority is `semantic.Version`, declared in [model.go](model.go).
`Module.Version` identifies the schema of a particular module. The canonical
requirements are [Semantic IR §§ 103–107](../../../rules/compiler/semantic_ir.md).
This document describes implementation maintenance, not additional language
semantics.

## Independent version domains

| Domain | Authority | Meaning |
| --- | --- | --- |
| Semantic IR executable schema | `semantic.Version` in `model.go` | Compatibility of typed modules and their invariants |
| Semantic IR rulebook revision | Header of `rules/compiler/semantic_ir.md` | Revision of the normative document |
| Sec MLIR output schema | `emissionSchema` and `dialectSchemaVersion` in `internal/lowering/secmlir/` | Dialect operations admitted at the emission boundary |
| MLIR work package | `rules/mlir/packages/` and the owning governance integration | Implementation scope and predecessor gates |

Neither a document revision nor a completed package automatically changes an
executable schema or selects a newer emission schema. The Semantic IR version
is not the Sec MLIR dialect version. Avoid copying a numeric Semantic IR version
into a new producer or consumer: use `semantic.Version`.

## Acceptance boundaries

The builder stamps `Module.Version` from `Version`. `semantic.Verify` rejects
every other version before inspecting module contents. `secmlir.Emit` and
`EmitWithOptions` verify the module before emission and write
`sec.semantic_ir_version` from the same authority. Selecting a newer dialect
schema cannot authorize an incompatible Semantic IR module.

`semantic.Format` is diagnostic output, not a persisted format or a validating
reader. `Serialize`/`Deserialize` in `serialization.go` provide an internal JSON
transport with its own `SerializationVersion`. They verify the complete module
and reject unsupported transport/module versions and unknown fields. They do
not certify compiler/rulebook/CompilationPlan freshness or constitute a reusable
artifact-cache contract; consumers still own those dependency checks (§ 105).

The decimal static initializer extension (2026-12-13) adds an optional exact
coefficient/scale leaf. Nil leaves are omitted in JSON, so unchanged static
representations keep their transport shape. Existing inputs retain their meaning;
older strict readers reject a present unknown leaf rather than interpreting it
as a different scalar. The current reader verifies coefficient width, leaf type
and fixed-scale constraints. This compatible addition changes neither numeric
version authority nor Sec MLIR schema; decimal static emission stays a named
unsupported boundary until its dialect transport is implemented.

The layout table extension (2026-12-16, P24-31) adds `Module.LayoutPlan`,
`Module.Layouts` and optional `Layout` refs on storage, Place metadata and
layout-sensitive operations (construction, descriptor creation, copy, move).
It is the plan-scoped analysis table of package24 §§ 31-32. One immutable
record per type holds:
- the requirement identity;
- the plan key;
- the resolver layout ID;
- the completeness and proof state (resolved/unresolved);
- size, alignment, stride and struct field offsets, present only when resolved.

All new leaves are omitted when empty, so a module built without a selected
plan keeps its shape. The verifier checks:
- record order;
- one record per type;
- that every record belongs to the module's plan;
- that the proof state is consistent with completeness;
- that each ref names a record of exactly the attached type.

This compatible addition changes neither `Version` nor the Sec MLIR schema.
Schema-20 emission of these refs is P24-37 onward.

The obligation ledger (P24-36, package24 § 42) adds no serialized field. It
is derived from each operation's existing proofs and guards, so serialization
is unchanged. The textual printer shows it as an `obligations { ... }` section
for planned modules.

## Schema-change procedure

For an incompatible change to operation meaning, types, invariants or
serialization semantics (§ 106(2)):

1. Establish the canonical rulebook requirement or correction first. A work
   package report is implementation history, not a separate semantic authority.
2. Increment `Version` in `model.go` in the same change as the incompatible
   producer, verifier and consumer changes. Do not reinterpret modules carrying
   the old number. There is no implicit upgrade or downgrade path.
3. Update the builder, model, verifier, printer and affected lowering consumers
   together. Change a dialect schema only if its own compatibility contract also
   changes; do not couple the two version numbers.
4. Test a newly built module, incompatible/unspecified versions, and the affected
   operations and lowering boundaries. Retain rejection tests for old inputs;
   do not merely regenerate expected output to conceal incompatibility.
5. Synchronize executable-version mentions in the canonical rulebook (including
   § 106(5)), the rulebook status index when its document changes, and the owning
   governance integration. Record focused verification and remaining boundaries.

A compatible implementation extension does not require a bump solely because
another package is completed. Its review must still check existing invariant
and consumer compatibility. This is not permission to retain a number after an
incompatible semantic change.

The governance owner of this policy is `governance.semantic-ir-v2` in
`governance/governance.yaml`. Implementation completion belongs to the existing
semantic or lowering owner; do not duplicate its checklist here.

The complete [package amendment crosswalk and maintenance workflow](../../../governance/semantic-ir-amendments.md)
maps retained package sections to canonical semantic responsibilities and the
live implementation owners. Use it when a package changes this schema; package
implementation inventories and acceptance reports stay outside the canonical
semantic rulebook.

The MD-136 compact default extension (2026-12-15) adds `array.default-each`
with an existing FunctionID callee, fixed element/count facts and an owned
array result. Optional `Function.DefaultFactory` is omitted when false; older
modules retain their meaning and transport shape. The verifier checks the
complete acyclic, allocation-free constructor graph and rejects arbitrary
callbacks/context/foreign execution. This is an additive operation/metadata
extension: old strict readers reject an unknown operation or present unknown
field, rather than treating it as a template copy. Semantic IR Version and
serialization version remain unchanged. The dialect representation is v15
§20A; physical Arena lowering remains a separate boundary.

The P19 allocation-guarantee extension (2026-12-15) retains effective
`Function.NoAlloc` as an optional boolean, omitted when false. It supplements
the existing canonical `MayAllocate` knowledge rather than replacing it or
changing a source function type. Transport verification checks the positive
contract, represented allocation operations, synchronous callees, deferred
regions and custom destruction bodies. Older transport readers reject a
present unknown field. Existing modules without the field retain their meaning;
this additive guarantee transport does not change numeric schema authorities.
Schema-15 emission records `sec.no_alloc = true` with the allocation summary,
verified by `--sec-verify-allocation-contexts` (dialect v15 §36A).

The P19 owning-array integration (2026-12-16) reuses the existing optional
`Operation.AllocationContext` on dynamic-array allocation and growth. Its
selected SSA value is a semantic operand, checked for origin and dominance.
Existing P18 modules without capabilities retain their meaning. A function
with P19 context capabilities cannot omit its array allocation selection.
Explicit Arena authority gives a distinct array domain a parent lifetime
which survives moves, CFG joins and Clear, and ends with the existing P18
array destruction contract, including P17 automatic cleanup.
No new transport fields, schema number, descriptor or allocator ABI is added;
schema-15 array operations spell the capability as a final operand (§36B).

The P22 contract-origin extension (2026-12-17) adds optional `ContractFact.Origin`
with the owning nominal TypeID, declaration-local ordinal and clause location.
The existing `ContractFact.DeclarationIndex` keeps its effective-sequence meaning;
public failure payloads use the separate origin's local ordinal. Producers retain
complete ancestry bundles; verification checks inherited prefix content/owners
and local ordinals independently of Sema. Unannotated legacy facts keep their
meaning. Locations are structural metadata, not source authentication. Older
strict readers reject the unknown present leaf. This additive metadata extension
does not change Semantic IR or serialization versions, nor claim Sec MLIR schema
18 transport (owned by the existing P22 emitter/schema tasks).

The P22 contract-operation extension (2026-12-17, P22-16/17) adds
`contract.check` and `named.construct-validated`, with optional
`Operation.ContractCheck` and `Operation.ContractSequence`. Both fields are
omitted when absent.

- **`contract.check`** consumes the carrier value and the bool result of the
  predicate's ordinary expansion. It names the target, the effective
  ordinal into the target's `ContractFacts`, the `ContractKind`, the
  declaring type, the public `DeclarationIndex` and the proof class.
- **`named.construct-validated`** lists every effective contract in order,
  as a runtime check or a Sema proof.
- **Verifier rule.** A `named.convert` of a runtime value into a
  constrained named type is now rejected. Constants, signed constant
  literals, prevalidated defaults and fixed-scale decimal types (MD-049,
  whose checks stay with the decimal predicate plan) are still accepted.
  This narrows what the builder may produce, so it is stricter than an
  additive extension.
- **Version.** Following package22.md § 23 and earlier verifier
  tightenings, the Semantic IR `Version` and serialization version stay
  unchanged. Old strict readers reject the unknown operations and fields.
  Schema 18 (`sec.contract.check`) is not installed: the emitter lowers the
  check to its expansion result through a block argument, and the
  construction to `sec.named.convert`.
