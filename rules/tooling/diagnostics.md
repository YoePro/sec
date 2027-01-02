# Diagnostics, Mentor Analysis and Localization

- **Status:** Normative
- **Created:** Legacy rulebook; exact original creation date not established
- **Last updated:** 2027-01-02 (§ 35: regex pattern diagnostics; § 36: LLVM IR payloads); 2026-12-29 (§ 34 MLIR body diagnostics); 2026-12-14 (§31C MD-152 capacity exceedance identities); 2026-12-10 (owner decision: retire A3001); 2026-12-08 (§ 5(16) callable guarantee classification); 2026-12-03 (§§ 5(3), 5(14)–5(15), 9(6A) configuration namespace `C`, MD-044); 2026-11-30 (§ 24(4m) MD-130 S1269); 2026-11-28 (§ 31B MD-153 advisory A2013); 2026-11-26 (§ 24(4l) MD-095 identities S1261, S1265, S1266); 2026-11-24 (§ 24(4l) MD-095 atomic capability diagnostic categories); 2026-11-18 (MD-131: A2011 and retired S1069); 2026-11-01 (§ 24(4h) pack forwarding boundaries; § 24(4j) MD-120); 2026-10-30 (§ 24(4i) MD-111 hardware metadata diagnostics; § 24(4h) recognized type-pack expansion capability boundary); 2026-10-29 (§ 24(4g) optional empty-union catch-all warning); 2026-10-28 (§§ 24(4e)–24(4f) inactive-arm and omitted-payload advisories, `None()` under S1157, MD-029/MD-042/MD-102); 2026-10-18
- **Document revision:** 2.3
- **Sec language version:** 0.1
- **Canonical path:** `rules/tooling/diagnostics.md`
- **Replaces:** `rules/tooling/diagnostics.txt`
- **Repository baseline reviewed:** `main-reviewed-2026-09-30`
- **Implementation governance:** `governance/errors_diagnostics.yaml` (`errors.diagnostics`)
- **Related rulebooks:** `rules/compiler/compiler_testing.md`, `rules/compiler/parser_recovery.md`, `rules/tooling/lsp.md`, `rules/tooling/formatter.md`, `rules/tooling/testing.md`, `rules/control-flow/discard.md`, `rules/errors/errorhandling.md`, `rules/errors/runtime_checks.md`, `rules/errors/panic.md`, `rules/memory/ownership.md`, `rules/memory/borrowing.md`, `rules/memory/destruction.md`, `rules/analysis/effect_analysis.md`, `rules/analysis/escape_analysis.md`, `rules/analysis/call_graph.md`, `rules/analysis/parameter_usage_analysis.md`, `rules/analysis/pitfall_analysis.md`, `rules/platform/platform_model.md`, `rules/foundations/attributes.md`

---

## § 1. Purpose and authority

**Governance tags:** `errors.diagnostics`

§ 1(1) This rulebook is the canonical owner of Sec's programmer-visible diagnostic model.

§ 1(2) It owns:
- stable diagnostic IDs;
- stable symbolic diagnostic names;
- ID namespaces;
- diagnostic topic families;
- default and effective severity;
- mandatory versus configurable classification;
- structured diagnostic definitions;
- structured diagnostic occurrences;
- related locations, notes, help and fixes;
- localization and message catalogs;
- detailed diagnostic lookup;
- project and command-line diagnostic policy;
- machine-readable diagnostic identity;
- LSP diagnostic identity;
- mentor-diagnostic evidence and uncertainty rules.

§ 1(3) A rulebook that owns a language or tool rule owns the condition that triggers a diagnostic. This rulebook owns the identity, classification, transport and presentation contract of that diagnostic.

§ 1(4) Parser recovery behavior is owned by `rules/compiler/parser_recovery.md`. Formatter behavior is owned by `rules/tooling/formatter.md`. Explicit discard semantics are owned by `rules/control-flow/discard.md`. This rulebook must not redefine those semantics.

§ 1(5) Mutable implementation status, migration progress and known implementation bugs are not normative content. They are tracked in `governance/errors_diagnostics.yaml`.

§ 1(6) Revision 2.0 supersedes earlier guidance that:
- used `sec explain`;
- treated numeric subranges as a semantic taxonomy;
- treated `P` as also owning lexer diagnostics;
- implied that every `S` diagnostic must be mandatory;
- left a source-level suppression syntax to be invented during implementation;
- described mutable implementation phases inside the normative rulebook.

---

## § 2. Design principles

**Governance tags:** `errors.diagnostics`

§ 2(1) Invalid Sec programs, invalid projects and invalid requested builds must be rejected.

§ 2(2) Statically proven unreachable code and statically proven dead code are errors when the owning semantic rule defines them as invalid.

§ 2(3) A likely mistake that remains semantically valid may be a warning.

§ 2(4) A possible improvement that requires programmer judgement should normally be information.

§ 2(5) Safety and correctness rules must not be configurable away.

§ 2(6) Every emitted primary diagnostic must have a stable registered identity.

§ 2(7) Diagnostic wording, localization and rendering may improve without changing diagnostic identity.

§ 2(8) Diagnostics should explain:
- what is wrong or noteworthy;
- why it matters;
- the earlier source action or declaration that caused the current state when relevant;
- a concrete valid correction when one is known.

§ 2(9) The compiler may act as a mentor, but must distinguish proven facts from heuristic advice and must not present uncertain analysis as certainty.

§ 2(10) The same semantic diagnostic identity must be used by CLI output, LSP output, tests and machine-readable output.

---

## § 3. Core terminology

**Governance tags:** `errors.diagnostics`

§ 3(1) A **diagnostic definition** is the stable registry entry describing one programmer-visible diagnostic rule.

§ 3(2) A **diagnostic occurrence** is one concrete emission of a diagnostic definition for one compilation, analysis or tool invocation.

§ 3(3) A **primary diagnostic** is one independently actionable error, warning or informational finding.

§ 3(4) A **related location** points to source that materially explains the primary occurrence, such as:
- the earlier move that made a value unavailable;
- the original declaration in a duplicate-name error;
- the covering arm that makes a later arm unreachable;
- the borrow that conflicts with an attempted mutation.

§ 3(5) A **note** adds explanatory context to a primary diagnostic. It is not an independent severity and normally has no diagnostic ID.

§ 3(6) **Help** describes a valid correction, alternative or next action. It is not an independent severity and normally has no diagnostic ID.

§ 3(7) A **fix** is structured source-edit information attached to a primary diagnostic.

§ 3(8) An **ID namespace** is the leading letter of a stable diagnostic ID.

§ 3(9) A **topic family** is the stable registry metadata that groups a diagnostic by semantic subject, such as `lexer`, `parser`, `names`, `operators`, `ownership`, `types`, `performance` or `control-flow`.

§ 3(10) ID namespace and topic family are distinct concepts. The namespace is part of the permanent diagnostic ID. The topic family is registry metadata and must not be inferred from the numeric portion of the ID.

---

## § 4. Severity and policy

**Governance tags:** `errors.diagnostics`

§ 4(1) The canonical diagnostic severities are:

```text
Error
Warning
Information
```

§ 4(2) `Error` means that the affected source, project, requested compilation or requested build has no valid meaning under the applicable Sec rules.

§ 4(3) `Warning` means that the code or project remains valid, but the compiler has strong evidence of a likely unintended result.

§ 4(4) `Information` means that the code or project remains valid and the compiler has identified a possible improvement for which programmer judgement is required.

§ 4(5) The canonical configurable policy states are:

```text
Off
Information
Warning
Error
```

§ 4(6) Every active diagnostic definition declares:
- a default severity;
- whether it is mandatory.

§ 4(7) `Mandatory = true` requires:
- default severity `Error`;
- effective severity `Error`;
- rejection of attempts to disable or demote the diagnostic.

§ 4(8) Namespace alone does not determine severity or configurability.

§ 4(9) In particular, a published `S` diagnostic may be configurable when its existing stable definition says so. `S1014` / `switch.incomplete-enum-coverage` is such a published diagnostic and remains a warning by default.

