# MD-045 — Callable and External Stack Contract Producers

- **Status:** Owner-approved design; normative correction for integration
- **Created:** 2026-12-08
- **Last updated:** 2026-12-08
- **Document revision:** 1.0
- **Sec language version:** 0.1 (also applicable to 0.1.1)
- **Decision:** MD-045 — callable-and-external-stack-contract-producers
- **Repository baseline reviewed:** `bba0a494a3af87c79e5e4038af0107d0371968d5`
- **Depends on:** MD-021, MD-044, MD-053; preserves MD-059 and MD-138
- **Primary rulebooks:** `rules/analysis/stack_analysis.md`, `rules/analysis/call_graph.md`, `rules/analysis/closure_analysis.md`, `rules/platform/ffi.md`
- **Additional owning rulebooks:** `rules/foundations/attributes.md`, `rules/foundations/grammar.md`, `rules/declarations/functions.md`, `rules/declarations/interfaces.md`, `rules/projects/projects.md`, `rules/platform/platform_model.md`, `rules/analysis/effect_analysis.md`, `rules/compiler/incremental_compilation.md`, `rules/tooling/diagnostics.md`
- **Primary implementation governance:** `sema.stack-analysis`, `analysis.call-graph`, `sema.closure-analysis`, `frontend.attributes-v2`, `frontend.ffi-v2`, `tooling.project-targets-and-configuration`

This correction resolves the source and metadata producers missing in MD-045. It does not claim that those producers or final machine-frame verification are implemented. The existing immutable fact consumers remain the semantic integration boundary.

## § 1. Contract model and scope

**§ 1(1)** A stack requirement is a fact about execution. A stack budget is an independently imposed resource limit (MD-044). A callable stack guarantee is a declared upper bound on the requirement of an invocation. Neither a guarantee nor a budget allocates, reserves, switches, or provisions physical stack storage.

**§ 1(2)** Two independent guarantees are introduced: `@stackBound`, a finite upper bound at one authoritative measurement level, and `@noReentry`, an exclusion of reentry across an invocation boundary into an already active caller-side frame chain. They extend callable contracts as defined by `call_graph.md` §§ 47–49, 80; they do not replace signature, ownership, borrow, ABI, safety, effect, or execution-requirement contracts.

**§ 1(3)** A declaration is a proof obligation for Sec implementations, a requirement on every permitted implementation of an abstract callable, or an explicitly trusted claim for an authorized foreign implementation. A declaration alone is never a compiler-produced proof. Verified facts and trusted assumptions must remain distinguishable throughout analysis, metadata export, lowering, and tooling.

**§ 1(4)** A guarantee may be used only for the appropriate canonical callable, physical execution relationship, measurement level, and compatible CompilationPlan. No implicit guarantee is inferred from a missing annotation, a library name, a target architecture, or an unsafe marker.

**§ 1(5)** The correction introduces a general external analysis-contract envelope but defines only the stack and reentry payloads needed by MD-045. Callback-specific trusted facts (MD-078), other foreign effects, general package management, new physical execution models, and runtime stack provisioning are not decided here.

## § 2. Source spelling and attachment

**§ 2(1)** `@stackBound` uses the existing named-argument attribute grammar (`attributes.md` §§ 6–8). The required named argument `bytes` is a plan-time compile-time integer expression that evaluates to an exact nonnegative number of bytes. The optional named argument `measurement` is a plan-time compile-time string expression with exactly the value `"machine"` or `"semantic"`. Omission means `"machine"`. Positional arguments, missing `bytes`, extra arguments, duplicate argument names, negative values, nonintegral values, and invalid measurement strings are rejected. No implicit conversion, rounding, saturation or host-width truncation is permitted. Zero is a finite zero-byte guarantee.

```sec
@stackBound(bytes: 512, measurement: "semantic")
@stackBound(bytes: 1024, measurement: "machine")
@noReentry
fn Calculate(value: int) int {
    return value
}
```

**§ 2(2)** `@noReentry` takes no arguments; its canonical spelling is `@noReentry`. The absence of this attribute is not a guarantee of reentry, nor a guarantee of its absence. It imposes no numerical stack limit. The presence of `@stackBound` does not imply `@noReentry`.

**§ 2(3)** The allowed attachment sites for these two attributes are ordinary named functions, named methods, individual interface method requirements, named function-type declarations, and otherwise legal extern function declarations. Each attribute occupies its own preceding line and attaches to exactly the following declaration. Existing target selection and activity rules apply before proof activation. The attributes are not authorized on an entire interface, `impl`, property, accessor, generic parameter, binding, field, or inline anonymous function-type expression; direct lambda-expression attachment is not introduced. A closure may satisfy a named function-type contract through proof of its invocation. Existing independently authorized attribute placements (including MD-030) remain unchanged.

**§ 2(4)** A named function type carries the guarantees of invocation through that type, not of constructing, copying, moving, storing, or independently destroying the function value. The canonical form is:

```sec
@stackBound(bytes: 1024)
@noReentry
type Calculator fn(int) int

@noAlloc
@noPanic
@noBlock
type Callback fn() void
```

The named-type placement is also authorized for `@noAlloc`, `@noPanic`, and `@noBlock`, with their existing meanings. No inline attribute placement is introduced: `type Calculator @noReentry fn(int) int` and an attributed anonymous parameter type are invalid. No permission is added for `@isr`, `@interrupt`, `@interruptSafe`, or arbitrary attributes on function types. This is the explicit limited extension of `attributes.md` § 68(4), (7) and the corresponding MD-053 exclusions.

