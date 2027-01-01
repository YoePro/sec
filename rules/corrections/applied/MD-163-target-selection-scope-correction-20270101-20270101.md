# MD-163 — File, declaration and declaration-group target selection

- **Document:** Owner decision and rulebook correction
- **Date:** 2027-01-01
- **Revision:** 1.0
- **Target version:** 0.1.1
- **Decision status:** Decided
- **Implementation status:** To be synchronized and implemented
- **Repository baseline:** `YoePro/sec`, main at `71ce559eafb8437c4d08af4fecbf8485b4ef106e`
- **Primary normative owner:** `rules/foundations/attributes.md`
- **Primary governance owner:** `governance/attributes.yaml`, `frontend.attributes-v2`

## § 1 Resolution

**§ 1(1)** MD-163 resolves the contradiction between the language owner's decision of 2026-12-10 and the existing rulebook. The spelling of the selector determines its attachment scope, not its position in the file.

| Form | Scope |
|---|---|
| `#target(...)` | Complete source file |
| `@target(...)` followed by a declaration or top-level statement | That statement only |
| `@target(...) { ... }` | All declarations in the selected declaration group |

**§ 1(2)** The following decisions supersede inconsistent text in the current rulebooks. The existing target model, plan-time selection rules and diagnostic ownership remain unchanged except as explicitly amended here. No textual preprocessor or runtime target-selection mechanism is introduced.

## § 2 D01 — File-level versus statement-level selection

**§ 2(1)** `#target` is the canonical file-level directive. It is not a compatibility spelling of `@target`, and is not deprecated. It must precede the module declaration, if present, imports and all other source statements. Existing permitted leading comments, whitespace and byte-order marker handling remain applicable. The directive is file-level only; it cannot attach to a declaration or appear inside a declaration group or function.

```sec
#target(os: "linux", arch: "amd64")

module platform.linux.amd64
```

**§ 2(2)** `@target` never selects a whole file. It attaches to the next permitted top-level statement or, under § 4, a declaration group. This applies equally on the first source-bearing line of a file and at any later legal attachment position.

**§ 2(3)** The existing restrictions on attachment remain in force. In particular, `@target` must not attach to a module declaration. A leading `@target` immediately preceding a module declaration is therefore not a valid new-language file-selection form; migration of unambiguous old source is governed by § 5.

**§ 2(4)** A file-level selection and an attached selection compose using the existing logical conjunction and conflict rules. They do not override each other. A selected declaration cannot make an excluded file active.

## § 3 D02 — Shared selectors and deprecated architecture wildcard

**§ 3(1)** Both `#target` and `@target` use the same selector grammar, names, argument/value validation, target normalization and matching rules. The initial selector names are:

- `os`
- `arch`
- `cpu`
- `device`
- `board`

At least one selector argument is required. Omitted selectors impose no restriction. All supplied effective selectors combine by logical AND. Existing duplicate-name, unknown-name, unknown-value, incompatible-value and plan-time argument validation applies equally to both forms.

```sec
#target(os: "linux")
```

```sec
@target(arch: "arm64", cpu: "cortex-a72")
fn Initialize() void {
}
```

**§ 3(2)** `arch: "any"` remains accepted in both forms but is **deprecated**. Its semantic meaning is an unrestricted architecture selector, equivalent to omission of the architecture restriction. It is not a concrete architecture identity, and must not create a target mismatch or conflict with a concrete architecture restriction on an enclosing or enclosed selection. Report its use through the existing deprecation policy; it is not a mandatory language error merely because it is deprecated.

```sec
#target(os: "linux", arch: "any")
```

The recommended canonical spelling is:

```sec
#target(os: "linux")
```

**§ 3(3)** The deprecated spelling is not extended to other selector names. No removal version is set by this decision. An explicit safe correction may omit `arch: "any"` when the remaining selector list is valid and equivalent. In particular, never create an invalid empty selector list when the deprecated argument was the only argument. Ordinary formatting does not remove it.

**§ 3(4)** Accepting the common selector syntax does not accelerate the hardware implementation roadmap or fabricate CPU, device or board facts. The existing target-knowledge and CompilationPlan rules govern the availability and validation of concrete identities. A supplied effective selector for a fact absent from the plan does not match.

## § 4 D03 — Selected declaration groups

**§ 4(1)** A target attribute may immediately precede a braced group of top-level declarations:

```sec
@target(os: "linux") {
    fn Open() void {
        // ...
    }

    fn Close() void {
        // ...
    }
}
```

The braces group source selection, not runtime execution. Every contained declaration is selected by the group's condition in addition to its own applicable selection predicates.

**§ 4(2)** A declaration group does not introduce a lexical scope, namespace, module, runtime block, lifetime boundary or additional declaration identity. Its declarations occupy their normal enclosing module scope. Declaration order, name resolution, visibility and duplicate/variant checks behave as if the group's target selection were applied separately to each member. Retain the actual group and its source locations in the source model, CST and diagnostic provenance.

