# MD-166 and MD-169 — named execution handles and numeric literal conversion

- Date: 2026-12-29
- Revision: 1.0
- Status: Owner-approved decisions; correction and implementation handover
- Target version: 0.1.1
- Repository baseline: `666435d7a80d2d578c3e1816d67bc035960e072f`
- Decisions: MD-166, MD-169

## § 1. Scope

This correction resolves two independent missing decisions. It preserves the
existing ownership, lifecycle, nominal type identity, literal shaping,
representability and checked conversion rules. Do not introduce a second
ownership or numeric conversion model.

## § 2. MD-166 — named types over owning execution handles

(1) A user-defined named type may have `Task[T]` or `Thread[T]` as its
underlying type. The ordinary named-type rules of types.md § 22.1, including
distinct nominal identity, remain applicable.

```sec
type CalculationJob Task[int]
type WorkerThread Thread[int]
```

These declarations do not introduce execution kinds. The types denote
named values over the already existing owning handle carriers. The result
type argument, underlying execution identity and scheduling semantics are
unchanged.

(2) The named type remains move-only. Its underlying handle's lifecycle
obligation, current lifecycle state and applicable ownership restrictions
are preserved across every authorized nominal conversion, including
conversion back to its carrier and chains of named types. This also applies
when the underlying handle is obtained through generic substitution.

(3) An explicit conversion from a reusable owning source Place requires the
existing explicit move notation (copy_move.md § 10.5, tasks.md § 6):

```sec
type CalculationJob Task[int]

let task := try spawn Calculate()
let job := CalculationJob(<-task)
let outcome := await job
```

Here Calculate is an existing callable returning int. The conversion
transfers the existing handle, not the underlying execution; it neither
spawns a new task nor duplicates it. Commit of the move makes task
unavailable. Fresh-value transfer and any independently applicable
terminal-transfer or fallible-transfer rules remain governed by the
existing ownership rules.

(4) A successful conversion transfers the lifecycle responsibility with
the handle. It does not resolve, reset, recreate, or erase that responsibility.
No two owning values can result from one handle conversion. A reusable
source without the required move marker is rejected during semantic
checking, not silently copied or left as a second unresolved owner.

(5) The language-defined lifecycle operations recognize the underlying
owning handle category through its named type. The relevant operations
(await, join, detach and any independently authorized terminal action)
have exactly the existing applicability, outcome/result, consumption,
synchronization and lifecycle transitions of that carrier. In particular,
Task await consumes the owner and returns the ordinary TaskOutcome[T];
join retains the terminal Task handle while discharging its existing
one-shot join obligation. Thread operations retain their own rules;
this correction does not introduce await of a Thread where it is
otherwise invalid. A conversion of a terminal or already joined handle
cannot reactivate a discharged obligation.

(6) Scope exit, error and cancellation paths, discard, and subsequent
ownership transfers must continue to enforce the existing lifecycle rules
on the named value. Conversion is not an escape from must-resolve checks.
A discard is legal only where it was legal for the underlying handle.
Named-type identity remains distinct; do not add implicit conversion or
general inheritance of arbitrary user-defined members or interfaces.
This correction does not extend the approved storage, transferability
or execution rules of the underlying carriers.

(7) Integrate this decision into types.md § 22.1 and § 25, tasks.md §§ 6–7
and the relevant lifecycle operation cross-references, threads.md § 39
and its lifecycle operation rules, with references to copy_move.md § 10.5,
ownership.md and spawn.md § 9. Preserve existing paragraph numbers.

## § 3. MD-166 — implementation and regression requirements

(1) Use canonical carrier resolution, including named chains and concrete
generic substitution, to propagate move-only classification and the
existing handle lifecycle facts. Verify both Task and Thread.

(2) Record the conversion as an ownership transfer in semantic analysis.
The source is unavailable after commit; the destination holds precisely
the source's lifecycle state. Use existing ownership/conversion plans and
diagnostics (including the existing must-resolve diagnostic, S1280, where
applicable). No new runtime lifecycle bookkeeping is authorized.

(3) Reuse the canonical lifecycle operation analysis for named handles;
preserve the distinction between consuming and non-consuming terminal
operations and the exact underlying result types. Keep frontend, type
compatibility, Semantic IR, layout/ABI and lowering aligned wherever
the original handle operation is supported. Preserve named unsupported
capability boundaries where the underlying operation is not executable.

(4) Update the conversion cases in
`internal/sema/typecompatibility/matrix_test.go`, which currently resolve
the source separately after conversion, to obey the owning transfer rule.
Cover:
- valid explicit move into, and authorized explicit conversion out of, a
  named handle; nested named types and concrete generic substitution;
- missing move marker, copy attempt and use of moved source;
- unresolved destination, discard, transfer and error/cancellation paths;
- await/join/detach acceptance or rejection exactly as for the carrier;
- preservation of the already-discharged lifecycle capability;
- semantic and supported executable representation without a second owner.