**§ 2(5)** Repetition of `@stackBound` is an explicit exception to `attributes.md` § 72(1): at most one declaration per normalized measurement level is permitted in an attachment set. Thus `@stackBound(bytes: 100)` and `@stackBound(bytes: 200, measurement: "machine")` together are invalid, whereas one semantic and one machine bound are valid. Duplicate `@noReentry` remains invalid. Ordering has no semantic significance; the formatter preserves ordinary attribute attachment and emits one attribute per line for the new forms.

**§ 2(6)** These guarantees participate in the callable contract of the resolved declaration or specialization; they do not become an overload discriminator, change nominal type identity rules, create a new callable representation, or authorize an otherwise invalid assignment, coercion, receiver mode, ABI, or invocation. Existing `require(...)` execution requirements in Sec 0.1.1 remain independent; none is erased or satisfied by a stack/effect guarantee.

## § 3. Meaning and verification of stack guarantees

**§ 3(1)** `@stackBound` limits the transitive maximum of simultaneously live storage attributable to the invocation on its physical stack, as defined in `stack_analysis.md` §§ 5, 10–12. It includes the callable's own materialized frame, reachable synchronous callees and recursive frames, materialized temporaries, applicable return storage, cleanup and destruction, `defer`, error and panic paths, and at machine level all attributable final ABI, backend and runtime frame costs. The bound is not an own-frame-only bound. No `@stackFrameBound` is introduced.

**§ 3(2)** Canonical frame ownership determines which invocation owns each contribution. Caller-owned outgoing argument areas, return areas and live caller frames are accounted for in the caller, not charged a second time to a callee's guarantee. Independently allocated physical stacks are analyzed separately under the applicable execution model; a task or interrupt sharing the current physical stack is not silently treated as independent. Sequential or mutually exclusive paths compose by maximum, simultaneously active frames by the existing sound composition rules. A declared limit does not authorize an unsound simplification of physical stack composition.

**§ 3(3)** Semantic and machine guarantees are independent. Each applicable declared level is proved against the corresponding canonical requirement, with compatible plan facts (`stack_analysis.md` §§ 5, 8, 61). No semantic result, even if exact, proves a machine guarantee; an excessive semantic upper bound is not conclusive evidence against a machine guarantee. Final machine verification must include final frame construction. A check-only operation that lacks final machine facts must not claim that the machine obligation is discharged.

**§ 3(4)** A finite exact requirement or a sound finite upper bound not greater than the declaration satisfies it. An exact excess is a violation; an excessive upper bound or `Unknown` fails to establish the required proof, without proving inevitable overflow; `Unbounded` cannot satisfy a finite bound. A successful artifact must not be published with an applicable undischarged guarantee. Optional reporting settings cannot disable required verification. These proof classifications follow `stack_analysis.md` §§ 59–62 and MD-044.

**§ 3(5)** Every active declaration or specialization must meet its guarantee for the selected CompilationPlan. Source declarations may vary through already defined target-selection mechanisms. There is no implicit platform-specific relaxation of a guarantee. A change of architecture, ABI, optimization, selected runtime, linked implementation, relevant compiler schema, or other relevant plan dependency requires revalidation unless the existing proof compatibility rules establish safe reuse.

**§ 3(6)** A Sec function's declaration may not justify its own proof, directly or transitively. A recursive SCC must be solved by canonical recursion and stack analysis with sound depth/frame evidence; substituting the promised limit for an unknown recursive demand is invalid. Mutually dependent declarations are obligations, not a set of mutually supporting axioms. The same principle applies to conformance and to exported/imported callable contracts.

## § 4. Reentry

**§ 4(1)** `@noReentry` excludes reentrant execution across the covered callable/foreign boundary into the already active caller-side chain, including callbacks or other indirect routes capable of reactivating such frames. The guarantee must cover all permitted reachable paths, including failure and cleanup paths. A missing fact about an open callback or foreign boundary is not proof of exclusion.

**§ 4(2)** `@noReentry` is not a universal prohibition of recursion. Ordinary recursion that remains within the analyzed invocation, including a fully analyzed recursive SCC, is permitted where the applicable recursion policy permits it and any finite stack obligation is proved. A path capable of reentering the pre-existing caller-side chain must not be relabeled as ordinary recursion merely to satisfy the guarantee. The exclusion may be used only for the boundary and caller relationship actually covered by the proof.

**§ 4(3)** A Sec implementation proves the exclusion using the canonical call graph, including permitted target sets, callback contracts, and transitive reentry facts. A foreign claim requires the trust and compatibility rules of §§ 6–8. Closed, completely modeled reentry edges participate in ordinary recursion analysis; `@noReentry` may exclude only edges that the verified or authorized contract genuinely excludes (`call_graph.md` § 80; `stack_analysis.md` § 32).

**§ 4(4)** A bound and a no-reentry fact are recorded independently; a no-reentry-only declaration must not fabricate a zero-byte bound. A finite bound alone does not close an open target set or exclude reentry. Existing open/external stack composition currently requires both a usable finite bound and a usable no-reentry fact; retain its conservative `Unknown` behavior where reentry is not otherwise fully modeled and proved. This correction does not introduce a new algorithm for arbitrary reentrant external SCCs. A missing guarantee is not a language error in a context that requires neither guarantee, subject to existing recursion and safety policy.

## § 5. Abstract callables, conformance, and module boundaries

