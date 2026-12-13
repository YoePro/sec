# MD-152 — Strict bounded-memory policy selection

- **Status:** Owner-approved decision; pending normative integration and implementation verification.
- **Decision date:** 2026-12-13
- **Revision:** 1
- **Language scope:** Sec 0.1.x; P19 allocation and Arena demand validation.
- **Repository baseline:** `db13db180198cf3cc3839997e0abb732b6489631` (`main`, 2026-12-11).
- **Related decisions:** MD-034, MD-139, MD-140, MD-151 and MD-153.
- **Governance owners:** `lowering.sec-mlir-package19`, `platform.target-profiles`; synchronize other existing affected owners as applicable.

This correction records the owner's decisions in the Tilläggsbeslut #9 discussion on 2026-12-13. It does not claim that any compiler feature is implemented. Integrate the normative text into the owning rulebooks before removing MD-152 from `missing-decisions.yaml`.

## 1. Decision record

| Decision | Disposition | Approved outcome |
| --- | --- | --- |
| MD-152-D1 | C | Explicit, independent bounded-memory policy; `permissive` or `strict`. |
| MD-152-D2 | B | Growth is allowed within statically proven, guaranteed available capacity, including overhead. |
| MD-152-D3 | Withdrawn | Epoch counter semantics are already decided by MD-140. No new epoch decision. |
| MD-152-D4 | Approved | Diagnostic policy defined in § 5 below. |
| MD-152-D5 | B | Provider origin does not determine eligibility; proven capacity and existing platform restrictions do. Implicit allocation contexts are not categorically forbidden. |

## 2. Policy selection and plan resolution

**2(1)** Bounded-memory policy is independent of the target-profile family, allocation mode and provider identity. Neither `baremetal` nor `embedded-arena` implies strict bounded-memory policy. Selecting a provider does not establish a capacity guarantee. Build profiles must not change this policy.

**2(2)** Add the optional key `bounded_memory` to the existing Target–Variant allocation tables defined by `rules/projects/projects.md` § 19(12)–(14). Its accepted values are exactly `permissive` and `strict`.

```toml
[variant.board-m4.allocation]
mode = "embedded-arena"
provider = "board-primary-arena"
bounded_memory = "strict"
```

The example assumes that `board-primary-arena` is a valid, verified provider for the selected target; this correction does not create that provider.

**2(3)** The default is `permissive` unless the target/platform explicitly requires `strict`. The existing configuration scope order (reusable Variant, Target, Target-specific Variant), property mutability classes and mandatory target/platform constraints apply. A project may not override a mandatory strict policy with a permissive one. No new CLI option is introduced by this correction.

**2(4)** Resolve the policy during target-profile resolution, before freezing `CompilationPlan`. Retain the resolved value and its provenance in the canonical profile/plan facts and include it in the applicable plan compatibility/fingerprint inputs. Sema, Semantic IR, lowering, compiler diagnostics and LSP must consume the same resolved policy. They must not infer it from target names, provider names or optimization levels.

**2(5)** The allocation activation, provider availability, context selection and `noalloc` rules of MD-034/MD-139/MD-151 remain unchanged. `strict` cannot enable a disabled capability or introduce a provider or fallback heap. `permissive` cannot waive a mandatory platform constraint or ordinary language safety rules.

## 3. Strict bounded-memory guarantee

**3(1)** For the allocation domains and demand covered by the active plan, `strict` requires a statically established finite upper bound on relevant allocation demand and proof of sufficient guaranteed backing capacity. A bound on requested payload bytes alone is insufficient if alignment, provider overhead, Arena metadata or growth overhead also consume the relevant capacity.

**3(2)** Use the existing Arena demand classifications (`Exact`, `Bounded`, `Unknown`, `Unbounded`) and the existing per-domain/per-epoch analysis in `arena.md` §§ 81–90. Known demand does not establish known available capacity, and known capacity does not establish bounded demand. Both obligations must be discharged before executable emission under `strict`. Unknown capacity evidence, unknown/unbounded demand or an upper bound that cannot be shown to fit available capacity fails the strict proof requirement. The diagnostic must distinguish an unproven guarantee from a proven capacity violation.