## § 4. MD-169 — contextual shaping of unsuffixed numeric literals

(1) Select option A. When an explicit numeric type conversion has an
unsuffixed numeric literal as its argument, the numeric target type provides
the ordinary expected-type context for that literal, including the
applicable named numeric type and contract rules. Shape the exact source
literal directly to that target under types.md §§ 17.1–17.4.

```sec
let a: float64 := 0.1
let b := float64(0.1)
```

The two initializers have the same literal-shaping semantics. The literal
in the second initializer does not first acquire a decimal carrier and
then undergo a typed decimal-to-binary conversion.

(2) Validate the literal against the target's representability and
contracts as for the corresponding contextual literal in a declaration.
The existing binary32/binary64 shaping rule (types.md § 11(12)) rounds
the exact source value once, directly to the chosen format using
nearest-even. The selected CompilationPlan determines platform-sized
numeric carriers. Do not introduce a decimal or wider binary intermediate.

(3) Invalid contextual literal values are compile-time errors. Integer
targets do not truncate fractional literals or wrap out-of-range values.
A shaping error is not a runtime ConversionError result and `try` does
not make an invalid compile-time-known value valid.

| Expression | Required interpretation |
| --- | --- |
| `float64(0.1)` | Contextual binary64 literal shaping. |
| `float64(0.1m)` | Checked conversion of an explicitly decimal-family argument. |
| `int(1.5)` | Compile-time error: non-integral value is not representable as int. |
| `uint8(300)` | Compile-time error: out of range. |
| `int32(1e30)` | Compile-time error: out of range. |

(4) Without such a target context, the default types of unsuffixed integer
and fractional/exponent literals remain int and decimal respectively.
Do not change suffix semantics. In particular, an explicit m argument
retains the established checked decimal conversion semantics of P21-16,
and a g suffix continues to select the binary-float family with its
existing contextual width rules.

(5) An already typed value remains subject to ordinary checked explicit
conversion, even if its value is statically known:

```sec
let value := 0.1
let converted := float64(value)
```

The second line is not contextual literal shaping. Its validity is
determined by the existing typed-conversion rules, including compile-time
diagnosis of a proven invalid conversion. No relaxation of precision-loss
checks, conversion relations, contract enforcement, typed constant
evaluation or runtime conversion semantics is introduced.

(6) This amendment concerns the unsuffixed numeric literal argument and
uses the existing literal-context machinery (including the established
handling of signed literals). Do not extend it to retroactively retype
arbitrary typed expressions or introduce general expression-tree
contextual conversion rules.

(7) Integrate the decision in types.md §§ 17.4 and 25 by a numbered
amendment/cross-reference to the existing literal shaping and conversion
failure layers. Cross-reference the Package 21 P21-16 conversion rule.
Preserve existing paragraph numbers.

## § 5. MD-169 — implementation and regression requirements

(1) Resolve the expected numeric target before assigning the default
carrier to an unsuffixed literal argument. Reuse the already implemented
literal shaping, integer-range, exact decimal, binary floating-point and
named-type contract machinery. Do not add a competing numeric parser
or bypass the canonical constant evaluator.

(2) Verify source diagnostics, canonical typed literal facts, downstream
Semantic IR and supported native lowering. An accepted shaped literal
has the target representation from the ordinary literal path, without
an unintended intermediate conversion or runtime check for shaping.

(3) Test parity with contextual declarations, including integer-form and
fractional/exponent literals, signed values, fixed/native widths,
binary rounding at representability boundaries, decimal and decimal128,
and named numeric contracts where supported. Test invalid fraction and
range cases, compile-time-known contract violations, explicit m arguments,
existing g suffix behavior, typed variables and actual checked conversion
failure channels. Preserve existing P21-16 coverage.

## § 6. Governance and closure

- Merge the MD-166 implementation supplement into the existing
  `concurrency.tasks-v2` entry in `governance/concurrency_task.yaml`.
  Coordinate Thread coverage with `concurrency.thread-v2` in
  `governance/concurrency_thread.yaml`; do not register duplicate tasks.
- Merge the MD-169 implementation supplement into the existing
  `lowering.sec-mlir-package21` entry in `governance/lowering.yaml`.
  Coordinate frontend and numeric-type work with their existing owners;
  do not create a new numeric conversion package.
- Replace the old open-decision remaining entries with the concrete
  implementation commitments; retain prior implemented evidence, tests
  and unrelated remaining work. The supplied fragments match the
  repository's schema v1 at the verified baseline; adapt if migration
  has since changed the schema.
- Remove MD-166 and MD-169 from missing-decisions.yaml once the owning
  normative rulebooks record these decisions and affected governance
  is synchronized. Decision closure is distinct from implementation
  completion. Do not mark new tasks implemented before verification.