**§ 4(3)** Selection composes through containment. For example:

```sec
@target(os: "linux") {
    @target(arch: "amd64")
    fn Initialize() void {
    }

    @target(arch: "arm64")
    fn Initialize() void {
    }
}
```

The effective selectors of each function are the conjunction of the enclosing file, group and declaration selectors. Any nested target-selection grouping follows the same containment rule; it does not create an override or scope. Existing contradictory-selector diagnostics apply to the combined restrictions, and existing mutually exclusive/overlapping variant rules remain authoritative. The same semantics apply when a member has its own existing `@when` condition.

**§ 4(4)** The group's contents are restricted to ordinary declarations and other top-level statements eligible for the existing target-selection attribute. The group may contain entire `impl`, interface and other supported declaration constructs. Their bodies retain their existing attachment and scope rules. A module declaration or file-level `#target` directive cannot be placed inside the group.

**§ 4(5)** This decision does not enable local conditional compilation inside function bodies, arbitrary local statement or expression attachment, or additional general attribute attachment to braces. Keep attributes.md § 12 and existing specific exceptions. It does not extend the `@when` syntax or redesign the general attribute system.

## § 5 D04 — Migration and formatter behavior

**§ 5(1)** Remove the existing Language Correction that rewrites file-level `#target` into `@target`. This rewrite would change or invalidate the source under the new attachment rules. Both ordinary formatting and `sec fmt --fix` must preserve the canonical `#target` directive as such.

**§ 5(2)** The explicit Language Corrections mode may instead offer the reverse migration from a former file-level `@target` to `#target` when the old file-level intent is locally unambiguous under the existing correction rules. A formerly accepted leading `@target` immediately before a module declaration is an example, provided it is an isolated old file selector and the correction introduces no conflict.

Old source:

```sec
@target(os: "linux", arch: "amd64")

module platform.linux.amd64
```

Corrected source:

```sec
#target(os: "linux", arch: "amd64")

module platform.linux.amd64
```

**§ 5(3)** First-line position alone is not sufficient evidence for correction. A leading `@target` attached to a valid statement or group may be intentional new-language source. Never widen its selection to the complete file by guessing. If old intent is ambiguous, leave it unchanged and use the repository's existing diagnostic/manual-migration facilities where appropriate.

**§ 5(4)** Ordinary formatting preserves directive spelling, selector meaning, attachment and group boundaries. It does not expand or flatten groups, move imports across selection boundaries, migrate legacy selectors, or turn selection attributes into file directives. Use the existing shared parser/CST roles, not a second formatter-only grammar. CLI and LSP must share formatting and correction behavior, preserve comments and malformed regions under existing policies, and retain round-trip and idempotence guarantees.

## § 6 D05 — One canonical selection engine

**§ 6(1)** Evaluate `#target`, `@target` (including declaration groups) and `@when` through the same canonical source-selection mechanism before construction of the active symbol set and ordinary semantic analysis. The directive and attribute attachment forms remain distinct in source representation; their effective selection conditions use one canonical plan-time evaluation path.

**§ 6(2)** Apply attributes.md §§ 13, 31 and 79 uniformly:

1. Discover the applicable candidate source set under the existing source and module rules.
2. Lex and parse candidate files, including files and declarations excluded by their selectors.
3. Evaluate file, group and statement selection using the same concrete CompilationPlan and canonical plan-time facts.
4. Construct the active source and symbol set, validate variants and resolve active imports under the existing compiler pipeline.
5. Perform ordinary semantic analysis, CTE, Semantic IR construction and lowering only on active source as prescribed by the existing rules.

**§ 6(3)** Exclusion must not conceal syntax errors. Excluded source remains available to the formatter and LSP, including its exclusion reason and effective selectors. It does not introduce active declarations or require resolving unavailable imports or types solely because they occur in excluded source. Distinguish the existing plan-time validation of selection syntax, arguments, values and conflicts from ordinary active-source Sema.

**§ 6(4)** Replace the independent early `#target` OS/architecture file-skipping path in CLI/LSP source assembly. Do not retain two matching algorithms with differing selector semantics. Source discovery and selection remain distinct: this does not alter project roots, platform routing, import search policy or the existing selection of the concrete CompilationPlan. File predicates constrain a plan; they do not themselves define a new plan or fabricate missing plan facts.

**§ 6(5)** CLI, LSP and other compiler entry points must agree for the same source snapshot and CompilationPlan. LSP's existing plan-selection policy must supply a concrete valid plan; it must not treat a partial selector list or deprecated wildcard as a complete target identity. Preserve exclusion explanations, overlap, no-active-variant and public-variant-shape diagnostics and their source attribution. Selection representation, incremental dependencies and cached source-selection facts must include group containment and the canonical file directive.

## § 7 Verification requirements