**§ 5(1)** The following is a callable member requirement, not a proof of a body:

```sec
interface Calculator {
    @stackBound(bytes: 1024, measurement: "machine")
    @noReentry
    fn Calculate(value: int) int
}
```

Every conforming implementation must prove the requirements for all applicable specializations and plans. Repeating the annotations on an implementation is not mandatory if conformance proves the required guarantees. Stronger proved guarantees are permitted; for the same level, a lower maximum is stronger. An unrelated measurement level never satisfies a bound. Existing interface inheritance, receiver and method-identity rules are preserved; an inherited requirement cannot be weakened or silently dropped. This extends MD-053 and `interfaces.md` §§ 2, 5–7.

**§ 5(2)** A named function-type contract is enforced at every otherwise legal value introduction or conversion, including function values, closures, assignments, arguments, returns, generic substitutions, and imported values. The actual callable must satisfy all required guarantees and all existing type/capability/ownership/ABI constraints. The target contract cannot be established by a cast, unsafe context, inferred name, or a declaration without proof. A capturing closure's invocation cost includes its attributable invocation/environment access costs; allocation at construction and independent destruction outside invocation do not belong to this guarantee.

**§ 5(3)** Contract strength is checked componentwise: required finite bounds must be proved at the same levels with maxima no greater than the required maxima; required no-reentry and effect guarantees must hold. An otherwise permitted conversion to a weaker callable contract may forget guarantees at that boundary, but never strengthen them without evidence. A plain function type carries no new *declared* guarantee merely because a particular target is known. Local analysis may use a sound closed-target summary independently. Named-type conversion and nominal compatibility remain governed by existing type rules; this correction adds a necessary behavioral check, not an unrestricted conversion rule.

**§ 5(4)** Calls through interfaces, generic interface constraints, named function types, and other open callable contracts use normalized guarantees attached to canonical `CallableContractID` values. A closed target set may use actual verified summaries; an open set must also cover every additional target permitted by its contract. Known targets do not close an otherwise open set. Missing or unusable facts remain conservative; known target evidence is retained for explanations. All implementations admitted to an exported contract must satisfy it.

**§ 5(5)** Separately compiled Sec metadata exports the normalized public declaration, the proof result/classification, authoritative measurement level, callable and specialization identity, plan/model/dependency fingerprints, and complete transitive trust provenance. The importer independently establishes compatibility using current expected identities and fingerprints; an incompatible, incomplete, untrusted or stale record is not a valid proof. An inferred implementation summary is not automatically a stable public guarantee (`effect_analysis.md` § 12). No new independent binary module format is specified: extend the owning versioned compiler metadata and stack-summary archive schemas rather than bypassing them.

**§ 5(6)** A verified result depending on authorized foreign or compiler-trusted facts retains every such dependency. A verification is conditional on those assumptions and must not be reported as an unconditional source proof. Cyclic proof dependencies are accepted only after independent discharge by the canonical analysis; importing a summary cannot break an unresolved proof cycle merely by changing its representation. Incremental and separate compilation must remain equivalent to a sound cold build under the same plan and trust policy.

## § 6. Foreign, runtime, and platform producer authority

**§ 6(1)** Existing FFI declaration syntax carries the same attributes; `ffi.md` § 42 distinguishes compiler-verified Sec guarantees from trusted foreign declarations. For example:

```sec
@stackBound(bytes: 2048, measurement: "machine")
@noReentry
unsafe extern "C" fn ProcessData() void
```

The `unsafe` marker retains its existing caller-obligation meaning. It is not proof, package authorization, or a prerequisite invented by MD-045 for otherwise legal ordinary extern declarations. No new foreign attribute spelling is introduced.

**§ 6(2)** A foreign source declaration is the authoritative statement of the claimed guarantees. Matching metadata attests to that exact normalized declaration and binds the claims to the native implementation, versions, target/ABI and provenance. Metadata may not add, replace, or strengthen a foreign source guarantee. Both must match before the fact is published to analysis. A textual annotation alone is not sufficient. Neither a selected C ABI binding environment nor a native library import automatically authorizes stack claims.

**§ 6(3)** Compiler-generated runtime operations and platform operations with no corresponding Sec declaration may have their complete stack/reentry claims supplied by their owning runtime/platform definitions, with a unique canonical operation identity. For a runtime/platform helper with a source declaration, use the declaration as the authoritative claim and bind metadata to it; never maintain competing numerical authorities. A project may choose an eligible custom runtime under the existing platform rules but may not override its analysis facts using `[analysis.stack]` or other project policy. Runtime and platform facts obey the same compatibility and provenance discipline as foreign facts.

**§ 6(4)** Provenance is classified as `Verified` (derived by compiler verification), `CompilerTrusted` (from an explicitly trusted compiler/runtime/platform definition), or `ExternalTrusted` (from an explicitly authorized external contract source). These classifications describe evidence origin, not severity, visibility or ownership. A result can carry multiple origins through its dependency set. External metadata cannot declare itself `Verified` or `CompilerTrusted`, and compiler distribution or platform selection alone does not elevate an arbitrary user-provided package to compiler trust. Trust is established by the owning resolver and compiler trust configuration, not by an input string.

**§ 6(5)** An external contract is valid only for a canonical linked implementation and all possible implementations selected at execution. The binding-package version is distinct from the native library/runtime version. An explicitly attested version interval may cover multiple native versions, but the provider must warrant the claims for every permitted version and relevant implementation in that interval. Version compatibility is not evidence that a specific build, vendor fork, interposed symbol or replacement implementation satisfies the claim. Exact identity or an attested implementation family must be established.

