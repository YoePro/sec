# MD-044 — Project Stack Budget Contracts

- **Status:** Owner-approved design correction; pending repository integration and implementation verification
- **Created / last updated:** 2026-12-03
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Repository baseline:** `d9e9518e613f4eeec9d8899122f8cbaec01b8270`
- **Decision:** MD-044 (`stack-budget-project-contracts`)
- **Canonical owners:** `rules/projects/projects.md` §§ 19, 22–23, 25; `rules/analysis/stack_analysis.md` §§ 5, 15–16, 59–62, 65, 76, 89; `rules/platform/target_profiles.md` § 16
- **Related rulebooks:** `rules/platform/platform_model.md` § 18; `rules/tooling/diagnostics.md` §§ 4–9; `rules/compiler/incremental_compilation.md`
- **Governance:** `tooling.project-targets-and-configuration`, `sema.stack-analysis`, `errors.diagnostics`
- **Dependency:** `configuration-diagnostics-namespace-correction-2026-12-03.md` (C diagnostic namespace)

## § 1 Purpose and boundary

**§ 1(1)** A project may require a verified finite stack bound for a physical stack domain. A budget limits demand; it does not reserve memory, allocate a stack, select a scheduler, or change the execution model.

**§ 1(2)** The selected CompilationPlan determines the platform, runtime, physical stack domains, and applicable resource facts. Platform capacity and project policy remain independent. Project budgets may vary by build profile, Variant, Target, and Target-specific Variant without changing the source program.

**§ 1(3)** This correction supplies the missing manifest producer for the existing immutable `StackBudget` model. It neither changes stack-bound inference nor resolves the external/callable contract producers of MD-045. No new source-language declaration, runtime stack allocation API, or CLI budget option is introduced.

## § 2 Manifest syntax

**§ 2(1)** The following tables in `.sec/sec.toml` are permitted, in increasing precedence:

```toml
[analysis.stack]
measurement = "machine"
main = 16384
thread = 8192

[profile.release.stack]
main = 8192

[variant.board-m4.stack]
main = 4096
interrupt = 1024

[target.controller.stack]
main = 3072

[target.controller.variant.board-m4.stack]
main = 2048
```

**§ 2(2)** The only fields in each stack table are `measurement`, `main`, `thread`, `task`, and `interrupt`. All are optional. A domain field is a nonnegative TOML integer representing an exact count of bytes. Zero is a finite zero-byte budget, not an absent budget. Negative values, non-integer values, unit strings, booleans, unknown fields, and values outside the supported portable TOML integer domain are invalid. No rounding, truncation, or unit guessing is permitted.

**§ 2(3)** `measurement` accepts exactly `"machine"` and `"semantic"`. The default for an omitted measurement is `"machine"`. A measurement field alone creates no budget. An omitted domain field creates no declaration at that scope; it is not a request to remove an inherited budget. No `unlimited` sentinel is introduced.

**§ 2(4)** `[profile.<name>.stack]` belongs to the selected build-option profile, not to the target-profile family. The Variant, Target, and Target-specific Variant tables must refer to valid declared project identities under the existing manifest rules. The example uses illustrative identities and does not declare them.

## § 3 Measurement and precedence

**§ 3(1)** Each section has one measurement level applying to every budget declared in that section. Each declared selector produces a pair `(MeasurementLevel, MaximumBytes)` before merging. The default in § 2(3) is local to the section, not inherited from another section.

**§ 3(2)** Merge declarations per selector using the scope order in § 2(1), following `projects.md` § 25. A more specific declaration replaces the entire previous pair for that selector. A section cannot silently reinterpret an inherited byte limit at a different measurement level. Unmentioned selectors retain their earlier pair and provenance.

**§ 3(3)** Example:

```toml
[analysis.stack]
measurement = "semantic"
main = 16384
thread = 8192

[variant.board-m4.stack]
main = 4096
```