§ 4(10) New diagnostics that are purely mentor/advisory findings should normally use the `A` namespace, but published IDs must never be renumbered merely to satisfy that convention.

§ 4(11) Notes, help and fixes inherit the occurrence they are attached to and do not receive independent severity.

---

## § 5. Stable diagnostic IDs

**Governance tags:** `errors.diagnostics`

§ 5(1) Every primary diagnostic has exactly one stable diagnostic ID.

§ 5(2) Sec 0.1 diagnostic IDs use one uppercase ASCII namespace letter followed by exactly four decimal digits.

```text
L1001
P2001
S1005
S3001
A2001
B1104
F1002
```

§ 5(3) The initial namespaces are:

```text
L
    lexical analysis

P
    parsing and parser recovery

S
    semantic language and compiler-analysis rules

A
    advisory and mentor analysis

B
    project structure, target and variant resolution, and build rules,
    excluding configuration validation assigned to C

C
    configuration syntax, schema, value and compatibility validation

F
    formatter and canonical-source rules
```

§ 5(4) A future namespace requires an explicit normative extension. An implementation must not invent a new namespace merely because no convenient existing prefix appears available.

§ 5(5) Each namespace owns one four-digit numeric space.

§ 5(6) The numeric portion is an opaque stable allocation. Revision 2.0 defines no semantic numeric subranges.

§ 5(7) Implementations must not infer topic, severity, owning compiler pass or configurability from the numeric portion of an ID.

§ 5(8) New IDs are allocated through the central diagnostic registry after checking every active and retired ID.

§ 5(9) Once published, an ID must never be reused for another programmer-visible rule.

§ 5(10) When a diagnostic is removed, its ID remains registered as retired.

§ 5(11) A diagnostic keeps its ID when only the following change:
- English wording;
- translated wording;
- source highlighting quality;
- notes;
- help;
- extended explanation;
- fix quality;
- internal compiler pass that discovers the problem;
- internal implementation type used to transport the occurrence.

§ 5(12) A new ID is required when the programmer-visible rule itself becomes materially different.

§ 5(13) Internal compiler failures are not ordinary source diagnostics and must use a distinct internal-error representation rather than consuming a normal diagnostic ID.

§ 5(14) (2026-12-03, `rules/corrections/applied/configuration-diagnostics-C-namespace-integration-2026-12-03-20261203.md`.) `C` is the owner-approved explicit extension (§ 5(4)) for configuration diagnostics. It uses the ordinary format of one uppercase letter and four decimal digits; numeric values remain opaque registry allocations (§§ 5(6)–5(8)). Existing published IDs and symbolic names, including configuration-related `B` diagnostics, remain unchanged. An existing equivalent rule is reused rather than duplicated under `C`; new distinct configuration-validation rules belong to `C`.

§ 5(15) Configuration validity and satisfaction of a valid configuration are distinct. Malformed TOML, invalid schema, value or range, conflicting settings and unsupported platform-specific configuration are configuration validation (`C`). A program that fails to satisfy a valid configuration, such as a valid stack budget (`rules/analysis/stack_analysis.md`, MD-044 amendment), reports an analysis diagnostic. An internal compiler failure is neither (§ 5(13)).

§ 5(16) Callable stack and reentry guarantees (`rules/foundations/attributes.md` §§ 96–98) are classified as follows. An invalid source attribute, an unsatisfied callable obligation, an invalid conformance or conversion and a failed reentry proof are mandatory language or analysis diagnostics (`S`, or `P` for a grammatical failure). Invalid analysis-contract metadata or schema, incompatible explicitly selected configuration, a malformed trust list and an ambiguous selected provider are configuration (`C`) diagnostics. A valid configuration with insufficient evidence to prove an active source guarantee or budget is an analysis failure, not a configuration failure. The physical-domain budget diagnostics `S1121`–`S1123` keep their meanings; a callable guarantee failure reuses an existing ID only when its programmer-visible rule already covers that obligation and otherwise receives a new identity under § 5(8).

---

## § 6. Symbolic names and topic families

**Governance tags:** `errors.diagnostics`

§ 6(1) Every diagnostic ID has one stable symbolic name.

§ 6(2) Symbolic names are lowercase, dot-separated names. Segments may contain lowercase ASCII letters, decimal digits and `-`.

Examples:

```text
control-flow.unreachable-statement
ownership.non-discardable-value
performance.large-value-parameter
operator.invalid-shift-count
```

§ 6(3) Symbolic names are stable identifiers, not localized text.

§ 6(4) An active symbolic name must map to exactly one diagnostic ID.

§ 6(5) A retired symbolic name remains reserved together with its retired ID.

§ 6(6) Configuration may identify a rule by stable ID or stable symbolic name.

§ 6(7) Normal terminal rendering must include the stable ID. Verbose rendering may additionally include the symbolic name.

Example:

```text
information[A2001 performance.large-value-parameter]:
    parameter "frame" could use a shared reference
```

§ 6(8) Every definition also has one topic-family string.

§ 6(9) Topic family is registry metadata and is not the same field as ID namespace.

§ 6(10) Changing a topic family must not silently change an ID or symbolic name.

---

## § 7. Canonical logical definition schema

**Governance tags:** `errors.diagnostics`

§ 7(1) The canonical diagnostic model is a logical compiler/tooling contract. The following schema names do not introduce public Sec source-language types.

§ 7(2) An implementation may use different host-language structures internally, but exported catalog data and emitted occurrences must preserve the semantics defined here.

§ 7(3) The logical definition schema is:

```text
DiagnosticDefinition {
    ID: DiagnosticID
    Name: string
    Namespace: DiagnosticNamespace
    Family: string
    Category: optional string
    DefaultSeverity: DiagnosticSeverity
    Mandatory: bool
    Retired: bool
    Arguments: ordered list<DiagnosticArgumentDefinition>
    ShortMessageKey: optional string
    ExplanationKey: optional string
    RelatedIDs: ordered list<DiagnosticID>
}
```

§ 7(4) `DiagnosticID` is the stable identity defined by § 5.

§ 7(5) `DiagnosticNamespace` is one of the namespaces defined by § 5.

§ 7(6) `Family` is the topic-family string defined by § 6.

§ 7(7) `Category` is an optional policy grouping primarily used by configurable diagnostics.

§ 7(8) Active definitions that are emitted to users must eventually provide both:
- an English short-message key;
- an extended-explanation key.

During migration, absence of those keys is implementation debt tracked in governance; it does not permit emission of an unregistered primary diagnostic.

§ 7(9) Retired definitions remain in the registry but are not emitted for new source.

§ 7(10) The canonical argument-definition schema is:

```text
DiagnosticArgumentDefinition {
    Name: string
    Kind: DiagnosticArgumentKind
    Required: bool
    Description: string
}
```

§ 7(11) `DiagnosticArgumentKind` has the initial values:

```text
Text
Identifier
Type
Value
Integer
Boolean
Path
Symbol
Token
Target
Variant
Capability
```

§ 7(12) A future argument kind may be added without changing an existing diagnostic ID when the programmer-visible rule remains the same and existing machine consumers can identify the new kind explicitly.

§ 7(13) A definition must not use unstructured free-form text where a stable named argument can represent the same semantic fact.

---

## § 8. Canonical logical occurrence schema

**Governance tags:** `errors.diagnostics`

§ 8(1) A diagnostic occurrence is structured data. English display text is a rendering of that data, not the canonical semantic representation.

§ 8(2) The logical occurrence schema is:

```text
DiagnosticOccurrence {
    ID: DiagnosticID
    Name: string
    Severity: DiagnosticSeverity
    Arguments: map<string, DiagnosticArgumentValue>
    Primary: optional DiagnosticLocation
    Related: ordered list<RelatedLocation>
    Notes: ordered list<DiagnosticMessage>
    Help: ordered list<DiagnosticMessage>
    Fixes: ordered list<DiagnosticFix>
}
```

§ 8(3) `Name` must match the registered symbolic name for `ID`.