**§ 6(6)** A hard proof using a dynamically linked guarantee requires an established constraint on all implementations that can actually be loaded, including symbol resolution and substitution, under the execution/deployment contract. Merely checking the currently installed library at compile time is insufficient. If allowed future replacement, interposition or deployment behavior is not covered, the guarantee is unavailable; a successful hard-budget or declared-bound proof may not rely on it. Sec introduces no runtime loader enforcement mechanism in this correction. Static linking or an independently established deployment constraint may supply the necessary fact. The guarantee is not automatically extended to later versions.

## § 7. External analysis-contract metadata, schema 1

**§ 7(1)** A contract package has one authoritative `analysis-contracts.toml` at its package root. The active binding/runtime/platform/package resolver discovers eligible descriptors through explicitly selected dependencies or registered definition sources, not arbitrary host-directory search. Import or discovery is not authorization. The resolved package instance is identified by its canonical package ID, exact version, and normalized content fingerprint. No package fetching, dependency solver, or general package-manager behavior is introduced (`projects.md` § 46).

**§ 7(2)** The common envelope below defines a foreign-source attestation. Angle-bracket placeholders are illustrative values generated by the compiler tooling; they are not valid canonical identities or fingerprints in a real file.

```toml
schema_version = 1

[package]
id = "vendor.crypto-bindings"
version = "1.2.0"

[[contracts]]
kind = "foreign"
id = "<compiler-generated-contract-id>"
library = "libcrypto"
library_versions = ">=3.0, <4.0"
os = "linux"
arch = "amd64"
abi = "gnu"
contract_fingerprint = "<compiler-generated-declaration-contract-fingerprint>"
provenance = "vendor-verified-stack-analysis"
```

**§ 7(3)** Required envelope fields and their domains:

| Field | Meaning |
| --- | --- |
| `schema_version` | TOML integer; exactly `1`. |
| `package.id` | Canonical nonempty, case-sensitive package identity from the owning resolver. |
| `package.version` | Exact package version, `MAJOR.MINOR.PATCH`, as in MD-021 § 8.4(1). |
| `contracts` | Zero or more TOML array-of-table records; an empty package supplies no facts. |
| `contracts[].kind` | `"foreign"`, `"runtime"` or `"platform"`; selects the owner and identity namespace. |
| `contracts[].id` | Canonical compiler-generated identity, not a display name or a raw address. |
| `contracts[].library` | Canonical native library or runtime/platform implementation-component identity; must resolve to the actual covered implementation. |
| `contracts[].library_versions` | Required explicit nonempty native version constraint; MD-021 § 8.4 comparator/conjunction grammar and numeric `MAJOR.MINOR[.PATCH]` normalization. Exact versions use `=`; no implicit `latest`, wildcard, unbounded-by-omission or host fallback. |
| `contracts[].os`, `.arch`, `.abi` | Required canonical resolved platform selectors; equality after existing target normalization. Freestanding values use the target registry's canonical identities. |
| `contracts[].contract_fingerprint` | Required on source-backed records; canonical fingerprint of the exact normalized declaration and guarantee set. Forbidden on records with no source declaration. |
| `contracts[].provenance` | Nonempty evidence reference identifying the provider's attestation/report or owning verified definition, not an authorization token or self-asserted trust classification. |

**§ 7(4)** Where an operation has no source declaration, the record additionally supplies its claims, as in the following illustrative runtime record within its owning package:

```toml
[[contracts]]
kind = "runtime"
id = "<compiler-generated-runtime-operation-id>"
library = "sec.runtime"
library_versions = "=1.2.0"
os = "linux"
arch = "amd64"
abi = "gnu"
provenance = "runtime-frame-verification-report"
no_reentry = true

[contracts.stack]
semantic = 128
machine = 256
```

`no_reentry` is optional Boolean, with omission or `false` supplying no exclusion guarantee. `stack` is an optional table containing at most `semantic` and `machine`; each present value is a nonnegative TOML integer byte count. Zero is finite. At least one affirmative guarantee (a stack entry or `no_reentry = true`) is required for a claim-producing record. A source-backed record must not contain `no_reentry` or `stack`; the source is authoritative. A record without a declaration is permitted only for a canonical runtime/platform operation owned by the selected definition, never as an alternative FFI declaration mechanism. TOML signed-integer representability bounds this serialization; the compiler's internal byte model remains nonnegative and arbitrary precision. Reject rather than truncate values outside the supported serialized domain.

**§ 7(5)** The resolver must distinguish source-backed and source-less runtime/platform identities from their canonical registry declarations, not from the presence of a user-supplied field. Source-backed records must resolve to a declared guarantee set; source-less records must resolve to a defined canonical operation and its actual implementation. The compiler-generated foreign contract ID binds module, full normalized signature (including generic specialization where applicable), foreign symbol, ABI, native library identity, and contract-package identity. Runtime/platform IDs bind the owner, operation and implementation identity. The declaration fingerprint additionally binds normalized guarantee values and relevant declaration semantics. Neither ID is manually assembled by users; a changed declaration, symbol, ABI or implementation cannot accidentally reuse a prior attestation.

