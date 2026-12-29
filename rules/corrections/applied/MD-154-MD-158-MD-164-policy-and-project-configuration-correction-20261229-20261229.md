# MD-154, MD-158 and MD-164 — ownership policy, static writes and project options

- Date: 2026-12-29
- Revision: 1.0
- Status: Owner-approved decisions; normative correction and implementation handover
- Target version: 0.1.1
- Repository baseline: `666435d7a80d2d578c3e1816d67bc035960e072f`

## § 1. Scope

This correction resolves MD-154, MD-158 and MD-164. It reuses the established
CompilationPlan, target-profile constraints, ownership analysis, call graph,
diagnostic-policy and project-precedence models. No independent safety
analysis, allocation model or competing configuration precedence is introduced.

## § 2. MD-154 — dynamic ownership bookkeeping policy

### § 2.1 Selection and defaults

(1) A project may choose whether the compiler may introduce dynamic ownership
bookkeeping, using the ordinary build-option key:

```toml
[build]
ownership_bookkeeping = "allowed"
```

The only accepted string values in Sec 0.1.1 are:

- `allowed`: permit necessary compiler-generated dynamic ownership state.
- `forbidden`: require valid ownership and destruction without that state.

(2) The default is allowed, independently of target-profile family. A target
or platform may impose forbidden as a non-weakenable mandatory constraint.
A project or more specific configuration must not override that restriction
with allowed. Resolve the effective policy before CompilationPlan freeze;
transport it with provenance to the relevant consumers and include it in
the relevant compatibility/cache identities.

(3) Use the existing build-option scopes and precedence (projects.md § 25
and § 4 of this correction), together with target/platform mandatory constraints.
An ordinary CLI override participates only through an explicitly supported
option form; this decision does not require a separate new CLI syntax.

(4) This policy is independent of MD-152 bounded_memory. A finite, statically
bounded availability flag does not by itself imply unbounded memory or dynamic
allocation. Conversely, forbidding ownership bookkeeping does not itself
prove a finite allocation bound.

### § 2.2 Enforcement

(1) Preserve destruction.md §§ 11.1–11.3, 13.3, 31(4), 33.2(3) and 35.4(3),
ownership.md and copy_move.md. Correct one-time cleanup and the availability
of a value are unchanged under either policy.

(2) Under allowed, resolve ownership statically whenever possible; only
genuinely necessary dynamic bookkeeping may be introduced. Under forbidden,
reject a construct only if the existing required ownership/cleanup semantics
cannot be realized without dynamic ownership state. Do not reject merely
because control flow has multiple paths. Static path-specific cleanup and
ordinary control flow are permitted when they satisfy the same semantics
without hidden dynamic ownership bookkeeping.

(3) The compiler must not silently skip destruction, add an implicit move,
change an ABI, change the lifetime of a value, or rely on forbidden flags
or equivalent hidden state. An availability test or conditional replacement
must obey the same policy if it requires such state.

(4) Diagnose an actual policy violation as a mandatory compile-time error.
Use the established path witnesses and RuntimeOwnershipRequirements facts;
explain the affected Place, its differing ownership on reaching paths,
the policy/source in the selected plan, and a valid remedy such as static
restructuring or explicit discard convergence where appropriate. Register
the diagnostic with the existing diagnostics registry (do not repurpose
another stable diagnostic identity or assign an unverified numerical ID).
LSP presents the same analysis when available.

### § 2.3 Integration

Amend destruction.md and the ownership cross-references, target_profiles.md
and projects.md with the resolved policy. Reuse the MD-152 policy-resolution
infrastructure where applicable but keep the resolved facts independent.
Synchronize platform.target-profiles, frontend.ownership-v2 and
tooling.destruction with the existing project validation work.

## § 3. MD-158 — writes to mutable static storage through calls

(1) Select option B. Preserve the existing known-callee behavior: use the
sound transitive summary of the mutable static Places that the called body
may write or mutably borrow, including through its callees.

(2) For an indirect or dynamic call whose canonical call-graph target set is
proved closed, take the conservative union of the effects of every possible
target. The set may safely over-approximate the possible targets. A known
candidate with an opaque or otherwise unproven transitive contribution still
requires conservative treatment of that contribution.

(3) For an unknown or open target set, assume the call may modify every
mutable static unless existing compiler-proven or lawfully trusted facts
soundly exclude the relevant write or mutable borrow for every possible
target. A list of presently known implementations is not proof of a closed
target set. Use the existing identity and trust rules; do not infer a
no-static-write guarantee from an unrelated effect such as noAlloc.

(4) Apply the same rule to function values, closures (including lambda bodies
when invoked), dynamically dispatched interface calls, foreign calls and
possible foreign callbacks. Closure construction is not an invocation.
Account for the existing transitive callback and unknown-call facts. No new
FFI binding contract, effect attribute or metadata syntax is introduced by
MD-158; independent decisions on such contracts remain unaffected.