**3(3)** Arena growth is permitted under `strict` when the maximum demand, including growth overhead, alignment and metadata, can be proven to fit guaranteed available backing capacity. Growth must preserve all existing ArenaDomain, nonrelocation, epoch, failure and ownership requirements. No unrestricted growth or assumption of future provider success may substitute for a capacity proof.

**3(4)** For example, an Arena may start with 4 KiB and grow within a guaranteed 64 KiB pool if the compiler can prove that its maximum demand including relevant overhead is 48 KiB. This example does not introduce a new provider, reservation API or manifest capacity key.

**3(5)** Capacity proofs must respect the actual capacity domain. Independently bounded Arenas or contexts do not establish sufficient capacity in a shared backing pool unless their combined relevant demand fits that pool. Existing analysis limitations remain limitations: unavailable proof is not a successful strict verification. This correction does not require a general theorem prover or introduce whole-program stack, OS-memory or execution-time guarantees beyond the allocation-demand scope of the owning rules.

**3(6)** Existing runtime failure contracts remain unchanged. A capacity proof is not permission to change public `Result` types or eliminate unrelated failures. Existing proof-based optimization rules govern whether an individual check or failure path may be eliminated.

## 4. Providers, ambient context and epoch metadata

**4(1)** Provider origin is not an independent prohibition under `strict`. An OS-backed provider may be used if the selected target/platform permits it and its verified contract and backing facts establish the required capacity guarantee. A non-OS provider is not automatically sufficient. The MD-151 `sec.system-heap.v1` malloc/free provider's ordinary dynamic, unknown capacity cannot by itself discharge a positive guaranteed-capacity obligation.

**4(2)** An implicit/compiler-managed ambient allocation context is permitted when it has provable compatible backing and sufficient guaranteed capacity. All existing active-context, lifetime, provider, capability and interrupt restrictions continue to apply. No implicit fallback is authorized.

**4(3)** Epoch representation, checked exhaustion, metadata elimination and Reset semantics remain owned by MD-140 and the applicable Arena/reference rules. MD-153 retains its separate authority. `strict` does not independently forbid runtime epoch metadata or authorize its elimination. Metadata that consumes the relevant capacity is included in the capacity proof. Any independently applicable target representation restriction remains in force.

## 5. Diagnostics

**5(1)** Apply the following approved matrix, subject to the existing diagnostics for individually impossible allocations and other independent program errors:

| Demand result | `strict` | `permissive` |
| --- | --- | --- |
| Proven sufficient capacity | Accept | Accept |
| Unknown demand | Error | Information |
| Unbounded demand | Error | Warning when capacity is limited |
| Proven capacity exceedance | Error | Warning |
| Individually statically impossible allocation | Existing rules | Existing rules |

**5(2)** Under `strict`, inability to prove the required capacity guarantee is an error, even if demand has a finite bound. Do not describe a missing capacity fact or conservative upper bound as a proven runtime failure. Under `permissive`, the absence of a complete capacity proof alone does not reject the program; ordinary runtime/provider failure remains represented. The approved matrix imposes no new mandatory warning for unbounded demand in the absence of a declared limited capacity.

**5(3)** Information diagnostics for unknown demand are intended for in-depth analysis rather than routine compilation output. Existing diagnostic and analysis-level rules govern presentation. Warnings must not be used to replace independent errors. Do not introduce diagnostic identifiers in this correction; register implementation diagnostics through the existing diagnostic governance process.

**5(4)** Report applicable domain/context, allocation sites, demand classification, known bound, available capacity, alignment/metadata overhead, cause of missing proof and active plan/policy provenance, where the corresponding facts are available. Keep configuration errors distinct from errors against a valid frozen plan.