§ 8(4) `Severity` is the effective severity after applying valid diagnostic policy.

§ 8(5) Every argument required by the registered definition must be present.

§ 8(6) An occurrence must not contain an argument name unknown to the registered definition.

§ 8(7) `DiagnosticArgumentValue` is:

```text
DiagnosticArgumentValue =
    Text(string)
    Integer(string)
    Boolean(bool)
```

§ 8(8) `Integer(string)` contains the exact canonical base-10 representation and is not limited by host `int64` or JSON safe-integer ranges.

§ 8(9) The argument definition's `Kind` gives semantic meaning to the underlying occurrence value. For example, a `Type` argument is transported as exact compiler display text but remains distinguishable from ordinary free-form `Text`.

§ 8(10) Source identifiers, type displays, values, paths, symbols, target names and variant names are compiler data and must not be translated by localization.

---

## § 9. Source locations

**Governance tags:** `errors.diagnostics`, `tooling.lsp`

§ 9(1) The logical source-location types are:

```text
SourcePosition {
    Line: unsigned integer
    Column: unsigned integer
}

SourceSpan {
    File: string
    Start: SourcePosition
    End: SourcePosition
}

DiagnosticLocation {
    Span: SourceSpan
}

RelatedLocation {
    Span: SourceSpan
    Message: optional DiagnosticMessage
}
```

§ 9(2) CLI/compiler source coordinates are 1-based.

§ 9(3) `End` is exclusive.

§ 9(4) LSP integration converts canonical compiler locations into the coordinate representation required by the active LSP protocol. That conversion must not change diagnostic identity.

§ 9(5) A source diagnostic has one primary source location.

§ 9(6) A project, build or target diagnostic may lack a source span when no source or manifest location exists.

§ 9(6A) (2026-12-03, C namespace integration.) § 9(6) includes configuration diagnostics. A configuration diagnostic uses the actual configuration location, such as the offending TOML span, when available and otherwise the existing locationless model. An invalid configuration that prevents a valid requested operation is a mandatory error (§ 4); no valid CompilationPlan may be published from an invalid configuration.

§ 9(7) When a diagnostic depends on an earlier source event, the occurrence should include that event as a related location rather than forcing the programmer to reconstruct it from prose.

---

## § 10. Notes, help and messages

**Governance tags:** `errors.diagnostics`

§ 10(1) The logical localized-message reference is:

```text
DiagnosticMessage {
    Key: string
    Arguments: map<string, DiagnosticArgumentValue>
}
```

§ 10(2) Notes explain relevant facts but do not replace the primary message.

§ 10(3) Help describes a correction or next action that is valid for the resolved program state.

§ 10(4) The compiler must not suggest a repair that is invalid for the resolved types, ownership state, borrow state, target or effect contract.

§ 10(5) When multiple safe corrections exist, help may present more than one alternative.

§ 10(6) Compiler-theory terminology may appear as secondary detail, but the primary explanation should describe the programmer-visible problem.

§ 10(7) A projected Place is rendered by one shared renderer in diagnostics, notes, traces and related tooling. Slice projections follow `rules/memory/borrowing.md` § 12(9): unknown start `*`, zero start omitted, unknown end `..`, known exclusive end `..<N` exactly (`values[*..<3]` versus `values[..<3]`); a dynamic index is `[*]`. Rendering never guesses an unknown bound and never alters the underlying Place identity (MD-089, 2026-10-18).

---

## § 11. Fixes and semantic code actions

**Governance tags:** `errors.diagnostics`, `tooling.formatter-v2`

§ 11(1) The canonical fix applicability values are:

```text
Automatic
ExplicitSafe
Suggestion
```

§ 11(2) The logical schemas are:

```text
TextEdit {
    Span: SourceSpan
    Replacement: string
}

DiagnosticFix {
    Title: DiagnosticMessage
    Applicability: FixApplicability
    Edits: ordered list<TextEdit>
}
```

§ 11(3) `Automatic` means the transformation is proven semantics-preserving and may be applied without an additional semantic decision by the programmer.

§ 11(4) `ExplicitSafe` means equivalence or safety has been proven, but the transformation changes source in a way that requires an explicit user action.

§ 11(5) `Suggestion` means programmer judgement is required. It must never be applied automatically.

§ 11(6) `Automatic` and `ExplicitSafe` fixes must contain at least one concrete edit.

§ 11(7) A `Suggestion` may omit edits when the correct change depends on programmer intent.

§ 11(8) Formatter canonicalization is not redefined by this rulebook.

§ 11(9) API-changing advice, including changing an owning parameter to `ref T` or `ref mut T`, is not unconditional formatter behavior. It is a mentor diagnostic or explicit semantic code action.

---

## § 12. Diagnostic registry

**Governance tags:** `errors.diagnostics`

§ 12(1) Every primary diagnostic definition is declared exactly once in the central compiler registry.

§ 12(2) No conforming compiler path may emit an unregistered primary diagnostic.

§ 12(3) Migration fallback diagnostics may exist only where an explicitly registered fallback ID owns that compatibility role.

§ 12(4) The registry must reject:
- duplicate active IDs;
- reuse of retired IDs;
- duplicate active symbolic names;
- invalid namespace syntax;
- invalid severity;
- mandatory definitions whose default severity is not `Error`;
- active definitions with inconsistent required argument schemas.

§ 12(5) Registry ordering exposed to tools is stable ID order.

§ 12(6) The registry is the canonical source for whether an ID is active or retired.

§ 12(7) Documentation, LSP metadata, compiler tests, translation catalogs and diagnostic catalog commands should consume the registry rather than maintain parallel identity tables.

---

## § 13. Canonical diagnostic commands

**Governance tags:** `errors.diagnostics`, `testing.compiler-verification-v1`

§ 13(1) The canonical inspection commands are:

```text
sec diagnostics
sec diagnostics --json
sec diagnostics <ID>
```

§ 13(2) `sec diagnostics` lists every registered definition in stable ID order.

§ 13(3) The human-readable listing includes at least:
- ID;
- symbolic name;
- topic family;
- default severity;
- mandatory/configurable status;
- retired status.

§ 13(4) `sec diagnostics --json` emits the corresponding machine-readable registry/catalog representation, including the field schemas exported by the compiler.

§ 13(5) `sec diagnostics <ID>` provides detailed information for one diagnostic identity.

§ 13(6) Detailed lookup includes, when applicable:
- ID;
- symbolic name;
- namespace;
- topic family;
- category;
- default severity;
- mandatory/configurable status;
- retired status;
- short description;
- extended explanation;
- common causes;
- valid alternatives;
- examples;
- related diagnostic IDs;
- relevant language-version information.

§ 13(7) `sec diagnostics <ID>` is the canonical replacement for the obsolete `sec explain <ID>` design.

§ 13(8) `sec explain` is not part of the Sec 0.1 canonical diagnostics interface.

§ 13(9) An unknown ID must produce a normal tool error and must not be confused with a compiler source diagnostic for the inspected project.

---

## § 14. Machine-readable emitted occurrences

**Governance tags:** `errors.diagnostics`

§ 14(1) Diagnostic-producing compiler commands may expose machine-readable emitted occurrences using their defined diagnostic-output option.

Example:

```text
sec check shop --diagnostic-format json
```

§ 14(2) Machine-readable occurrence output uses the logical model in §§ 8–11.

§ 14(3) At minimum, an emitted occurrence exposes:
- ID;
- symbolic name;
- effective severity;
- structured arguments;
- primary location when one exists;
- related locations;
- notes;
- help;
- structured fixes.

§ 14(3a) Implementation contract (2026-12-30, `rules/platform/platform_model.md` § 4): an occurrence from the build of a named Target also has `plan` with `target`, `variant` and `platform`. Human output names them in one line before the first diagnostic of each Variant. The field is absent when the command builds no named Target. Diagnostics of two plans are never merged.