On `board-m4`, the effective project main budget is machine 4096 B, while the inherited thread declaration remains semantic 8192 B. Other Variants retain the project defaults unless overridden. This does not imply that either selector has an applicable physical domain.

**§ 3(4)** A semantic contract is validated against verified semantic stack demand. A machine contract is validated against verified final machine stack demand, including ABI/backend frame effects, in accordance with `stack_analysis.md` §§ 5 and 61. Neither level substitutes for the other. An early semantic estimate alone neither satisfies nor conclusively rejects a machine contract.

## § 4 Physical-domain binding

**§ 4(1)** The four manifest keys are selectors of canonical physical stack domains, not functions, logical execution roots, or invented domain identities. The active platform/runtime and CompilationPlan supply the mapping.

| Selector | Applicable physical domain |
| --- | --- |
| `main` | Physical stack used for main execution |
| `thread` | Each separate non-main thread stack |
| `task` | Each physically separate task stack |
| `interrupt` | Each separate interrupt stack |

**§ 4(2)** A selector may bind to multiple physical domains of its class. Validate each independently, rather than adding their maximum stack requirements. Multiple roots using one physical domain must be composed according to the actual nesting and reentry model. A selector does not create a stack where none exists.

**§ 4(3)** Tasks executing on thread stacks contribute to those physical domains; they do not acquire a separate task-stack budget. Interrupts sharing the main or thread stack contribute to that stack, including permitted interrupt nesting. Separate interrupt-stack domains are validated against the `interrupt` selector when present.

**§ 4(4)** A declaration from a platform-independent scope (`analysis`, build profile, or Target) with a selector proven inapplicable to the selected platform is ignored for that CompilationPlan. A declaration explicitly scoped to the selected Variant (including Target-specific Variant) for a selector proven inapplicable is a mandatory configuration error. Validate such selected Variant declarations even if a more specific declaration would otherwise override them. Unselected Variants do not activate domain-binding checks for the current plan; their syntax must still be valid.

**§ 4(5)** Unknown domain availability is not proven absence. The compiler must not silently discard a budget when the physical binding is unknown. A requested build requiring that binding must fail closed with an explanation of the missing domain facts. Missing or invalid configuration/platform selection facts use configuration diagnostics; a resolved budget with unknown required demand uses the existing stack proof diagnostic.

**§ 4(6)** Domain identities must be obtained from the canonical platform/runtime facts and preserved through analysis and lowering. If several applicable contracts bind to one physical domain, all independent contracts must be satisfied; combine same-level bounds using their minimum. Never sum unrelated stack budgets or compare a semantic budget with a machine requirement.

## § 5 Platform constraints and hosted systems

**§ 5(1)** Platform and target-profile resource facts may independently impose finite physical stack capacities or stricter policies. Physical capacity is expressed as usable bytes for the canonical physical domain, accounting for reservations under the platform's model. These facts are not ordinary manifest overrides and cannot be increased by project configuration.

**§ 5(2)** For each physical domain, validate every applicable mandatory platform contract and the effective project contract. Where both supply finite machine limits for the same domain, the effective limit is their minimum. A looser project ceiling is not a request for larger physical capacity and cannot relax that capacity. An actual request to configure an unsupported physical capacity is a separate configuration error under the owning platform rules.

**§ 5(3)** A project semantic budget does not replace a physical machine capacity. Both proof obligations apply independently where both exist. Unknown capacity must not be fabricated from host defaults or treated as infinite physical storage; it creates no finite capacity contract unless another applicable rule requires one.

**§ 5(4)** Hosted systems have no universal project stack budget. The project may opt into budgets at any allowed scope. OS/runtime-provided verified capacities remain authoritative when available. Compiler-host stack settings must not be substituted for target facts. Bare-metal and RTOS systems use their actual platform/runtime resource model; this correction invents no implicit byte limits for any profile.

**§ 5(5)** Without any applicable mandatory finite contract, retain `Unknown` or other stack analysis results according to `stack_analysis.md` § 62. Optional reporting remains available. No stack budget authorizes disabling required safety analysis.