**§ 7(6)** Selection validates the record's canonical identity, source fingerprint where applicable, actual library/component, attested version coverage, target selectors, runtime and ABI facts, and relevant plan dependencies. Exact os/arch/abi agreement is necessary but not sufficient. Every other dependency affecting a claim (including backend, runtime configuration, link resolution, or target capabilities) must be covered by the provider's attestation and independently resolved compatibility evidence. An absent dependency fact is not a wildcard. An attestation covering a narrower configuration than the apparent selector tuple is unusable outside that established coverage; the compiler must not infer applicability from prose in `provenance`.

**§ 7(7)** For schema 1, use canonical owning-definition and resolver compatibility facts to establish these additional dependencies; do not introduce implicit selectors or arbitrary executable validation hooks. On publication, attach the exact frozen CompilationPlan identity and relevant dependency fingerprints to every normalized fact, including the selected package version and fingerprint, actual library/runtime identity and verified version coverage, declaration fingerprint or operation identity, and transitive evidence dependencies. A package author does not hard-code a raw CompilationPlan hash in portable TOML. Where the existing resolver cannot establish required coverage, no fact is published.

**§ 7(8)** Unknown schema versions, unknown semantic fields, invalid types, malformed or unsupported version constraints, invalid identities, duplicate records with identical selector identity, conflicting declarations, and ambiguous compatible records are rejected. Multiple records for one contract may describe distinct non-overlapping implementation/target scopes. If more than one eligible record matches the selected implementation and plan, fail closed; no ordering, highest version, last-wins, or silently chosen stronger bound resolves ambiguity. A known record for another platform or native version is simply not applicable. A missing compatible record yields no trusted guarantee. Invalid selected input cannot be treated as a valid empty package.

**§ 7(9)** The canonical semantic fingerprint covers all normalized fields affecting claim meaning, identity, scope, provenance and compatibility, plus the bound source claim or source-less operation facts. It excludes TOML table order, whitespace, comments, display-only paths and file timestamps. The versioned import schema and applicable compiler model versions participate in compatibility. File-byte digests for safe editing are separate. Changes invalidate dependent trust and proof facts; a frozen plan cannot be silently retargeted to a changed package.

## § 8. Project authorization and precedence

**§ 8(1)** External package authorization is explicit and non-transitive. The default authorized external package set is empty. The project expresses authorization in its TOML manifest using the following tables, in increasing precedence consistent with MD-044 and `projects.md` § 25:

```toml
[analysis.trust]
external_contracts = ["vendor.crypto-bindings"]

[profile.release.trust]
external_contracts = ["vendor.crypto-bindings"]

[variant.board-m4.trust]
external_contracts = ["vendor.hardware-bindings"]

[target.controller.trust]
external_contracts = ["vendor.hardware-bindings"]

[target.controller.variant.board-m4.trust]
external_contracts = []
```

The profile is a build-option profile, not a target-profile family. The final example explicitly authorizes no external packages for that Target/Variant combination.

**§ 8(2)** Schema 1 permits only `external_contracts` in these trust tables. The value is an array of unique nonempty canonical package ID strings, not filenames, URLs, paths, wildcards, versions or arbitrary policy expressions. An omitted field inherits the previous list; a present list replaces it completely, including an empty list. No implicit union or transitive grant is allowed. The selected scope and source locations are retained. The list identifies trusted providers; the existing resolver independently selects the precise compatible version and fingerprint. A new resolved package version requires fresh validation and proof compatibility, even if its provider ID remains authorized.

**§ 8(3)** The selected scope must refer to declared valid project identities. All table syntax and value domains are checked; only selected scopes activate authorization and compatibility checks. An explicitly authorized ID must resolve unambiguously to an eligible package identity in the selected plan; an absent or ambiguous selected package is a configuration error, not permission to guess a provider. A package may contain records irrelevant to the current plan; authorization alone does not activate or prove those claims. CompilerTrusted definitions already authorized by the compiler's owning trust model do not require project entries.

**§ 8(4)** An ordinary import, transitive dependency, library version match, `unsafe` context, or declaration attribute cannot grant authority. An unauthorized external guarantee is unavailable to proof consumers. Mere existence of an unauthorized optional descriptor need not invalidate an otherwise valid program; a required proof that depends on it fails with an explanation. Invalid explicit trust configuration is diagnosed as configuration validation independently of proof satisfaction. This amendment introduces no CLI override or implicit environment-variable authorization.

**§ 8(5)** Freeze the normalized effective authorization set, selected package identities, exact versions and fingerprints, and applicable compatibility facts in or against the immutable CompilationPlan using the owning project/platform resolution model. Trust facts must be available before publishing dependent analysis proofs. If declaration normalization requires Sema, bind its verified fingerprint in a plan-qualified analysis snapshot without mutating the frozen plan. A trust-policy change invalidates every dependent proof/summary; unaffected independent analysis may be reused only under existing compatibility rules. Provenance survives scope merging and is available for diagnostics and inspection.

## § 9. Normalized compiler facts and publication

**§ 9(1)** Reuse the canonical callable contract and stack-bound representations. Conceptually, a normalized claim has canonical subject identity, zero or more finite level-specific bounds, independent reentry fact, exact plan identity, proof classification, evidence/provenance, and dependency fingerprints. Source obligations and trusted attestations are separate from accepted facts. The representation may be extended internally without changing the user-visible contract. Do not introduce parallel call-graph, frame-layout or recursion models.