§ 14(3b) Implementation contract (2026-12-30, `rules/platform/platform_model.md` § 24): a diagnostic about the platform has the argument `platform_cause` with one of `unknown-definition`, `invalid-configuration`, `unsupported-combination`, `disabled-capability`, `missing-required-capability`, `missing-platform-implementation`, `missing-compiler-support`, `missing-toolchain-support` and `registry-definition-error`. The producer of the error names the cause; it is never read from message text. The language server has it in the diagnostic's `data.arguments`, and `sec platform project` in `cause`.

§ 14(4) Localized display text may additionally be included, but machine consumers must use stable IDs and structured fields as the compatibility interface.

§ 14(5) Catalog JSON from `sec diagnostics --json` and emitted-occurrence JSON are different surfaces:
- the catalog describes definitions and schemas;
- occurrence output describes findings from one invocation.

§ 14(6) The two surfaces must not silently use incompatible identities for the same diagnostic.

---

## § 15. LSP identity

**Governance tags:** `errors.diagnostics`, `tooling.lsp`

§ 15(1) LSP diagnostics use:

```text
source = "sec"
code   = <stable diagnostic ID>
```

§ 15(2) The LSP code must be the same ID used by CLI output and machine-readable output.

§ 15(3) LSP rendering may combine the short message with notes or help according to LSP presentation constraints, but such rendering must not alter the underlying occurrence.

§ 15(4) LSP quick fixes and code actions use the fix applicability contract in § 11.

§ 15(5) Parser recovery metadata may be transported to LSP, but recovery episodes and parser synchronization remain owned by `rules/compiler/parser_recovery.md`.

---

## § 16. Localization

**Governance tags:** `errors.diagnostics`

§ 16(1) Localization changes presentation, not compiler semantics.

§ 16(2) Localization must not change:
- ID;
- symbolic name;
- severity;
- mandatory/configurable classification;
- source locations;
- structured semantic arguments;
- build result.

§ 16(3) English is the canonical fallback language.

§ 16(4) Localized catalogs are keyed by stable message keys owned by registered diagnostic definitions.

§ 16(5) Templates use named arguments.

§ 16(6) Translation validation must reject:
- an unknown diagnostic/message key;
- a missing required named argument;
- an unknown named argument where the template schema does not permit it;
- malformed templates.

§ 16(7) Language selection is a user-interface preference, not source semantics.

§ 16(8) The preference order is:

```text
1. explicit command-line language
2. user configuration
3. process locale
4. project recommendation when present
5. English fallback
```

§ 16(9) A project may recommend a diagnostic language but must not prevent an individual developer from selecting another language.

---

## § 17. Short messages and extended explanations

**Governance tags:** `errors.diagnostics`

§ 17(1) Normal terminal output should be concise.

Example:

```text
error[S3001]: unreachable statement
```

§ 17(2) Extended rendering may include source, reason, related locations, notes and help.

§ 17(3) Extended explanation is retrieved through:

```text
sec diagnostics S3001
```

§ 17(4) Extended explanations may be localized independently from short messages.

§ 17(5) Tests of semantic diagnostics should not depend on exact English prose unless the test specifically validates the message renderer or localization catalog.

---

## § 18. Diagnostic configuration

**Governance tags:** `errors.diagnostics`

§ 18(1) Diagnostic policy applies only to configurable definitions.

§ 18(1a) The project option `diagnostics` selects the preset: `minimal`, `default`, `mentor` or `strict` (`rules/projects/projects.md` § 22(6)).

§ 18(2) A mandatory diagnostic cannot be:
- disabled;
- demoted;
- converted to warning;
- converted to information.

§ 18(3) Configurable diagnostics may resolve to:

```text
off
info
warning
error
```

§ 18(4) Rule-specific policy may identify the diagnostic by stable ID or symbolic name. When both name the same definition, the stable-ID entry applies.

§ 18(4a) Every configurable `Information` diagnostic may be promoted to `Warning` or `Error` by this policy; this is a general rule, not a per-diagnostic exception. A promoted diagnostic keeps its stable ID, symbolic name, message and help; promoted to `Error` it takes part in the selected policy like any error and fails the analysis. Policy never disables, demotes or relabels a mandatory diagnostic (MD-061, 2026-10-15, `rules/corrections/applied/md015-md061-duration-reborrow-correction-20261015.md` § 5).

Example:

```toml
[diagnostics.rules]
"performance.large-value-parameter" = "warning"
"A2004" = "off"
```

§ 18(5) Advisory categories initially include:

```text
suspicious
performance
ownership
portability
maintainability
style
deprecated
```

§ 18(6) Category names are policy groupings, not diagnostic identities.

§ 18(7) Rule-specific configuration overrides category configuration.

§ 18(8) The standard presets are:

```text
minimal
    mandatory errors only

default
    mandatory errors, default warnings and selected high-value information

mentor
    mandatory errors, warnings and all implemented information diagnostics

strict
    mandatory errors, warnings promoted to errors and selected information
    promoted to warnings
```

§ 18(9) Diagnostic policy may be configured at:
- project level;
- target level;
- target-variant level;
- command-line level.

§ 18(10) Policy precedence is:

```text
1. command-line rule override
2. target-variant rule override
3. target rule override
4. project rule override
5. command-line category override
6. target-variant category override
7. target category override
8. project category override
9. selected preset
10. diagnostic default
```

§ 18(11) User configuration may choose language, detail and a fallback preset when project policy does not define one.

§ 18(12) Project diagnostic policy that affects build success must remain reproducible in CI.

---

## § 19. Source-level suppression in Sec 0.1

**Governance tags:** `errors.diagnostics`, `foundations.attributes`

§ 19(1) This revision defines no source-level diagnostic suppression syntax.

§ 19(2) Therefore Sec 0.1 source code cannot suppress a diagnostic merely by:
- underscore-prefixing an identifier;
- writing a comment;
- using an undeclared attribute;
- using `_` outside one of its separately defined grammar roles.

§ 19(3) Configurable advisory diagnostics are controlled through the policy surfaces defined in § 18.

§ 19(4) Mandatory diagnostics remain unsuppressible.

§ 19(5) A future source-level suppression feature requires a separate normative rule defining syntax, scope, interaction with mandatory diagnostics, tooling visibility and auditability. An implementation must not invent such syntax from this rulebook.

---

## § 20. Underscore and discard

**Governance tags:** `errors.diagnostics`

§ 20(1) Context-specific meanings of `_` are defined by their owning rulebooks and are not diagnostic suppression.

§ 20(2) Examples include:
- reserved register fields;
- match discard patterns;
- loop discard binding positions;
- other explicitly defined pattern discard positions.

§ 20(3) Identifiers beginning with `_` or `__` remain real identifiers where visibility rules define them as such. Their prefix does not suppress unused or dead-code analysis.

§ 20(4) General value discard is defined by `rules/control-flow/discard.md`.

§ 20(5) The canonical explicit discard statement is:

```sec
discard expression
```

§ 20(6) This rulebook must not reinterpret `_` as an alternative to `discard`.

---

## § 21. Proven unreachable and dead code

**Governance tags:** `errors.diagnostics`, `analysis.effect-analysis`, `analysis.escape-analysis`

§ 21(1) A diagnostic may classify source as dead only when the owning semantic analysis proves that it cannot affect any valid execution represented by the analyzed CompilationPlan.

§ 21(2) The compiler distinguishes:

```text
proven invalid or proven dead
    Error when the owning language rule makes it invalid

semantically valid but strongly suspicious
    Warning

possible improvement
    Information

not proven
    no dead-code diagnostic
```

§ 21(2a) **Owner decision (2026-12-09).** A proven unreachable branch (`S3002`), dead store (`S3004`) or unused pure result (`S3005`) is a mandatory `Error`, also where no other language rule requires reachability. The proof obligations of §§ 21(1), 21(7)–(10) are unchanged: without the required proof no dead-code diagnostic is emitted.

§ 21(2b) **Owner decision (2026-12-28).** `S3002` requires that the branch is impossible on every target. A condition whose value follows from the selected target, such as `uint.SizeOf == 8`, never makes a branch `S3002`: the same source is valid on another target. The optimizer may remove such a branch.

