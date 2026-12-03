# Configuration Diagnostics — C Namespace Integration and MD-044 Unblock

- **Status:** Implementation handoff for an owner-approved normative correction
- **Created:** 2026-12-03
- **Last updated:** 2026-12-03
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Verified repository baseline:** `d9e9518e613f4eeec9d8899122f8cbaec01b8270`
- **Canonical rulebook:** `rules/tooling/diagnostics.md`
- **Normative predecessor:** `configuration-diagnostics-namespace-correction-2026-12-03.md`, §§ 1–7
- **Dependent correction:** `MD-044-stack-budget-project-contracts-correction-2026-12-03.md`, §§ 2, 4, 6–8
- **Governance:** `errors.diagnostics`, `tooling.project-targets-and-configuration`, `sema.stack-analysis`

## § 1 Verified integration blocker

**§ 1(1)** The owner has approved the `C` namespace for configuration diagnostics. This is a normative extension, not an unresolved language-design question. At the verified repository baseline it has not yet been integrated into `rules/tooling/diagnostics.md` § 5(3).

**§ 1(2)** `internal/diagnostics/definition_model.go` defines the closed namespace constants `NamespaceLexical`, `NamespaceParser`, `NamespaceSemantic`, `NamespaceAdvisory`, `NamespaceBuild` and `NamespaceFormatter` (lines 11–16 at the baseline). Its namespace-validation switch (lines 80–86) rejects any other namespace. Therefore adding a `Cxxxx` diagnostic definition alone is insufficient.

**§ 1(3)** Integrate the normative extension and the registry support before or in the same change as the MD-044 configuration-diagnostic producer. This handoff is self-contained for that integration; it does not reopen MD-044 or require MD-045 to be decided.

## § 2 Required normative edits

**§ 2(1)** Add the following entry to the namespace inventory in `diagnostics.md` § 5(3), without renumbering existing paragraphs:

```text
C
    configuration syntax, schema, value and compatibility validation
```

**§ 2(2)** Replace the `B` description in the same inventory with:

```text
B
    project structure, target and variant resolution, and build rules,
    excluding configuration validation assigned to C
```

**§ 2(3)** Extend § 5 with an amendment referencing the approved namespace correction. `C` uses the ordinary one-uppercase-letter plus four-decimal-digit ID format. Numeric values remain opaque registry allocations. Existing published IDs and symbolic names, including configuration-related `B` diagnostics, remain unchanged. An existing equivalent rule is reused rather than duplicated under `C`. New distinct configuration-validation rules belong to `C`.

**§ 2(4)** Configuration validity and satisfaction of a valid configuration are distinct. Malformed TOML, invalid schema/value/range, conflicting settings and unsupported platform-specific configuration are configuration validation. Failure of a program to satisfy a valid stack budget remains an analysis diagnostic. An internal compiler failure is neither.

**§ 2(5)** Extend § 9(6) to include configuration diagnostics. Use the actual configuration location when available; otherwise use the existing locationless diagnostic model. Invalid configurations that prevent a valid requested operation are mandatory errors under § 4. No valid CompilationPlan may be published from an invalid configuration.

## § 3 Registry implementation

**§ 3(1)** In `internal/diagnostics/definition_model.go`, extend the existing namespace constant block. The following is the proposed Go identifier for the new constant, not a new public Sec API:

```go
NamespaceConfiguration Namespace = "C"
```

**§ 3(2)** Add `NamespaceConfiguration` to the existing namespace-validation switch. Preserve its default rejection of unknown namespaces and its check that the registered namespace agrees with the ID prefix. Preserve the existing default namespace inference from `ID[:1]`.

**§ 3(3)** Audit the actual current checkout for all other closed namespace lists, ID-format validators, catalog export, registry/audit tooling, localization, diagnostic policy validation and LSP/structured transport. Extend closed inventories wherever necessary; do not broaden them to arbitrary letters. The inspected baseline files include `cmd/compiler/diagnostic_catalog.go` and `cmd/yamlstatus/diagnostic_audit.go`; their presence here is an audit instruction, not a claim that both contain a defective hard-coded namespace list.

**§ 3(4)** Use the existing registry, definition model, severity policy and diagnostic transport. No separate configuration-error registry or alternate diagnostic ID type is required. Do not emit unregistered primary diagnostics or use a temporary fabricated numeric ID in production code.

## § 4 Unblock MD-044 diagnostic allocation