| ID | Required coverage |
|---|---|
| T01 | A leading `#target` selects its entire file; misplaced, repeated or nested file directives follow existing rejection rules. |
| T02 | A leading `@target` selects only the next legal statement or group; it does not select later declarations, and is invalid on a module declaration. |
| T03 | Both forms accept the shared selector set, single selector, combinations, omitted selectors, normalization and duplicate/unknown/incompatible argument rejection. |
| T04 | `arch: "any"` is accepted with deprecation reporting in both forms; its matching is equivalent to omission, including composition with a concrete architecture. No empty selector list is introduced by a correction. |
| T05 | A braced group selects all members and introduces no scope; a following declaration remains independent. Nested and member selections compose with file/group restrictions; conflicts and variant overlap use existing diagnostics. |
| T06 | Whole supported `impl` and interface declarations can participate; local function blocks, module declarations and file directives inside a group are rejected. |
| T07 | Inactive files and groups are parsed and retain syntax diagnostics, source ranges and exclusion reasons; their unavailable dependencies do not enter active resolution or lowering. |
| T08 | Ordinary formatting never changes target attachment. It preserves grouping, comments and import-selection boundaries; parse/format/parse and second-pass idempotence hold. |
| T09 | Explicit correction never converts `#target` into `@target`; unambiguous legacy file-level `@target` is corrected to `#target`, while valid leading statement and group attributes are unchanged. |
| T10 | CLI, LSP, actual compilation and incremental reanalysis agree for the same plan on file/group/declaration activity, normalized predicates and diagnostics. Changing target or group membership invalidates the appropriate cached facts. |

These are implementation requirements, not a claim that the current compiler already meets them.

## § 8 Synchronization instructions for Claude Code / Codex

**§ 8(1)** Read the current HEAD before synchronization. Reconcile this decision against the current rulebooks, governance schema and missing-decision list without reverting concurrent unrelated work.

**§ 8(2)** Synchronize the primary rulebooks:

- `rules/foundations/attributes.md`: §§ 9–17, 25, 31, 72–74, 79–82, 93–94 and other inconsistent references/examples. Replace the former positional interpretation and compatibility description; preserve existing stable paragraph numbers, adding subparagraphs as needed.
- The grammar and parser/CST rulebooks: integrate the declaration-group grammar, source representation, attachment and recovery; remove first-line overloading of `@target`.
- `rules/tooling/formatter.md`: shared source model, group formatting and opt-in Language Corrections, especially § 26 and applicable correction catalogue entries.
- `rules/tooling/lsp.md`: source assembly, effective plan selection, exclusion/hover/completion, formatting and batch/incremental behavior.
- Relevant project/module/compiler-pipeline/diagnostic documentation: correct stale compatibility, early file-skipping and positional `@target` statements; preserve existing responsibilities and roadmap. Update revision/date metadata using repository conventions.

**§ 8(3)** In `governance/attributes.yaml`, `frontend.attributes-v2`:

- Rewrite existing remaining item `ATTR-000031` to track the decided canonical `#target` file form, shared selectors, deprecated wildcard, `@target` declaration groups, unified selection and safe reverse migration. Remove its MD-163 blocker and the obsolete forward migration requirement.
- Reconcile implemented items `ATTR-000001`, `ATTR-000015`, `ATTR-000020`, `ATTR-000023` and `ATTR-000024` with the revised scope; preserve completed historical evidence while tracking the new, not-yet-verified behavior as implementation work. Update selector completion and required-test descriptions where affected, including the former canonical @target file-selection test.
- Do not close unrelated hardware, address or attribute work, including `ATTR-000034`.

**§ 8(4)** In `governance/compiler.yaml`, integration `frontend.compiler-source-selection`:

- Reconcile `COMP-000001`–`COMP-000004`, `COMP-000007`–`COMP-000009` with the new file directive, selection grouping and removal of separate early filtering and old migration. Retain completed source-selection/variant evidence where still valid; record outstanding changes explicitly.
- Review `frontend.compiler-pipeline` (notably `COMP-000013`) and plan-time context/evaluator references (`COMP-000254`, `COMP-000255`), preserving the existing plan ownership and evaluation guarantees.

**§ 8(5)** In `governance/formatting.yaml` and `governance/tooling_lsp.yaml`, reconcile the relevant existing work and evidence, including `FMT-000041` (top-level fragment context), the Language Corrections and shared CST coverage, and `LSP-000018` and `LSP-000053` (source selection and per-target batching). Replace the old forward-migration regression with tests for the specified new behavior. Do not duplicate the primary attribute implementation obligations across fragments.

**§ 8(6)** Use the existing schema-v2 lifecycle, implementation states, counters and test-evidence model. Reuse existing points where they cover the work; allocate any necessary new implementation item IDs from the current counter at synchronization time. Do not introduce a new MD. Resolve MD-163 as a design decision using the repository's current missing-decisions maintenance procedure after the normative and governance synchronization; do not mark outstanding implementation complete or renumber other entries.

**§ 8(7)** Run the existing governance validation and relevant parser, Sema, formatter/CST, CLI, LSP, incremental and native tests when implementing the changes. Record only actual verification results.