§ 21(3) Statements after an unconditional transfer in the same reachable block are invalid when execution cannot reach them.

§ 21(4) `S3001` is permanently allocated as:

```text
S3001
control-flow.unreachable-statement
mandatory Error
```

§ 21(5) `S3001` must identify the unreachable statement and explain the control-flow fact that makes it unreachable.

§ 21(6) A branch or pattern arm proven impossible is invalid when its owning language rule requires reachability.

§ 21(7) A dead-store diagnostic requires proof that removing the store does not alter:
- evaluation effects;
- property behavior;
- ownership;
- borrowing;
- deterministic destruction;
- volatile behavior;
- target-visible effects.

§ 21(8) Volatile writes are never dead merely because Sec source does not later read the value.

§ 21(9) A call is not assumed pure unless effect analysis proves the relevant absence of effects.

§ 21(10) Source excluded by target or variant selection is not dead merely because it is absent from another CompilationPlan.

---

## § 22. Unused declarations

**Governance tags:** `errors.diagnostics`, `analysis.parameter-usage`, `analysis.call-graph`

§ 22(1) A declaration is semantically unused only when the compiler proves that its binding, value and lifetime have no required semantic effect.

§ 22(2) The analysis accounts for:
- reads;
- moves;
- borrows;
- captures;
- returned values;
- deterministic destruction;
- deferred use;
- interface requirements;
- ABI requirements;
- target-specific use;
- configured variants;
- compiler-recognized entry points;
- generated references required by the language or toolchain.

§ 22(3) An owning local value is not unused merely because its identifier is never read when keeping it alive until destruction has required observable semantics.

§ 22(4) The following IDs remain permanently allocated by this rulebook:

```text
S3101  declarations.unused-local-variable
S3102  declarations.unused-local-constant
S3103  declarations.unused-parameter
S3104  modules.unused-import
S3105  lambdas.unused-capture
S3106  generics.unused-parameter
S3107  declarations.unused-private-symbol
```

§ 22(5) The owning analyses must not emit those diagnostics until the required semantic proof is available.

§ 22(5a) **Owner decision (2026-12-09).** `S3101`–`S3107` are mandatory `Error` diagnostics (Go style): a proven unused local variable or constant, parameter, import, capture, generic parameter or private symbol stops compilation. `discard name` documents intentional non-use of a local (`rules/control-flow/discard.md` § 28(2)). The exemptions of §§ 22(3), 22(7) and 22(9) apply unchanged, and a write alone is not a use. Compiler-owned core and standard-library bodies are diagnosed by their owners, not reported to a program that imports them.

§ 22(6) An unused parameter in an ordinary function or lambda may be invalid when no contract requires the parameter to exist.

§ 22(7) A parameter required by an interface, callback, extern ABI or other fixed-signature contract is not semantically unused merely because its implementation body does not inspect the value.

§ 22(8) Revision 2.0 introduces no special unused-parameter spelling and does not treat underscore-prefixed names as suppression.

§ 22(9) A public exported library declaration is not unused merely because no current local target calls it.

---

## § 23. Assignment in boolean-condition contexts

**Governance tags:** `errors.diagnostics`

§ 23(1) Assignment is not a value-producing boolean expression in Sec.

§ 23(2) `S3201` is permanently allocated as:

```text
S3201
control-flow.assignment-in-condition
mandatory Error
```

§ 23(3) When an assignment appears where a boolean condition is required, the diagnostic identifies the assignment.

§ 23(4) Help may suggest `==` only when the resolved operand types support equality.

§ 23(5) The rule applies to every ordinary boolean-condition context defined by the language.

---

## § 24. Reserved IDs owned by this revision

**Governance tags:** `errors.diagnostics`

§ 24(1) The following allocations from the replaced rulebook remain reserved and must not be reused:

```text
S3001  control-flow.unreachable-statement
S3002  control-flow.unreachable-branch
S3003  control-flow.unreachable-arm
S3004  data-flow.dead-store
S3005  expressions.unused-pure-result

S3101  declarations.unused-local-variable
S3102  declarations.unused-local-constant
S3103  declarations.unused-parameter
S3104  modules.unused-import
S3105  lambdas.unused-capture
S3106  generics.unused-parameter
S3107  declarations.unused-private-symbol

S3201  control-flow.assignment-in-condition
```

§ 24(2) Reservation does not imply that an ID is currently implemented.

§ 24(3) Existing registry entries outside this list, including lexer, parser, semantic, advisory and retired IDs, remain authoritative and stable.

§ 24(4) In particular, revision 2.0 does not renumber existing `L1xxx`, `P2xxx`, `S1xxx`, `S3001` or `A2001` definitions.

§ 24(4a) `A2005` / `ownership.explicit-reborrow` (family `ownership`, default `Information`, configurable) explains a legal explicit reborrow through a reference holder (`rules/memory/borrowing.md` § 11.4(6)).

§ 24(4b) `S1168` / `borrowing.non-addressable-place` (family `borrowing`, mandatory `Error`) rejects an explicit or implicit `ref`/`ref mut` of a computed expression that is not an independently addressable Place, such as a computed property or a temporary (`rules/memory/borrowing.md` § 5.2(5)–(7)). Its help explains that only stored Places may be borrowed; that storing the value in a local and borrowing that local yields a reference to the local copy, not to the property's underlying storage; and that an accessible stored field or a property explicitly returning a reference with a valid lifetime contract are the alternatives. It never suggests borrowing an inaccessible backing field. As a mandatory borrow-safety error it cannot be suppressed or demoted (§ 4); `sec diagnostics S1168`, JSON output and LSP publish this one identity, with the range on the attempted borrow target (MD-064, `rules/corrections/applied/md064-md069-borrow-diagnostics-origin-liveness-correction-20261016.md` §§ 2–3).

§ 24(4c) A branch-scoped match/union payload reference that would escape its permitted scope — returned, stored outside its arm, produced by a match expression or captured beyond it — is reported with the existing `S1130` / `escape.match-payload`, explaining the branch/payload lifetime that prevents the escape. No separate identity exists for it; it is distinct from `S1168`, since a payload is addressable inside its arm (MD-064, `rules/corrections/applied/md064-md069-borrow-diagnostics-origin-liveness-correction-20261016.md` § 4).

§ 24(4d) `S1169` / `borrowing.explicit-ref-required` (family `borrowing`, mandatory `Error`) rejects an owned value or Place used where `ref T` / `ref mut T` is required outside a call argument — a typed local or module initializer, assignment, return or struct/aggregate field — because only call arguments borrow implicitly (`rules/memory/borrowing.md` § 15.2(5), `rules/memory/references.md` § 5(10)). Its canonical help is:

```text
Only call arguments may borrow implicitly.
Write `ref value` or `ref mut value` to create an explicit reference.
```

The occurrence message names the required reference type and the source Place and distinguishes `ref` from `ref mut`. Origin and lifetime errors of the explicit borrow remain independent diagnostics and are not hidden by S1169 (MD-080, 2026-10-18).

§ 24(4e) Two advisory identities are required by MD-029/MD-042 and are allocated in the registry when implemented, with a stable ID, symbolic name, canonical English message, structured arguments, default severity `Information` (configurable under § 18(4a)), optional help and LSP code. `S3001` and `S3003` are **not** reused with a changed severity; genuinely erroneous reachability keeps its mandatory identities (§ 21(6) applies only where the owning rule requires reachability, and `flowcontrol_match.md` § 25A states that proven-inactive arms do not):

- an **inactive-arm** identity for a valid `match` arm or `try` handler excluded only by a proven subject state or complete failure provenance. The occurrence carries the pattern location, resolved subject type, excluded variant and proof reason, and where available a related location for the assignment or condition establishing the active variant. Allocated 2026-10-29 as `A2008` / `control-flow.inactive-match-arm` (family `control-flow`, default `Information`, configurable);
- an **omitted-payload** identity for a bare variant pattern that selects a payload-bearing variant without binding its payload. It names the payload type or fields and suggests a binding form and the explicit `Variant {}` / `Variant(_)` spelling. Allocated 2026-10-29 as `A2007` / `union.omitted-payload-pattern` (family `union`, default `Information`, configurable). It replaces `S1152` / `union.pattern-payload-binding-required`, which is retired and stays reserved (§ 24(5)).