(5) Check the resulting possible writes and mutable borrows against the
caller's live borrows of mutable statics, using ordinary exact/disjoint
Place and projection proofs where already available. Reject a conflicting
call unless sound analysis excludes the conflict. Do not broaden this
amendment into a separate rule about other effects or reads; all existing
borrow authority and concurrency rules still apply.

Illustrative case:

```sec
let loan := ref GlobalState
callback()
Use(loan)
```

If GlobalState is mutable and the loan remains live through callback,
an unproven potentially conflicting write makes the call invalid. A closed
target set whose complete effects prove no conflicting write permits it.

(6) Extend borrowing.md § 28 and cross-reference static.md,
escape_analysis.md and call_graph.md §§ 43, 46, 48–49.
Reuse the existing known-callee static-write analysis and diagnostics.
Cover known and closed target sets, open interfaces, callbacks, unknown
transitive effects, live/ended borrows and proven disjoint Places; include
positive cases to prevent indiscriminate rejection of proved-safe calls.

## § 4. MD-164 — canonical project option schema

### § 4.1 Meaning and ownership

(1) The manifest has a compiler-versioned, typed schema. An unknown
compiler-option key, wrong TOML type, invalid value or illegal scope is
a configuration error, with the existing configuration-diagnostic identity
and source-span machinery. Do not silently ignore or coerce an invalid
setting.

(2) No arbitrary user-defined compiler-option extension mechanism is
introduced for Sec 0.1. Existing additional manifest sections owned by
other ratified rulebooks remain valid; they are not unknown compiler
options. Future compiler versions may extend their registered catalog.

(3) Ordinary build options are distinct from source-language compile-time
parameters, target-profile capabilities, diagnostic rule/category policy,
analysis budgets and LSP-only settings. Machine-local toolchain/SDK paths
remain outside the portable manifest under projects.md § 19.

### § 4.2 Build-option catalog

The new or reconciled canonical scalar build options for the scope of MD-164
are:

| Key | TOML type | Accepted values | Default when unset |
| --- | --- | --- | --- |
| `optimization` | string | `none`, `speed`, `size` | `none` |
| `debug` | string | `none`, `line`, `full` | `none` |
| `debug_placement` | string | `embedded`, `separate` | `embedded` |
| `strip` | boolean | `true`, `false` | `false` |
| `lto` | string | `none`, `thin`, `full` | `none` |
| `diagnostics` | string | `minimal`, `default`, `mentor`, `strict` | Existing diagnostic preset/fallback rules |
| `ownership_bookkeeping` | string | `allowed`, `forbidden` | `allowed`, unless forbidden is mandatory |

The diagnostic preset values and existing rule/category precedence are
already defined in diagnostics.md § 18. The key is diagnostics, not
warnings. Keep the existing user fallback and explicit-policy precedence;
mandatory errors cannot be disabled or demoted by any preset.

The existing [build].profile selector remains a ProjectKey selecting a
declared build-option profile, not a setting within that profile.
Selection/default behavior follows existing projects.md and CLI rules.

(1) Optimization none means no voluntary optimization goal; required
semantic transformations, verification and correctness lowering still
apply. Speed prioritizes runtime performance; size prioritizes compact
artifacts. Future compiler versions may add more levels. No optimization
level changes source semantics, disables mandatory checks or selects
FastMath.

(2) Map debug none/line/full to the existing None/LineTables/Full levels,
and debug_placement embedded/separate to the corresponding existing
debug-artifact placement modes in debug_information.md. Generation,
placement and stripping are separate operations. In particular a separate
debug companion preserves its requested level when distributing a stripped
runtime image. Preserve runtime-required metadata, exact image/companion
correlation and the selected debug contract. Do not silently discard a
requested debug payload; diagnose an incompatible or unsupported
combination rather than claim unsupported artifact semantics.

(3) Map LTO none/thin/full to no LTO, scalable thin link-time optimization,
or full link-time optimization. The existing linking.md §§ 47–48 and
toolchain capability rules govern permissible transformations. A requested
but unsupported mode is a configuration/capability error, not silent
downgrade. The same applies to the other explicitly selected but
unsupported artifact and build capabilities.

(4) Remove backend as a compiler-option key. MD-101 already defines one
canonical compilation track; no competing backend selection is exposed
in Sec 0.1. Do not generate backend = "mlir" in new manifests. Remove
warnings as the obsolete spelling of diagnostics. Diagnose stale keys
with focused configuration guidance instead of retaining a second alias
or silently selecting a different policy.

### § 4.3 LSP-only bounds and overflow analysis

(1) bounds_checks and overflow_checks are not build options. They are
LSP-specific analysis settings in the existing [analysis] table:

```toml
[analysis]
lsp_depth = "interactive"
bounds_checks = true
overflow_checks = true
```

Both are TOML booleans. True enables the respective optional LSP analysis
within the selected analysis depth/resource budget; false permits the
LSP to omit it. The LSP must not present omitted analysis as a proof of
safety. Keep mandatory ordinary semantic checks and diagnostic meaning
intact; expensive proof work may be deferred to the compiler.

(2) Neither setting affects sec check, compilation, Semantic IR, lowering
or runtime behavior. The compiler must enforce the existing mandatory
bounds and arithmetic semantics, using static proofs where possible
and otherwise the appropriate checks. A project may not disable
those checks via compiler flags, profiles, or targets.

(3) Default both LSP settings to true within the existing interactive
analysis budget, preserving enabled behavior. Do not make a build
unsafe by moving the former example keys to the analysis table.
Update project initialization, validation and LSP configuration transport.

### § 4.4 Build profiles, selection and precedence

(1) [build] supplies defaults and [profile.<name>] may override the same
ordinary compiler-option catalog. A profile is a named group of options,
not a hardcoded release/debug build kind, nor a target-profile family.

```toml
[build]
profile = "debug"
diagnostics = "default"
ownership_bookkeeping = "allowed"

[profile.debug]
optimization = "none"
debug = "full"
debug_placement = "embedded"
strip = false
lto = "none"

[profile.release]
optimization = "speed"
debug = "none"
strip = true
lto = "none"
```

These are illustrative project profiles, not mandatory built-in
profiles. Programmer-defined profile names are permitted according to
the existing ProjectKey and selector rules.

(2) Preserve projects.md § 25 ordinary precedence from least to most
specific: compiler defaults, [build], selected build profile, reusable
Variant settings, Target settings, Target-specific Variant settings,
then supported invocation-only command-line overrides. An option's
owning semantics may limit its available scopes. In particular
profile selection, diagnostic rule/category overrides and mandatory
platform constraints retain their own existing rules. The selected
preset is distinct from diagnostic rule/category precedence.

(3) The same resolved build-option model is usable for ordinary program
builds and test builds. Build profiles are independent of whether the
compiler is constructing an ordinary program or a test harness.
MD-160 remains responsible for the unresolved target/variant test
selector syntax. No new test command syntax is introduced here.

### § 4.5 Output override and project containment

(1) A Target may optionally specify output as a project-root-relative
artifact path. If omitted, retain the canonical derived output layout
in projects.md § 26:

```text
bin/<target>/<variant>/<profile>/<artifact>
```

(2) The path must be relative to the project root and must contain no
parent-traversal component (..), no absolute/rooted or drive-relative
path, and no equivalent path escape. Validate the real filesystem
destination and all relevant existing path components, including
symbolic links and equivalent platform mechanisms. An otherwise
valid relative spelling must not authorize writing outside the project
root. Preserve containment during creation/publication; fail closed if
the destination cannot safely be verified.

Examples of output values:

```text
bin/myapp            valid, subject to all containment/collision checks
/opt/myapp           invalid
../../myapp          invalid
bin/../myapp         invalid
```

(3) Preserve the existing platform-appropriate artifact naming/extension
rules. Check final resolved paths, after applicable naming, for collisions
between Target, Variant and Profile outputs and their required artifacts.
Two different artifacts must not overwrite one another. A fixed override
that cannot uniquely serve the relevant build combinations is a
configuration error; do not invent a path-template language or silently
change the override.

(4) Validate configuration before output creation or destructive replacement.
Use configuration diagnostics that identify the offending path/scope and
the reason for rejection. Keep existing project boundaries, default
layout and artifact identity/cache rules.

## § 5. Integration and closure

- MD-154: integrate the selected policy in the target-profile and ownership/
  destruction rules and the build-option schema. Reuse the existing
  platform.target-profiles, frontend.ownership-v2 and tooling.destruction
  owners; reconcile old MD-154-blocked items rather than duplicate them.
- MD-158: amend the existing borrow/call-graph rules and replace the
  open-decision item in frontend.borrowing.
- MD-164: amend projects.md §§ 17, 22–23, 25–26 and 48 as applicable,
  compiler.md § 23, and the diagnostic/debug/linking cross-references.
  Update project initialization, schema validation and LSP configuration;
  preserve other ratified manifest sections and existing project work.
  Replace the MD-164-blocked compiler option/output validation item in
  tooling.project-discovery-and-boundary.
- The accompanying schema-v1 governance fragments are merge supplements;
  preserve historical implementation evidence and unrelated work.
  Coordinate physical lowering/linking, diagnostic and LSP consumers
  with their existing owners; no duplicate implementation packages.
- Close these three entries in missing-decisions.yaml only after
  normative rulebook integration and governance synchronization.
  Registration of implementation work is not evidence that it is done.