**§ 9(2)** For an open callable, publish only the guarantees valid for all permitted targets, under canonical `CallableContractID`, measurement level and CompilationPlan. For an external invocation, derive the site fact from the validated declaration/operation contract and bind it to canonical `CallSiteID`, caller `CallableID`, resolved target `CallableID`, kind and plan. For an explicit runtime effect, bind to the canonical caller, concrete effect/operation identity, site identity and plan. A runtime panic-path guarantee must not be used as the body bound of an opaque callback or unknown callee.

**§ 9(3)** External invocation contracts cover the whole boundary contribution on the caller's physical stack, including attributable ABI/call overhead, cleanup and panic behavior at the stated level. Canonical frame ownership prevents double-counting caller-owned storage. Where a source claim does not itself include a site-specific boundary overhead, the producer must establish and compose that additional cost before publishing the whole-call fact. An unavailable required cost makes the whole-call bound unavailable. Independently scheduled physical stack domains remain distinct.

**§ 9(4)** The current consumers `internal/sema/stack_callable_contracts.go` and `internal/sema/stack_external_contracts.go` accept plan-qualified finite/no-reentry facts and preserve conservative unknown behavior. Extend producers and provenance representation as needed; recording a value through `RecordCall` or an equivalent API is not independent verification. Validate all identities, scope, proof/trust dependencies and classifications before publication. Conflicting facts must be resolved by their owning authority or rejected; do not rely on map insertion order. Unavailable or incompatible records never supply fabricated zero, unbounded-as-finite, or stronger proof facts.

**§ 9(5)** Preserve independent per-level bounds and no-reentry evidence through Semantic IR, lowering, metadata and reporting. Machine guarantees must be revalidated against final backend frames and linked/runtime facts as applicable. Optimizations, wrappers, specialization, ABI adaptation and generated cleanup must not invalidate an exported guarantee without revalidation. A compiler pipeline without the required producers or final verification cannot publish a successful artifact claiming compliance.

## § 10. Diagnostics and tooling

**§ 10(1)** Use the existing diagnostic registry and `diagnostics.md` §§ 5(3), 5(14)–(15), 9. Invalid source attributes, unsatisfied callable obligations, invalid conformance/conversion and failed reentry proofs are mandatory language/analysis diagnostics (`S`, or `P` for a grammatical failure). Invalid metadata/schema, incompatible explicitly selected configuration, malformed trust lists and ambiguous selected providers belong to `C`. A valid configuration with insufficient evidence to prove an active source guarantee or budget is an analysis failure, not a configuration failure. Do not renumber any existing published IDs or duplicate equivalent rules. Allocate new identities through the central registry only after checking active and retired IDs.

**§ 10(2)** MD-044's `S1121`–`S1123` retain their existing physical-domain budget meanings. Callable guarantee failures must identify the callable obligation and distinguish exact excess, insufficient proof (including excessive upper bound), and proven unbounded demand; reuse an existing diagnostic only if its programmer-visible rule already covers that obligation, otherwise allocate a distinct semantic identity. A failed required no-reentry proof identifies the relevant boundary or unknown reentry path. Avoid redundant secondary failures after an invalid upstream source/configuration fact.

**§ 10(3)** Diagnostic and inspection output identifies the applicable declaration or operation, measurement, bound, observed proof classification, plan/Variant, relevant call path or uncertainty boundary, and evidence source. For external claims, expose the package identity/version, covered implementation/versions and the missing or rejected compatibility/authorization condition. Trusted assumptions must be distinguishable from compiler verification, including transitive dependencies. No claim of actual overflow follows from `Unknown` or a too-large upper bound.

**§ 10(4)** The `sec` toolchain must supply generation and validation of the contract metadata envelope from resolved declarations/operation identities, using the existing canonical CLI ownership and structured diagnostic/reporting conventions. Generation derives IDs and declaration fingerprints; an incomplete template is a draft and never usable evidence. The author supplies the library/version coverage and attestation details, and source-less claims where applicable. Generation never fabricates proof, automatically grants trust, or silently edits project authorization. Validation must check schema, identity, compatibility and trust against an explicitly selected plan without requiring execution of foreign code. The exact CLI command spelling is to be registered through the owning CLI rules; no undocumented switch is authorized here.

**§ 10(5)** LSP/inspection may show declared, inferred, verified and trusted guarantees separately and explain absent proof facts. Optional tooling depth cannot waive a mandatory compilation obligation. Tooling must not advertise unimplemented metadata producers or machine verification as supported.

## § 11. Normative integration and implementation governance

**§ 11(1)** Integrate this correction under `rules/corrections/applied/` using the repository's existing applied-correction naming convention. Extend the owning rulebooks with stable appended paragraphs or named amendments and precise references to this correction; do not renumber existing sections. Update headers (revision, date, and baseline as appropriate) without rewriting unrelated normative history. In particular:

| Owning rulebook | Existing integration anchors and required change |
| --- | --- |
| `rules/foundations/attributes.md` | §§ 6–9, 68(4), 68(7), 72(1): new attribute definitions, permitted declaration sites, explicit named callable-type exception, repeat-by-level exception. |
| `rules/foundations/grammar.md` | Existing attributed declaration grammar, § 27(7) interface requirements, § 101 function type: extend member whitelist and named type attachment; do not add inline type attributes or change the execution clause of § 101A. |
| `rules/declarations/functions.md` | §§ 24–25: callable conformance and guarantee compatibility, preserving MD-138. |
| `rules/declarations/interfaces.md` | §§ 2, 5–7: extend MD-053 method requirements with independent stack/reentry obligations and proof rules; expressly supersede only the conflicting whitelist/exclusion text. |
| `rules/analysis/stack_analysis.md` | §§ 5, 8, 10–12, 30–33, 59–62 and diagnostic/test amendments: producer and verification rules; preserve MD-044 domain budgets. |
| `rules/analysis/call_graph.md` | §§ 47–49, 80: normalized guarantee identity, reentry meaning and proof-dependent use. |
| `rules/analysis/closure_analysis.md` | §§ 20, 52: propagate checked named callable contracts; no inferred guarantee from plain function type. |
| `rules/analysis/effect_analysis.md` | §§ 12, 65–66: named callable effect attachment and trusted provenance; no general new foreign-effect format is defined. |
| `rules/platform/ffi.md` | §§ 3, 25, 41–43, 56: external attestation and trust; preserve MD-021 identity rules, MD-059 callback obligations and no-unwind boundary. |
| `rules/platform/platform_model.md` | § 23 and existing plan freeze rules: owner/plan/dependency identities, immutable trust/compatibility facts. |
| `rules/projects/projects.md` | §§ 6, 23, 25, 46 and MD-044 amendment: trust schema, scope resolution, authorization vs dependency selection. |
| `rules/compiler/incremental_compilation.md` | Existing dependency, fingerprint and imported-result compatibility rules: include trust/attestation and proof dependencies. |
| `rules/tooling/diagnostics.md` | §§ 5, 6, 9 and registry: configuration vs failed guarantee, stable identities, structured evidence. |

**§ 11(2)** Reconcile existing governance fragments in place, rather than replacing `implementation-status.yaml` or inventing duplicate owners. Verified baseline owners include:

| Fragment | Existing owner(s) |
| --- | --- |
| `governance/analysis.yaml` | `sema.stack-analysis`, `analysis.call-graph`, `sema.closure-analysis` |
| `governance/attributes.yaml` | `frontend.attributes-v2` |
| `governance/declarations.yaml` | `frontend.functions-v2`, `frontend.interfaces` |
| `governance/parser.yaml` | `frontend.grammar-conformance` |
| `governance/ffi.yaml` | `frontend.ffi-v2` |
| `governance/tooling_projects.yaml` | `tooling.project-targets-and-configuration` |
| `governance/platform.yaml` | `compiler.platform-model`, `platform.target-profiles` |
| `governance/errors_diagnostics.yaml` | `errors.diagnostics` |

Attach further implementation work to the existing incremental compilation, metadata, CLI, formatter and lowering owners after inspecting the current governance index. Add actual source/test references as they are implemented and retain existing partial status wherever obligations remain. The implementation sequence should first establish attribute/contract normalization, interface and callable conformance, trust/schema resolution, then evidence producers, persistence, final machine validation and tooling. Existing consumers can be reused independently; do not weaken their conservative fallback to make an incomplete producer appear implemented.

**§ 11(3)** MD-045 can be closed as a missing *design decision* once the accepted correction is integrated and references are synchronized under the repository's existing closure convention. It must not be represented as complete implementation. MD-078 remains independent; a stack/reentry attestation supplies none of its callback lifetime, argument-validity, retention, affinity or ownership facts. The previously accepted MD-044 and C namespace corrections remain authoritative.

## § 12. Required conformance intentions

**§ 12(1)** The following are required positive and negative test intentions. Source-level, metadata, producer/consumer, and end-to-end tests may be separate. Tests depending on unavailable final frames must use explicit verified fixtures until the real pipeline supports the corresponding proof, and must not claim end-to-end completion based on a fixture alone.