Equivalent proof occurrences are grouped or deduplicated as this rulebook prescribes. CLI, JSON and LSP publish the same identity and proof information. Quick fixes, if offered, are optional and driven by semantic facts; the formatter never removes an inactive arm (MD-029/MD-042, `rules/corrections/applied/md029-md042-md102-pattern-reachability-some-correction-20261028.md` § 10).

§ 24(4f) `S1157` keeps its identity for a call of the compiler-known `None` variant: `None()` is invalid Option construction, and the message explains that `None` takes no arguments and is not a function. A legitimate user-defined function is never labelled as the Option absence variant, and a valid `Some(value)` with Option context or an independently typeable payload never produces `S1157` (MD-102, same correction §§ 11(2), 14).

§ 24(4g) The optional empty-state catch-all warning permitted by `rules/declarations/unions.md` § 10.4 is allocated as `A2009` / `union.implicit-empty-catch-all` (family `union`, default `Warning`, configurable under § 18). It identifies the unguarded `_` that absorbs a reachable `empty` state when no explicit `empty` arm exists, names the possibly-empty subject and suggests explicit handling. Initialized subjects, guarded wildcards alone and matches with an explicit empty arm do not receive this advisory. Its policy never changes exhaustiveness or initialization/ownership facts; missing required coverage remains an error even when the advisory is disabled. JSON and LSP retain the canonical identity, source range and help.

§ 24(4h) `S1177` / `compiler.type-pack-expansion-unavailable` (family `compiler-capability`, mandatory `Error`) reports the compiler implementation boundary after recognizing an MD-117 type-pack declaration. At a declaration it points at the `...` marker; unsupported call preparation or competing pack templates point at the call or argument. Free-function pack bodies (`...Types`, `...ref Types` and `...ref mut Types`) with no pack use, read-only Len observations, `for` loops over the pack, constant element indexing or call spreads (`values...`, `<-values...`), and ordered direct-call inference, are supported. Forwarding reports the boundary for interface dispatch, a method consuming its receiver, overloads differing in result type or in a receiver or ordinary argument mode, an ordinary argument after a pack spread that must move or borrow into a non-variadic target, an array or slice spread in the same call, a callee returning a value that contains a reference and a result type depending on the pack; an ordinary error in a concrete expansion is not this capability diagnostic, and names the position and the forwarding call at the source call. Pack methods on non-interface owners, generic ones included and with additional scalar method generic parameters, support the same bodies, with ordinary receiver authority, loan conflicts and returned-reference provenance. Interface owners remain a capability boundary, as do capture of the pack and a fixed-array spread into a pack parameter. A reference element of an owned pack is an ordinary by-value generic argument, not a capability boundary in Sema. Pack overloads use ordinary argument-only selection, followed by expected-result completion of missing scalar substitutions for a unique winner. Ambiguity, missing inference context and constraint violations use ordinary semantic diagnostics, not S1177. Executable pack expansion has a separate named Semantic IR boundary. It does not claim that the approved source form is invalid, does not reinterpret the pack as one generic type or a runtime container, and prevents emission until those semantic owners provide the required support. CLI JSON and LSP retain this identity, location and help. In the LSP this known implementation limitation is presented as Information, not as a source-code Error; the mandatory Error and compilation stop remain in CLI checking and emission. This presentation exception applies only to S1177, not to other mandatory diagnostics. This is an implementation capability report, not a new restriction on `generics.md` § 16A.

§ 24(4i) MD-111 § 13(2) hardware metadata diagnostics have separate permanent identities. The following are mandatory `Error` diagnostics (family `hardware`, except the two named compiler-capability boundaries):

| ID | Symbolic name | Failure |
|---|---|---|
| S1178 | `hardware.member-type` | Member value has the wrong metadata type or nonliteral integer form. |
| S1179 | `hardware.member-schema` | Unknown/duplicate member or conflicting declaration name. |
| S1180 | `hardware.enum-case` | Unknown closed enum case or wrong/unqualified enum namespace. |
| S1181 | `hardware.unknown-domain` | Domain is not supplied by the selected target. |
| S1182 | `hardware.address-extent` | Invalid integer range, extent, containment, transfer width or alignment. |
| S1183 | `hardware.symbol-resolution` | Unknown, ambiguous, inaccessible or wrong-category source metadata selector. |
| S1184 | `hardware.required-capability` | Missing required member, disabled-direction member, invalid width set or forbidden direction. |
| S1185 | `hardware.region-conflict` | Incompatible region kind/overlap or conflict with established target/Device facts. |
| S1186 | `compiler.hardware-schema-unavailable` | Recognized non-linear region or endpoint kind lacks a supported declaration schema (family `compiler-capability`). |
| S1187 | `compiler.hardware-context-unavailable` | Selected target or resolver-owned canonical module context is unavailable or invalid (family `compiler-capability`). |
| S1188 | `hardware.address-binding` | `@address` argument is not a named endpoint path: numeric, arithmetic, call, pointer or variable form (MD-111 §§ 1(4), 10(1)). Unknown, inaccessible or non-endpoint names use S1183; `Project.<name>` exports use S1187 until manifest export tables are available. |

`A2010` / `hardware.region-overlap` is a configurable default `Warning` for overlapping compatible regions. It does not prove shared resource identity and cannot be silenced by a binding alias acknowledgement. Errors and warnings retain the offending property/declaration span, expected metadata type where applicable, actionable help and a related source location for duplicates, visibility, containment and overlaps where available. No invalid metadata fact set is published. Project override selectors/property-change warnings and binding alias checks retain their later owning stages; these identities do not claim those stages are implemented.

§ 24(4j) MD-120 reuses the existing generic constraint-failure identities where they apply. New identities are allocated only for genuinely distinct cases when they are implemented: an unconstrained parameter used as a `Result` error type, a variant pattern on an unknown `E`, and a bare generic interface view.

§ 24(4k) MD-131 defines `A2011` / `contracts.unchecked-contract-may-panic`
(family `types`, configurable default `Information`) for a runtime contract
check outside `try`, including conversion and compound update of a local,
field, property or referent. Ordinary assignment and compound assignment to
constrained named values are valid; a failed runtime contract check panics
with `ContractFailure`. The `try` form handles or propagates failure through
the canonical error channel. `@noPanic` still requires the mandatory panic
proof. `S1069` / `types.constrained-assignment-requires-try` is retired, stays
reserved in the registry and must not be emitted for new source. See
`rules/types/contracts.md` § 12(2)–(3) and `rules/errors/panic.md` § 21.

§ 24(4l) MD-095 (`rules/corrections/applied/MD-095-atomic-capability-requirements-correction-2026-11-24-20261124.md`; `rules/concurrency/atomics.md` §§ 37A(3), 48(4)) requires five distinguishable atomic outcomes: a source order or operation error, a proven unsupported target capability, an unverifiable capability (missing evidence, including an unproven ISR or nonblocking obligation at executable emission), an incomplete atomic layout, and a supported operation whose lowering the active compiler or dialect package does not implement. Source order errors keep `S1170` / `S1171`; the unimplemented-lowering case reuses `S1239` / compiler capability unavailable, whose registered contract (valid source the current compiler does not support, distinct from source and target errors) matches. The other three categories have registry identities, allocated as they were implemented (2026-11-26): `S1261` / `atomics.target-capability` for a proven unsupported capability (reported by Sema), `S1265` / `atomics.capability-unverified` for an unverifiable capability at executable emission (missing evidence, including an unproven ISR or nonblocking obligation) and `S1266` / `atomics.layout-incomplete` for an incomplete atomic storage layout at executable emission, all mandatory `Error` in family `concurrency`. Analysis-only and LSP presentation never turn an outstanding required proof into executable validity, never downgrade a proven source error, and never report an unresolved proof as proven unsupported.