## § 6 Validation and diagnostics

**§ 6(1)** Invalid stack configuration is reported using the configuration diagnostic namespace `Cxxxx` defined by the separate namespace correction. The registry must allocate stable IDs and symbolic names for distinct programmer-visible rules. No numeric C IDs are allocated by this correction. Invalid keys, values, measurements, and inapplicable explicit Variant declarations must be mandatory errors, with the offending TOML span and relevant scope/Variant when available.

**§ 6(2)** A valid configuration that cannot be satisfied by the program is an analysis error, not a configuration error. Reuse the registered stack-budget diagnostics S1121–S1123 and their existing distinctions, including exact excess, unavailable proof, and proven unbounded demand. Do not renumber these diagnostics.

**§ 6(3)** An exact demand or verified upper bound not exceeding the finite budget satisfies the contract. An exact demand above it proves excess. A verified upper bound above it fails to establish compliance but does not prove actual overflow. `Unknown` fails the required proof; `Unbounded` cannot satisfy a finite budget. Preserve the existing `StackBound` classifications and evidence.

**§ 6(4)** Diagnostics must identify the physical domain, measurement level, effective byte limit, applicable scope and proof state, with cause evidence where available. Unknown or invalid upstream facts must not generate misleading secondary stack failures. A machine contract must be checked against final frame facts before a successful build artifact is published.

## § 7 Compiler integration and traceability

**§ 7(1)** Manifest loading validates the typed schema and retains source provenance. Plan construction resolves selected scope declarations, canonical physical-domain identities and independent platform constraints. An invalid configuration cannot activate an invented or partial budget. The validated producer constructs immutable budget objects for the existing stack analysis consumers.

**§ 7(2)** Budget facts and proof reuse must be compatible with the selected CompilationPlan, canonical domain mapping, level, relevant platform/runtime identity and dependency fingerprints. A configuration edit invalidates affected policy and validation results. Reuse of an independent requirement proof is permitted only under its existing compatibility rules; a changed budget requires a fresh comparison.

**§ 7(3)** Required active-budget validation must run even when optional stack reporting is disabled. A check-only operation that lacks final machine facts must not claim machine-budget compliance. No successful build may be published when an applicable mandatory finite proof is missing or invalid.

**§ 7(4)** Amend the existing rulebooks without renumbering existing paragraphs:

| Rulebook | Integration |
| --- | --- |
| `projects.md` §§ 6, 19, 22, 23, 25 | Add typed stack-budget configuration and scope/merge rules; extend the logical manifest model. |
| `stack_analysis.md` §§ 15–16, 59–62 | Reference the manifest producer; specify domain binding and independent constraints. |
| `target_profiles.md` § 16 | Clarify canonical physical capacities and separation from manifest ceilings. |
| `diagnostics.md` §§ 4–9 | Reference the C namespace correction and allocate registry-backed configuration diagnostics. |
| `stack_analysis.md` § 89 | Extend required test coverage with § 8 below. |

**§ 7(5)** Update `governance/tooling_projects.yaml` (`tooling.project-targets-and-configuration`), `governance/analysis.yaml` (`sema.stack-analysis`), and `governance/errors_diagnostics.yaml` (`errors.diagnostics`) to reflect the new normative obligations. Preserve existing implemented facts; mark unverified producer, pipeline and diagnostic work pending. Close MD-044 as a normative design decision after integration; do not imply implementation completion. MD-045 remains independent.

## § 8 Required conformance tests

Each test must exercise the canonical configuration producer or the actual selected-plan validation boundary as appropriate. These are required cases, not claims of executed tests.