**5(5)** Preserve `arena.md` § 89 and P19 § 83 for an individually statically impossible allocation. In particular, preserve the existing distinction between an impossible `try` success continuation and explicit direct handling of an intentionally failing allocation `Result`. Do not replace these existing rules with a blanket permissive warning. Under `strict`, any independently applicable capacity-proof obligation remains in force.

## 6. Normative integration map

Integrate without renumbering existing paragraphs or breaking code references. Use amendments or newly numbered subparagraphs consistent with each owning book.

| Rulebook | Existing location | Required correction |
| --- | --- | --- |
| `rules/projects/projects.md` | § 19(12)–(14) | Add `bounded_memory`, allowed values, default and existing scope/override behavior. |
| `rules/platform/target_profiles.md` | §§ 21–29, 41 | Resolve and freeze the independent policy, provenance, defaults and constraints; separate capacity proof from provider eligibility. |
| `rules/memory/allocation.md` | §§ 22, 28A | Require proof when selected; retain allocation activation, provider selection and failure semantics. |
| `rules/memory/arena.md` | §§ 81–90, 113–116 (especially § 87(4)–(5), § 114(3), § 115(1)) | Define strict demand/capacity obligations, bounded growth, diagnostics and non-prohibitions; distinguish strict policy from independent platform restrictions. Preserve MD-140/MD-153. |
| `rules/mlir/packages/sec-mlir-dialect_package19.md` | §§ 82–83, 131–135, 155 | Consume the resolved policy and proof facts; remove ambiguous family-based strictness and categorical restrictions as implied consequences of strict; update verifier and conformance rows. |

In particular, the optional restrictions in Arena § 115(1) and P19 §§ 131 and 134 must not be interpreted as a mandatory bundle activated by `strict`. The actual strict guarantees are those in §§ 2–5 of this correction. Independently imposed platform constraints are not removed.

## 7. Implementation and verification requirements

Synchronize the existing governance items for P19-13, P19-26, P19-27 and P19-37. Do not mark an item implemented merely because the missing normative decision is resolved.

Required verification cases include:

- Hosted, RTOS and BareMetal plan resolution without inferring strict from family or allocation mode.
- Default permissive, explicit strict, legal scope override and rejection of an override that weakens mandatory target strictness.
- Unknown manifest policy value and canonical plan identity/compatibility changes when resolved policy changes.
- Strict acceptance for fixed sufficient backing and for growth within proven guaranteed backing, including overhead.
- Strict rejection for unknown/unbounded demand, missing capacity proof and insufficient proven capacity.
- Shared backing capacity not double-counted as independent guarantees.
- OS-backed provider with sufficient verified guarantee not rejected solely because it is OS-backed; ordinary MD-151 malloc/free capacity not treated as guaranteed.
- Ambient context with sufficient proven backing accepted; missing/incompatible backing rejected under the applicable existing rules.
- Required epoch metadata retained unless its elimination is already justified by existing rules; its relevant storage included in demand.
- Permissive diagnostic matrix, including analysis-level information and unchanged individual impossible-allocation behavior.
- No regression to `noalloc`, ownership, provider failure, Arena reset or target/context restrictions.
- Sema/IR/lowering/LSP agreement on the resolved policy and strict validation outcome.

The verifier consumes canonical demand, capacity and policy facts; it must not invent proofs at lowering time. Preserve existing analysis boundaries for indirect calls, recursion, separate compilation and concurrency. Where the required proof cannot be established, strict verification fails rather than silently accepting the gap.

## 8. Closure criteria

1. Integrate the approved decisions in the owning rulebooks and remove contradictory provisional wording.
2. Synchronize existing governance entries to reflect the actual verified implementation state and remaining work.
3. Archive this correction according to the existing correction workflow.
4. Remove MD-152 from `missing-decisions.yaml` only after normative integration and governance synchronization, as required by that register's purpose. Do not renumber other entries or change `last_id` merely because this entry is removed.

No new epoch decision, provider catalog entry, capacity manifest key, source allocation API, CLI option or implementation-status claim is made by this correction.