**§ 4(1)** Consult the current central registry, including retired identities, before allocating IDs. Reuse an existing equivalent published identity when one exists. Otherwise allocate an unused `Cxxxx` and a stable symbolic name for each materially distinct rule needed by the producer. The prior correction deliberately did not assign individual numbers; this is ordinary registry allocation, not an additional owner decision.

**§ 4(2)** The following are the required MD-044 validation categories. Suggested symbolic names are implementation guidance only; reconcile them with existing registry conventions and equivalent identities before registration. No numeric ID is reserved by this table.

| Validation rule | Suggested symbolic name | Required behavior |
| --- | --- | --- |
| Unknown stack configuration field | `configuration.stack.unknown-key` | Reject the invalid key. Reuse a general unknown-key diagnostic if equivalent. |
| Invalid byte-count type or range | `configuration.stack.invalid-byte-count` | Reject negative, non-integer or out-of-domain values. Accept zero. |
| Invalid measurement level | `configuration.stack.invalid-measurement` | Reject values other than `machine` or `semantic`. |
| Explicit Variant budget for an absent physical domain | `configuration.stack.unsupported-domain` | Reject according to MD-044's scope applicability rules. Do not reject an inactive portable selector solely for being absent. |
| Configured physical budget contradicts a verified platform limit | `configuration.stack.platform-limit` | Apply the MD-044 distinction between invalid configuration and independent effective limits; do not treat every larger project ceiling as invalid if the owning rule instead combines limits by minimum. |

**§ 4(3)** Malformed TOML, duplicate keys and other general manifest failures should reuse their existing equivalent registered rules. Register new `C` identities only where an equivalent rule is absent. Validate against the actual accepted MD-044 schema rather than deriving new configuration restrictions from a diagnostic name.

**§ 4(4)** Keep the existing registered stack-analysis diagnostics unchanged:

| ID | Meaning |
| --- | --- |
| `S1121` | Exact verified requirement exceeds a valid budget. |
| `S1122` | Required finite compliance proof is unavailable, including an insufficiently tight upper bound. |
| `S1123` | Proven unbounded demand cannot satisfy a finite budget. |

The existing consumer in `internal/sema/stack_budget_diagnostics.go` already distinguishes these outcomes. Do not replace them with `C` diagnostics.

## § 5 Required verification

**§ 5(1)** Add tests covering the following behavior through the actual registry and configuration producer, rather than only testing string prefixes:

1. A registered `C` definition is accepted with explicit and inferred namespace.
2. A malformed ID, unrecognized namespace, and ID/namespace mismatch are rejected.
3. Duplicate and retired ID allocation is rejected by the existing registry rules.
4. Existing published `B` definitions remain valid and retain their symbolic names.
5. A mandatory configuration error cannot be disabled or demoted.
6. Catalog export, localization and structured diagnostic consumers preserve `C` identity.
7. Invalid stack configuration is rejected with a registered configuration diagnostic and actual TOML provenance when available.
8. Valid configuration with exact stack excess, unknown proof or proven unbounded demand retains `S1121`, `S1122` or `S1123` respectively.
9. Inactive portable selectors do not cause false configuration errors.
10. Invalid configuration cannot publish a valid CompilationPlan or successful build artifact.

**§ 5(2)** Run focused diagnostics and affected manifest/compiler/LSP tests, the repository's diagnostic registry audit, and the normal full verification suite as applicable. Record actual commands and results. The case list above is not a claim of test execution.

## § 6 Governance and completion

**§ 6(1)** Record the normative amendment and source references in `governance/errors_diagnostics.yaml` under `errors.diagnostics`. Record configuration-producer implementation in `governance/tooling_projects.yaml` under `tooling.project-targets-and-configuration` and budget activation in `governance/analysis.yaml` under `sema.stack-analysis`. Preserve unrelated implemented evidence and outstanding work.

**§ 6(2)** The namespace is implemented only after registry support, actual diagnostic registration and relevant consumers are verified. MD-044's design resolution does not by itself establish complete stack-analysis implementation. Keep MD-045 independent.

**§ 6(3)** Report the allocated numeric IDs, symbolic names, migrated or reused existing identities, changed files and verification evidence. Do not introduce a new missing-decision entry solely for allocating IDs through the existing registry process.

**§ 6(4)** This handoff supplies integration instructions only. No repository changes or compiler tests have been performed by its author.