§ 24(4m) MD-130 (`rules/corrections/applied/MD-130-static-storage-ownership-correction-2026-11-30-20261130.md` § 6(2); `rules/declarations/static.md` § 5A) registers `S1269` / `ownership.static-storage-consumption`, mandatory `Error` in family `ownership`. It reports a move-out (including an explicit `<-` on a copyable value), a `discard` or a consuming `Release` of static storage or an owned projection, in every transfer context. The message names the action: `cannot move an owned value out of static storage X`, `cannot discard the value of static storage X` or `cannot consume the value of static storage X`. The help points to borrowing, copying where the type permits it, or replacing mutable storage (`X <- replacement`), and never suggests a copy of a non-copyable type, mutation of immutable storage or an API that does not exist. A volatile/MMIO static keeps its more specific physical-storage diagnostic.

§ 24(5) Retired IDs remain reserved. Known published retired entries include the existing registry definitions for retired diagnostics such as `S1020` / `operator.string-runtime-concat` and any other retired entry already present in the registry.

---

## § 25. Discard diagnostic integration

**Governance tags:** `errors.diagnostics`

§ 25(1) Semantic discard conditions are owned by `rules/control-flow/discard.md`.

§ 25(2) The central registry provides stable identities for:
- ordinary legally ignored call results are undiagnosed (§ 25(8));
- unhandled must-use values;
- non-discardable values;
- use after explicit discard;
- discard while borrowed;
- useless explicit discard;
- redundant explicit discard of `void`.

§ 25(3) Existing published IDs must retain their existing meanings.

§ 25(4) `S1005` / `ownership.unhandled-must-use-result` remains the stable Result-specific implemented diagnostic and must not be silently broadened or renamed.

§ 25(5) `S1006` / `ownership.non-discardable-value` remains the existing non-discardable-value diagnostic.

§ 25(6) A broader must-use diagnostic receives its own registry identity when implemented unless an existing published definition already exactly owns that programmer-visible rule.

§ 25(7) Must-use, ownership, borrow and lifecycle-safety errors are mandatory when their owning rulebook defines the operation as invalid.

§ 25(8) `A3001` / `ownership.implicit-discarded-result` is **retired** by the owner decision of 2026-12-10. Its ID and symbolic name remain reserved for historical diagnostics, not emission or reassignment. An ordinary legally ignored call result is undiagnosed in CLI, JSON and LSP at every policy severity; explicit `discard` is voluntary for such a result (`discard.md` § 12). The MD-133 final-call advisory in a void spawn block is retired as well: child result inference still requires explicit returns and ordinary final calls do not become returns (`spawn.md` § 3A). Separately defined must-use, ownership, borrow and lifecycle errors retain their own identities. The scope of S3005 remains undecided in MD-162; retirement of A3001 does not answer it.

§ 25(9) `A3002` / `ownership.useless-explicit-discard` and `A3003` /
`ownership.redundant-void-discard` (family `ownership`, default `Information`)
are independently configurable under §18. A3002 identifies a proven
compile-time temporary whose evaluation and destruction have no observable
ownership effect (`discard.md` §27); ownership-ending Places and nontrivially
destructible values are excluded. A3003 identifies a legal explicit discard
of a `void` expression (§13); its help preserves evaluation of the expression
and suggests removing only `discard`. Both identify the keyword, retain stable
identities through policy changes and share CLI/JSON/LSP transport. Unknown
constant evaluation, invalid operands and mandatory ownership failures do not
become positive redundancy proofs. Neither advisory permits removing effects,
weakens discardability or changes availability/destruction semantics.

---

## § 26. Ownership and error-handling diagnostic quality

**Governance tags:** `errors.diagnostics`

§ 26(1) Ownership diagnostics should identify:
- the affected place or value;
- the earlier move, discard, detach or transfer when relevant;
- the source location of that earlier operation;
- why the requested operation is invalid;
- a valid source-level repair when one is known.

§ 26(2) When omission of the explicit consuming marker is the problem, help should show the canonical `<-` repair when it is valid.

§ 26(3) Error-handling diagnostics should identify expected and actual success/error types where type mismatch is the reason.

§ 26(4) Consuming `Result` or `Option` projections should relate the later invalid use to the consume location.

§ 26(5) Compiler and LSP diagnostics must consume the same resolved semantic facts rather than independently re-deriving ownership or error state in tooling.

---

## § 27. Mentor diagnostics

**Governance tags:** `errors.diagnostics`, `analysis.parameter-usage`, `analysis.pitfall`

§ 27(1) A mentor diagnostic must expose the evidence that supports the recommendation when that evidence is available.

§ 27(2) Relevant evidence may include:
- resolved type size;
- alignment;
- copy/move classification;
- mutation analysis;
- escape analysis;
- allocation analysis;
- call count;
- loop nesting;
- target/variant scope;
- effect analysis.

§ 27(3) The compiler must not claim a fact that its current analysis has not proved.

§ 27(4) `A2001` / `performance.large-value-parameter` remains a published advisory identity.

§ 27(5) Its canonical registered default severity is `Information`.

§ 27(6) Thresholds and implementation heuristics used to decide when `A2001` fires are implementation/policy data tracked in governance unless a separate normative rule makes a particular threshold part of the language/tool contract.

§ 27(7) Reverse parameter-mode advice remains advisory because API intent belongs to the programmer.

---

## § 28. Determinism and diagnostic ordering

**Governance tags:** `errors.diagnostics`, `testing.compiler-verification-v1`

§ 28(1) For identical source, compiler version, relevant configuration and CompilationPlan, diagnostic identity and structured semantic content must be deterministic.

§ 28(2) Parallel analysis must not introduce nondeterministic primary-diagnostic ordering.

§ 28(3) Where more than one diagnostic is emitted, the compiler defines a deterministic order based on source order and stable diagnostic identity, with tool-specific non-source diagnostics placed deterministically.

§ 28(4) Related locations, notes, help and fixes are emitted in deterministic order.

§ 28(5) Registry/catalog listing is stable ID order.

---

## § 29. Parser recovery boundary

**Governance tags:** `errors.diagnostics`

§ 29(1) Parser diagnostics use stable registered IDs.

§ 29(2) `P2001` remains the compatibility fallback for parser errors whose more focused migration is not yet complete.

§ 29(3) A fallback ID is not permission to collapse a focused diagnostic back into generic text after a focused published ID exists.

§ 29(4) Parser recovery may suppress secondary cascades that are consequences of one malformed construct.

§ 29(5) Such recovery suppression is compiler-internal cascade control and is not source-level diagnostic suppression under § 19.

§ 29(6) Recovery metadata may include expected tokens, unexpected token, recovery context and episode identity, but the canonical programmer-visible identity remains the registered diagnostic ID.

§ 29(7) **Amendment MD-138 (2026-11-24, Sec 0.1.1, `rules/corrections/applied/MD-138-callable-execution-requirements-v0.1.1-correction-2026-11-24-20261124.md` §§ 2(6), 10(1), 10(7)).** A malformed or unknown execution requirement entry, an empty `require()`, a repeated entry and a repeated clause get focused diagnostics whose recovery does not consume the following body or declaration unnecessarily. An unknown entry is reported as unsupported in the active language version and lists the supported entries. Requirement mismatches name the missing or incompatible requirement and suggest the correcting clause; identifiers are assigned through the registry (§ 12).

---

## § 30. Testing requirements

**Governance tags:** `errors.diagnostics`, `testing.compiler-verification-v1`

§ 30(1) Diagnostic tests primarily assert structured semantics, not exact English prose.

§ 30(2) Tests validate, as applicable:
- diagnostic ID;
- symbolic name;
- default and effective severity;
- mandatory/configurable classification;
- primary source location;
- related locations;
- structured arguments;
- notes/help presence;
- fix applicability and edits;
- retired-ID preservation.

§ 30(3) Registry tests verify:
- active-ID uniqueness;
- retired-ID preservation;
- symbolic-name uniqueness;
- definition-schema validity;
- stable ordering;
- complete catalog representation;
- no unregistered emitted primary diagnostics.