| ID | Case | Expected result |
| --- | --- | --- |
| T01 | No stack table in hosted project | No invented finite budget |
| T02 | Project-wide main limit on two Variants | Both inherit the limit |
| T03 | Variant main override | Only selected Variant changes |
| T04 | Build-profile override | Selected profile replaces declared project selector |
| T05 | Target override of Variant | Target value wins |
| T06 | Target-specific Variant override | Most specific value wins |
| T07 | Override only main | Thread pair preserved |
| T08 | No measurement field | Machine |
| T09 | Explicit semantic measurement | Semantic |
| T10 | Semantic project table, unqualified Variant override | New selector machine; inherited selectors semantic |
| T11 | Measurement-only table | No new budget; inherited pairs unchanged |
| T12 | Zero byte budget | Finite zero, not absent |
| T13 | Negative byte count | Mandatory C error |
| T14 | Floating-point byte count | Mandatory C error |
| T15 | Quoted unit string or boolean | Mandatory C error |
| T16 | Out-of-domain TOML integer | Rejected; no truncation |
| T17 | Unknown key | Mandatory C error |
| T18 | Unsupported measurement spelling | Mandatory C error |
| T19 | Duplicate TOML declaration | Configuration rejection |
| T20 | Project interrupt selector, no separate interrupt stack | Inactive selector |
| T21 | Selected Variant interrupt selector, no separate interrupt stack | Mandatory C error |
| T22 | Explicit inapplicable Variant selector shadowed by Target | Mandatory C error |
| T23 | Unselected Variant with platform-specific selector | No domain activation for current plan |
| T24 | Unselected Variant with invalid schema | Configuration rejection |
| T25 | Multiple separate thread domains | Per-domain validation, not sum |
| T26 | Stackless task on worker thread | Count contribution on actual worker stack |
| T27 | Separate task stacks | Validate each applicable task domain |
| T28 | Interrupts on main stack | Include permitted nesting in main demand |
| T29 | Separate interrupt stack | Bind interrupt selector to actual domain |
| T30 | Unknown domain mapping | Fail closed; do not treat as absence |
| T31 | Platform cap 4096 B, project machine limit 8192 B | Effective 4096 B |
| T32 | Platform cap 4096 B, project machine limit 2048 B | Effective 2048 B |
| T33 | Semantic project limit plus machine platform cap | Independent checks |
| T34 | Unknown hosted target capacity | No fabricated host-derived limit |
| T35 | Exact demand equal to budget | Pass |
| T36 | Verified upper bound below budget | Pass |
| T37 | Exact demand above budget | Existing excess diagnostic |
| T38 | Upper bound above budget | Existing unproven diagnostic, not proven overflow |
| T39 | Unknown demand with finite budget | Existing proof-unavailable diagnostic |
| T40 | Unbounded demand with finite budget | Existing unbounded diagnostic |
| T41 | Unknown demand without mandatory finite budget | Retain analysis result |
| T42 | Semantic estimate fits; final machine frame exceeds | Reject machine contract |
| T43 | Conservative semantic bound exceeds machine limit; final machine proof fits | Pass machine contract |
| T44 | Final machine facts missing for mandatory build proof | No successful artifact |
| T45 | Optional reporting disabled with active contract | Mandatory validation still runs |
| T46 | Scope/measurement/budget edit | Recompute affected validation; no stale success |
| T47 | Malformed configuration diagnostic | Registry-backed mandatory C ID and location |
| T48 | Valid budget violated by program | Existing S diagnostic, not C |

## § 9 Design closure and implementation boundary

**§ 9(1)** MD-044 is resolved by the project manifest schema, section-level measurement, scoped precedence, physical-domain binding, and independent platform constraints specified above.

**§ 9(2)** Integration choices derived for completeness: use existing build-profile and Target scopes in addition to the agreed project and Variant scopes; treat measurement and bytes as a locally declared pair; preserve zero as a finite budget; do not add a CLI override or a removal sentinel. These choices do not change the agreed domain or physical-capacity semantics.

**§ 9(3)** This correction does not define a new external platform package file syntax, supply missing physical-domain facts, allocate runtime stack memory, or claim that all machine frame producers exist. Those responsibilities remain with their canonical owners. The normative producer is specified here; implementation and test execution remain to be verified against the repository.