| ID | Case | Expected result |
| --- | --- | --- |
| T01 | `@stackBound(bytes: 1024)` on named function | Machine obligation. |
| T02 | Explicit semantic and machine attributes | Both independently active. |
| T03 | Omitted measurement plus explicit machine attribute | Duplicate level rejected. |
| T04 | Negative, floating, missing, or invalid `bytes` | Rejected; no truncated bound. |
| T05 | `bytes: 0` | Finite zero; no absent-limit interpretation. |
| T06 | Invalid measurement or extra/duplicate named argument | Rejected. |
| T07 | `@noReentry` alone | Reentry obligation; no fabricated finite bound. |
| T08 | Duplicate `@noReentry` or an argument | Rejected. |
| T09 | Named function type with preceding guarantee attributes | Accepted syntax; invocation obligations. |
| T10 | Named function type with preceding `@noAlloc`, `@noPanic`, `@noBlock` | Existing effects enforced on invocation. |
| T11 | Inline type attribute, whole-interface/impl, or field placement | Rejected. |
| T12 | Unsupported attribute on named callable type | Rejected. |
| T13 | Otherwise legal method/interface requirement with both attributes | Contract normalized. |
| T14 | Contract differs only by bound or attribute order | Not a new overload discriminator; equivalent normalization for order. |
| T15 | Exact demand equal to bound | Satisfied. |
| T16 | Finite verified upper bound below bound | Satisfied. |
| T17 | Exact demand above bound | Proven excess. |
| T18 | Upper bound above limit or unknown demand | Required proof unavailable, not proven overflow. |
| T19 | Proven unbounded demand with finite guarantee | Rejected. |
| T20 | Semantic proof supplied for machine obligation | No satisfaction. |
| T21 | Semantic estimate excessive, final machine proof valid | Machine obligation satisfied independently. |
| T22 | Final spills/ABI make earlier machine estimate inadequate | Final verification fails; no successful artifact. |
| T23 | Sequential versus nested callees | Maximum versus simultaneously live frame composition. |
| T24 | Cleanup, panic, defer or destruction increases maximum | Included. |
| T25 | Caller-owned outgoing area counted in caller | No duplicate charge in callee contribution. |
| T26 | Shared stack vs independently allocated thread stack | Correct physical-domain composition. |
| T27 | Bounded internal recursion with verified no-reentry | Permitted under applicable recursion policy. |
| T28 | Self/mutual recursive promised bound used as proof | Rejected; no circular discharge. |
| T29 | Callback path into active caller chain | No-reentry obligation fails unless soundly excluded. |
| T30 | Unknown callback reentry with finite bound | No fabricated non-reentrant open/external contribution. |
| T31 | Interface implementation satisfies requirement without repeating annotations | Accepted conformance. |
| T32 | Implementation has a stronger same-level bound | Accepted. |
| T33 | Implementation has only wrong-level proof or weaker guarantee | Conformance rejected. |
| T34 | Capturing closure assigned to named callable type | Accepted only with invocation proof and ordinary type compatibility. |
| T35 | Conversion/cast attempts to strengthen unproved contract | Rejected. |
| T36 | Valid weakening to plain callable type | Declared guarantees no longer available through that contract; closed-target analysis remains possible. |
| T37 | Known targets plus open contract | Must include all allowed unknown targets; retain known evidence. |
| T38 | `unsafe extern` and ordinary legal extern with matching attributes | Same attestation/trust obligations; unsafe status unchanged. |
| T39 | Foreign annotation without compatible metadata | No accepted trusted guarantee. |
| T40 | Metadata tries to override source bound or no-reentry | Invalid schema/authority; no published fact. |
| T41 | Valid source-less runtime/platform record with both levels | Independent claims bound to canonical operation. |
| T42 | Runtime record for an opaque unknown callee | Cannot supply its body bound. |
| T43 | Foreign ID, signature, symbol or declaration fingerprint mismatch | Reject or no applicable record, never retarget. |
| T44 | ABI/architecture/runtime incompatibility | No usable fact for selected plan. |
| T45 | Different package version vs native version | Both checked independently. |
| T46 | Known permitted native version interval with established load constraint | Trusted claim available if other checks pass. |
| T47 | Runtime may load unverified replacement/interposed implementation | Hard proof unavailable. |
| T48 | New native version outside attested range | No implicit guarantee extension. |
| T49 | Matching version but unestablished implementation identity/dependencies | Claim unavailable. |
| T50 | External package claims its own `Verified` or compiler trust | No elevation; invalid unsupported field. |
| T51 | Ordinary imported package not explicitly authorized | No usable external guarantee. |
| T52 | Authorized package depends on another unlisted provider | No transitive authorization. |
| T53 | More specific trust list replaces inherited list | Only selected list authorized. |
| T54 | Explicit empty list vs omitted list | Revoke external authority vs inherit. |
| T55 | Duplicate/invalid trust entry or unresolved explicit authorization | Mandatory configuration diagnostic. |
| T56 | Unknown schema/field, malformed version, duplicate or ambiguous eligible record | Fail closed; deterministic diagnostic. |
| T57 | Unselected compatible-looking record for another plan | No claim transfer. |
| T58 | Source-less record for source-backed or foreign declaration | Rejected; one authority only. |
| T59 | Canonical runtime effect/call site/caller/target mismatch | Fact not applied to different site or subject. |
| T60 | Imported compatible verified proof with trusted dependency | Dependency provenance retained. |
| T61 | Stale imported proof or incompatible compiler schema/plan | Not reusable; no success until required proof is discharged. |
| T62 | Change library, package contents, authorization or underlying call graph | Dependent facts invalidated. |
| T63 | Reorder TOML/comments without semantic changes | Same semantic fingerprint. |
| T64 | Generated metadata draft | IDs generated, but no invented evidence or automatic trust. |
| T65 | Invalid metadata vs valid budget/guarantee with missing proof | Correct C vs S classification; existing IDs stable. |
| T66 | Optional reporting disabled | Required obligations still checked. |
| T67 | Check-only mode without final frame evidence | No claim of final machine compliance. |
| T68 | Stack guarantee on FFI callback boundary | Does not establish MD-078 safety facts or permit forbidden unwind. |
| T69 | Named callable type also has Sec 0.1.1 `require(...)` | Both contract classes preserved and checked independently. |
| T70 | Trusted result through multiple verified Sec callers | All transitive assumptions visible and invalidatable. |

**§ 12(2)** Test IDs in this correction are stable. Additional tests may be appended without renumbering existing cases.

## Integration clarifications

The owner approved the attribute names and preceding-line placement, same spelling for Sec/FFI, separate measurement levels, machine default, authorized package-level trust, platform-specific replacement lists, shared versioned TOML metadata, version-range coverage, canonical generated identities, proof non-circularity, and transitive stack scope. The following implementation-facing details are derived completions of those decisions rather than separately voted design choices: the exact schema-1 field names and declaration fingerprint field, package-root descriptor location, the full MD-044-style trust scope ladder, zero-byte handling consistent with MD-044, use of the MD-021 numeric version grammar, and registry-backed CLI generation/validation without selecting new command spellings. The extension is placed in Sec 0.1 with the existing Sec 0.1.1 execution-requirement rules preserved. Review these explicit details during integration; no independent new package manager, generalized external-effect schema, or runtime loader enforcement is implied.