§ 30(4) Localization tests are separate from semantic diagnostic tests.

§ 30(5) Parser recovery tests verify that one malformed construct does not create unrelated diagnostic cascades.

§ 30(6) LSP conformance tests verify that the LSP `code` equals the canonical diagnostic ID.

§ 30(7) Machine-readable occurrence tests verify logical equivalence with the same occurrence rendered for humans.

§ 30(8) Test expectations must not encode an obsolete English sentence when the diagnostic ID and structured facts are sufficient.

---

## § 31. Migration and compatibility

**Governance tags:** `errors.diagnostics`

§ 31(1) Existing published registry IDs take precedence over obsolete allocation guidance.

§ 31(2) Therefore no existing ID is renumbered merely because its number no longer matches a former recommended subject subrange.

§ 31(3) Existing lexer IDs in the `L` namespace remain valid and establish `L` as the lexical namespace.

§ 31(4) Existing `S` diagnostics that are configurable, including `S1014`, remain valid and establish that namespace does not imply mandatory status.

§ 31(5) Existing topic-family metadata such as `lexer`, `parser`, `names`, `operators`, `types`, `testing`, `performance` and `control-flow` remains topic metadata and must not be confused with the ID namespace.

§ 31(6) Host-language structures used during migration, including current parser and semantic diagnostic structures, are adapters to the canonical logical model and are not frozen by this rulebook.

§ 31(7) Migration must move toward the canonical registry and occurrence model without breaking published diagnostic identity.

§ 31(8) `L1021` / `lexer.unescaped-interpolation-closing-brace` is a published mandatory lexer diagnostic for an unmatched single `}` in interpolated-string text. Its primary range is exactly that brace, and its message explains both the error and the `}}` repair (`rules/foundations/lexical_structure.md` § 14.3; MD-005, `rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md` § 6).

---

## § 31A. `A2012` inferred decimal scale (MD-049)

**§ 31A(1)** Integrated 2026-11-22 from `rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md` (MD-049, owner-locked 2026-11-21). The correction holds the full normative text and test vectors T01–T65; this section is its owning summary. `A2012` / `types.inferred-decimal-scale` is a configurable, non-mandatory information diagnostic in family `types`, never a warning or error by default. It is emitted once at a named decimal declaration that actually infers its scale from `range` bounds, with the type, carrier width, preferred and selected scale, whether coefficient capacity reduced it and the limiting bound. Its help suggests inserting `scale <selected>`; the quick fix inserts the clause before the first `range` and is withheld when the insertion would change any semantic property. Errors reuse `S1059`, `S1060`, `S1061`, `S1064`, `S1065` and `S1066` (`rules/types/contracts.md` § 16).

## § 31B. `A2013` unproven Arena reset headroom (MD-153)

**§ 31B(1)** Integrated 2026-11-28 from `rules/corrections/applied/MD-153-arena-reset-headroom-correction-2026-11-27-20261128.md` § 6 (MD-153, owner approved 2026-11-27). `A2013` / `arena.reset-headroom-unproven` is a configurable, non-mandatory information diagnostic in family `arena` (`off`, `info`, `warning` or `error` under § 18). It is reported once per source occurrence at a reachable, otherwise valid `Arena.Reset()` whose retained epoch exhaustion is not proven impossible, identically for every logical epoch width, and never for a proven, eliminated or unreachable Reset or a Reset already invalid for another reason. The primary location is the Reset operation; message and help are fixed by `rules/memory/arena.md` § 132(9). Promotion never changes runtime behavior and disabling it never suppresses a mandatory `@noPanic` or profile diagnostic. CLI, JSON and LSP share its identity, message, range and help.

---

## § 32. Governance boundary

**Governance tags:** `errors.diagnostics`

§ 32(1) `governance/errors_diagnostics.yaml` tracks:
- which registry-definition fields are implemented;
- which diagnostic-producing subsystems have migrated to stable IDs;
- which reserved diagnostics are implemented;
- catalog command implementation;
- detailed lookup implementation;
- localization implementation;
- policy/preset implementation;
- emitted-occurrence JSON implementation;
- LSP transport implementation;
- identified implementation bugs.

§ 32(2) Implementation thresholds, temporary fallback behavior, migration percentages and current Go structure layouts belong in governance unless a normative paragraph explicitly makes them part of the observable Sec contract.

§ 32(3) An implementation-status change does not revise this rulebook unless the programmer-visible contract changes.

---

## § 33. Normative summary

**Governance tags:** `errors.diagnostics`

§ 33(1) Every emitted primary diagnostic has one stable registered ID and symbolic name.

§ 33(2) Published and retired IDs are never reused.

§ 33(3) ID namespace, topic family, severity and mandatory status are separate registry concepts.

§ 33(4) The numeric part of an ID is opaque allocation, not semantic taxonomy.

§ 33(5) Mandatory diagnostics are errors and cannot be disabled or demoted.

§ 33(6) Configurable diagnostics may resolve to off, information, warning or error without changing identity.

§ 33(7) Diagnostics are structured semantic data rendered through localized messages.

§ 33(8) English is the canonical localization fallback.

§ 33(9) The canonical inspection interface is `sec diagnostics`, `sec diagnostics --json`, and `sec diagnostics <ID>`.

§ 33(10) `sec explain` is obsolete and not canonical Sec 0.1 tooling.

§ 33(11) Sec 0.1 defines no source-level diagnostic suppression syntax.

§ 33(12) Explicit value discard uses the separately defined `discard expression` semantics.

§ 33(13) CLI, LSP, tests and machine-readable output share the same diagnostic identity.

§ 33(14) Mutable implementation status is tracked in `governance/errors_diagnostics.yaml`, not in this normative rulebook.


## § 31C. Proven Arena capacity exceedance (MD-152)

**§ 31C(1)** `S1307` / `arena.capacity-exceeded` is the mandatory Error for
proven capacity exceedance under strict bounded-memory policy.
`A2016` / `arena.capacity-exceeded-advisory` is the configurable default Warning
for the same proof under permissive policy. Both use `ProofInvalid` and the
canonical Sema proof. A conservative upper bound that leaves fit unproven must
not produce either diagnostic; strict missing guarantees remain `S1305`.

**§ 31C(2)** Diagnostics retain the callable/domain, active plan and policy
provenance, proven payload requirement, known capacity and contributing
allocation locations. Alignment and metadata may increase payload demand,
never reduce it. These identities implement the approved matrix in
`rules/memory/arena.md` §114A(3)–(5),(8); they do not extend the proof's scope.
The existing `S1306` distinction for an individually impossible try continuation
and explicitly handled allocation Result remains in force.

---

## § 34. MLIR function body diagnostics

§ 34(1) Author errors are reported against exact .sec source ranges with the function,
operation, dialect and target where applicable, keeping the MLIR diagnostic and
adding Sec boundary context, with related provenance preserved through
translation and optimization.

§ 34(2) Invalid IR introduced by a compiler transformation is an internal compiler
failure, distinct from an author error or an unsupported capability. The ordinary
registry, protocols and severity model apply; no second diagnostic system, silent
fallback or inspection of generated temporary files is needed.

---

## § 35. Regular expression pattern diagnostics

§ 35(1) Invalid regular-expression patterns are reported at the precise source
range of the offending pattern text, mapped through the Sec string literal where
possible, with related locations for duplicate or conflicting constructs. The
categories, spans and related positions are defined by `rules/library/regex.md`
§§ 12.1–12.6. A resource limit, cancellation or evaluator failure is never
reported as a pattern mismatch or a contract violation.

---

## § 36. Direct LLVM IR diagnostics

§ 36(1) Errors in a direct LLVM IR payload or its declarations, including LLVM
parse and verification errors, are reported against the exact `.sec` source range
inside the payload or on the boundary section concerned, with the selected target
and toolchain, and keep the LLVM message with Sec boundary context
(`rules/platform/inline_assembly.md` §§ 159.10, 159.12). Invalid IR introduced by
the compiler is an internal compiler failure.
