# MD-175 — Direct LLVM IR inside assembly

- **Status:** Owner-decided; normative correction to integrate
- **Decision date:** 2027-01-01
- **Document revision:** 1.0
- **Sec language version:** 0.1.1
- **Repository baseline reviewed:** `71ce559eafb8437c4d08af4fecbf8485b4ef106e`
- **Decision register:** `missing-decisions.yaml`, MD-175
- **Primary rulebook:** `rules/platform/inline_assembly.md`
- **Governance owner:** `governance/platform.yaml`, `platform.llvm-ir-in-asm-specification`
- **Companion synchronization fragment:** `MD-175-platform-governance-sync-20270101.yaml`

## § 1. Scope and prior decisions

(1) Resolve MD-175, the separate source and compilation contract for
direct LLVM IR inside ordinary native Sec code. MD-052 permits direct
LLVM IR exclusively within `asm { ... }`, not as an alternate
function body or independent compilation track. That decision remains
in force.

(2) MD-177 defines the shared structured assembly boundary and machine
assembly contracts. Reuse its sections, effect semantics, symbol
identities, unsafe boundary and control-flow principles where applicable.
Do not require machine-register operand constraints for LLVM SSA values.

(3) MD-052's semantic/physical distinction, canonical representation
authority, ownership and unsafe-author responsibility also remain in
force. LLVM IR differs from an embedded MLIR function body: it operates
at the physical representation level and is embedded as a fragment
within a Sec function.

(4) This correction does not change MD-176's ownership of native
dependency metadata, nor the ordinary pipeline, CTE, FFI, target,
effect, lifetime or linking rulebooks outside the explicitly described
boundary.

## § 2. Source form and dispatch (D1)

(1) Direct LLVM IR is selected by a contextual `llvm` block inside a
structured asm statement:

```sec
unsafe {
    asm {
        llvm {
            %sum = add i64 %a, %b
        }

        inputs:
            a(left)
            b(right)

        outputs:
            sum(result: int64)
    }
}
```

This example demonstrates physical LLVM integer addition, not the
ordinary checked arithmetic contract of a Sec addition expression.

(2) Ordinary machine-assembly forms, including its string template and
MD-177 sections, remain unchanged. A structured asm has exactly one
instruction payload: either ordinary target assembly or the LLVM fragment.
Do not mix the two payload forms in one asm. A raw LLVM block is not
a Sec expression or statement block, does not have a second Sec grammar,
and is not an implicit MLIR payload.

(3) `llvm` in this position is contextual, not a new globally reserved
Sec keyword. Neither standalone `llvm { ... }` nor a direct LLVM
function-body suffix is permitted. The ordinary explicit lexical
`unsafe` requirement for asm applies even within an unsafe Sec function.

(4) Capture the payload using the matching closing brace under LLVM
lexical rules, including nested aggregate braces, quoted identifiers,
strings and comments. Preserve the source text and source mapping.
Do not parse LLVM instructions as Sec syntax or decode the payload as
a Sec string literal. See § 5 for the separate declaration payload.

## § 3. Typed SSA interface (D2, D7)

(1) Inputs bind explicit LLVM-local SSA names to Sec expressions:

```sec
inputs:
    a(left)
    b(right)
```

The identifiers `a` and `b` introduce incoming LLVM values `%a`
and `%b`. Resolve and evaluate the Sec expressions once using ordinary
Sec semantics at the boundary, before entering the LLVM fragment.
The aliases do not create Sec declarations or import ambient LLVM names.

(2) Outputs bind a LLVM-local SSA value to a new Sec value with an
explicit Sec type:

```sec
outputs:
    sum(result: int64)
```

Here `%sum` supplies the physical representation of the new Sec
binding `result`, with logical type `int64`. Bindings become
available only after normal continuation. No function-return-type
inference, implicit conversion, machine-register width inference, or
unnamed output is introduced for LLVM fragments.

(3) Require exact compatibility with the compiler's canonical physical
LLVM representation for the selected Sec type, target, concrete
generic specialization and layout. The physical type is not inferred
from the author's bit pattern. If a valid Sec boundary cannot be
materialized or verified for a type, diagnose the implementation or
contract limitation rather than inventing a representation.

(4) Unlike direct machine-register operands, LLVM fragment boundaries
may use any Sec type for which an appropriate physical representation
and semantic boundary are defined and supported. This may include
aggregates, shaped values, pointers and resource representations.
All semantic invariants, ownership, borrow and lifetime obligations
still apply; bitwise equivalence does not establish them (§ 8).
No new separate ownership model or physical type registry is created.

(5) LLVM input aliases, output sources and internal SSA names obey
LLVM's ordinary definition, use and dominance rules within the
fragment. Sec output binding names obey normal Sec name rules.
Resolve duplicate or conflicting definitions and name collisions before
emission. Preserve physical names locally and rename internal IR
entities as necessary for collision-free integration; no stable
compiler-generated symbol or SSA spelling is promised.

## § 4. Local control flow and normal continuation (D3, D13)

(1) A fragment may contain LLVM instructions, internal basic blocks,
branches and phi nodes. It has one Sec entry and, for a returning
fragment, one normal continuation to the surrounding Sec code.

(2) The final normal-exit block deliberately omits its terminator
in the source fragment. All other internal basic blocks have their
ordinary required LLVM terminators. Every normal path must converge
on the final block. The compiler constructs the actual LLVM
continuation terminator when integrating into the enclosing function.
There is no reserved author-facing exit-label spelling.

Example of a normal exit with a phi:

```sec
unsafe {
    asm {
        llvm {
            %positive = icmp sgt i64 %a, 0
            br i1 %positive, label %yes, label %no
        yes:
            br label %done
        no:
            br label %done
        done:
            %selected = phi i64 [ %a, %yes ], [ 0, %no ]
        }

        inputs:
            a(value)

        outputs:
            selected(result: int64)
    }
}
```

This is fragment source syntax, not a complete standalone LLVM
function. The integrated function must satisfy LLVM's ordinary
structural and dominance requirements, including its final terminators.

(3) Every declared output must be available with the correct
physical type on every normal continuation path. The programmer
uses ordinary LLVM SSA constructs such as phi where necessary.
An undefined output, non-dominating definition, improperly
terminated internal block or invalid continuation shape is an error.

(4) The MD-177 standalone `noreturn` marker applies equally to this
form. It declares that there is no normal Sec continuation. No
outputs may be declared; all LLVM blocks must have valid terminators
and no normal exit may be fabricated. Known contradictions are
diagnosed. A raw `unreachable` instruction is not an automatic
Sec panic, cleanup or termination operation.

(5) Do not permit a fragment to return directly from the enclosing
Sec function through LLVM `ret`, enter unrelated Sec CFG blocks,
jump to compiler-owned cleanup blocks, or bypass the enclosing
function's control-flow contract. Internal branches and other
LLVM-supported control-flow operations are admissible only if they
preserve this boundary and the existing target, unwind and cleanup
rules. Unsupported nonlocal control-flow contracts fail closed.

(6) The compiler continues to own the enclosing function's
control-flow graph, semantic cleanup and return. Existing Sec abnormal
termination, panic and non-returning policies remain unchanged.

## § 5. LLVM intrinsics and separate declarations (D4, D5)

(1) LLVM intrinsics are available if supported by the selected LLVM
toolchain and target, with their actual required signatures and
attributes. They are not new Sec compiler-known functions and do
not independently confer Sec semantic guarantees. Intrinsic
declarations may be supplied or resolved through the canonical
LLVM machinery.

(2) External LLVM functions may be explicitly declared through a
separate contextual declaration block within the same asm:

```sec
unsafe {
    asm {
        declarations {
            declare i32 @external_transform(i32)
        }

        llvm {
            %result = call i32 @external_transform(i32 %a)
        }

        inputs:
            a(value)

        outputs:
            result(transformed: int32)
    }
}
```

The `declarations` payload is raw LLVM declaration text; it is not
the instruction fragment. The compiler integrates the external
declarations at LLVM module scope and the instruction fragment in
the enclosing function. A declaration does not execute a call,
supply a definition or automatically link a library.

(3) Resolve and merge compatible declarations using canonical LLVM
signature, linkage and symbol rules. Known incompatible declarations
or collisions with existing protected/compiler-owned symbols are
errors. Explicit external declarations are not a way to redefine
Sec callable identities, guess internal mangling or evade visibility,
ABI, link dependency, stack or effect obligations.

(4) This form authorizes declarations of supported LLVM intrinsics
and external callable symbols, not arbitrary module replacement or
injection of new function definitions, global definitions, target
triples, data layouts, arbitrary module directives or modifications
to compiler-owned metadata and linkage. Such additional module-level
source forms are not decided by MD-175. Use existing Sec declarations,
module and build mechanisms for canonical source entities.

(5) Actual external dependency resolution remains with the owning
linking and project metadata rules, including MD-176. The programmer
is responsible for the correctness of a low-level external signature,
calling convention, attributes and its claims insofar as the compiler
cannot establish them.

## § 6. Canonical Sec symbol bindings (D6)

(1) Reuse MD-177's `symbols:` section and normal Sec symbol identity
resolution, with LLVM's natural global-name notation `@alias`:

```sec
unsafe {
    asm {
        symbols:
            target(Calculate)

        llvm {
            %result = call i64 @target(i64 %a)
        }

        inputs:
            a(value)

        outputs:
            result(answer: int64)
    }
}
```

The example assumes the resolved callable has that actual physical
signature. It is not a promise that every Sec `Calculate` callable
uses this LLVM calling convention or representation.

(2) Resolve accessible Sec, foreign and platform declarations
through canonical name lookup, concrete specialization and visibility.
Expose the resolved callable or addressable static identity to native
materialization; preserve actual LinkPlan dependency, declarations,
type/ABI facts and source provenance. The programmer does not
write the final compiler-generated mangled name.

(3) Check the physical call or address use against the resolved
symbol's canonical ABI and layout. Where a physical call requires
additional representation, execution-context or ownership handling,
all applicable contracts must be supported. It is not automatically
an ordinary semantic Sec call merely because its callee has a
known Sec identity. Do not silently omit hidden ABI obligations
or invent access to compiler-internal state.

(4) Keep local aliases scoped to the fragment and unambiguous against
its explicit external declarations. Canonical Sec symbol references
and explicit LLVM external declarations are different forms of
dependency; both must enter the compiler's canonical resolution.

## § 7. Single-track native integration (D8)

(1) Retain the LLVM payload and its resolved Sec boundary
through the existing single pipeline:

```text
Sec source
    -> Semantic IR
    -> Sec/standard MLIR and canonical lowering
    -> LLVM dialect / LLVM IR translation
    -> integrate direct LLVM fragment and declarations
    -> verify / optimize canonical LLVM module
    -> target code and linking
```

This is part of the one LLVM generation boundary, not a parallel
AST-to-LLVM path, separately generated object pipeline, or request
to import LLVM textual IR back into MLIR's LLVM dialect.

(2) Preserve a first-class, explicit representation of the
fragment through the semantic and MLIR layers, including inputs,
typed outputs, symbol identities, payload/declarations, effects,
control flow, unsafe ownership transitions and source mapping.
Choose the actual operation or translation representation under
the canonical dialect/lowering version policy; no unverified
schema/version number or new public dialect operation is assigned
here.

(3) The compiler integrates the raw fragment into the compiler-owned
native callable's LLVM CFG and module using canonical physical values
and symbols. An implementation technique must not alter the decided
inline-block semantics, ordinary function-lifetime stack behavior or
required continuation/cleanup. Do not interpret LLVM text as machine
assembly or materialize it as an LLVM inline-asm machine-template
string.

(4) Use the compiler's selected LLVM toolchain and CompilationPlan
(target triple, layout, ABI, address spaces and features). There is no
independent program-selected LLVM version, host fallback, incompatible
LLVM textual format crossing to another toolchain, or promise of
physical representation compatibility across versions/targets.
Follow compiler_pipeline.md §§ 45(6), 48–50 and 61.

## § 8. Ownership, borrowing and semantic reconstruction (D7, D9, D10)

(1) Sema and the preceding Semantic IR own the Sec boundary facts.
They run before raw LLVM materialization. The compiler does not
thereby gain complete semantic visibility or control over the
subsequent physical instructions. The unsafe programmer ultimately
owns the correctness of what is done in the LLVM fragment.

(2) A plain input supplies its representation without an implicit
consuming transfer. It does not duplicate semantic ownership,
broaden borrow rights or prolong storage lifetime. Ordinary
explicit ref/ref mut semantics apply when supported at this
boundary, and ordinary availability, alias and borrow checks
govern source expressions.

(3) The explicit consuming source form is permitted:

```sec
inputs:
    resource(<-handle)
```

Apply ordinary Sec move and availability rules at entry, and
record the transfer in the boundary contract. The original owner
is no longer available and must not be automatically destroyed
again by the surrounding Sec scope. The author of the fragment
is responsible for the transferred resource, including its correct
destruction, onward transfer or return to Sec.

(4) Output types continue to be declared explicitly; no additional
move operator is needed:

```sec
outputs:
    resource(handle: File)
```

Where a supported physical representation and semantic handoff
exist, the declared output supplies a new tracked Sec value at
normal continuation. The raw author asserts and must uphold the
type invariants, ownership, lifetime, provenance and any required
contracts of that value, including exactly-once resource ownership.
A new output is not permission to duplicate an existing owner.

(5) Use canonical compiler-owned boundary representation and
ownership reconstruction; reject proven violations and unsupported
transitions. Unverifiable obligations of raw instructions remain
the unsafe author's responsibility. An LLVM type or verifier success
is not proof of contract membership, UTF-8 validity, resource
validity, borrow rights or semantic lifetime. Do not automatically
certify arbitrary raw values as safe or invent positive analysis
facts. Trusted boundary claims retain their provenance.

(6) After normal output handoff, the regular Sec type, availability,
borrowing, ownership and destruction rules resume. Existing cleanup
covers resources remaining in Sec and returned to its ownership;
only resources explicitly transferred out cease to be its
responsibility. A fragment cannot silently modify compiler-owned
ownership state or bypass required cleanup through a prohibited
physical return.

## § 9. Effects, memory and stack (D11, D12)

(1) Reuse the MD-177 effect attribute source forms and canonical
meaning:

```sec
@noBlock
@noAlloc
@noPanic
asm {
    llvm {
        %sum = add i64 %a, %b
    }

    inputs:
        a(left)
        b(right)

    outputs:
        sum(result: int64)
}
```

The three attributes apply to the asm operation, not implicitly
to the enclosing callable. Preserve inline-assembly trust
provenance, ordinary effects of input expression evaluation,
known resolved call effects, and conservative classification
when raw effects are not established. Known contradictions are
mandatory errors; unknown physical effects cannot be promoted
to verified absence.

(2) Reuse the MD-177 separate `memory:` section, including
`read(address, byteCount)`, `write(address, byteCount)` and
`readwrite(address, byteCount)`. Preserve their semantics and the
existing unknown read/write meaning of `clobbers: memory` where
used. Unestablished effects remain conservative. Memory declarations
are not hardware fences, proofs of safe aliasing, or waivers of
borrowing or memory-order rules.

(3) Do not use outer physical-register operand constraints or
physical-register clobbers in the LLVM fragment interface.
LLVM owns SSA materialization and register allocation. Any
supported low-level target intrinsic or explicitly expressed raw
LLVM machine effect remains subject to its own LLVM and target
contract, and must be represented soundly in the Sec boundary's
effect and memory model.

(4) LLVM stack allocations may use LLVM's ordinary stack semantics.
In particular, an `alloca` in the fragment may remain live after
normal fragment continuation, up to the enclosing function's
ordinary physical stack lifetime. This does not imply a
safe-reference provenance or extend the lifetime of unrelated
Sec objects. The raw author is responsible for pointer validity,
stack restoration operations and any runtime allocation behavior.

(5) Account for raw stack use, alignment, repeats, callee costs and
compiler-owned storage through the canonical stack model to the
extent established. A raw allocation may be dynamically sized
or occur on a repeated path; absence of a demonstrated finite
bound is not a finite resource proof. The MD-177 temporary
`stack:` contract retains its temporary-use meaning and is
not proof that persistent or unknown LLVM stack allocations are
bounded or restored. Where a positive bound or stack property
is required, fail closed when it cannot be established.

(6) `noreturn` follows § 4 and MD-177. No raw LLVM operation
automatically creates privileges, ISR suitability, atomicity
or synchronization proofs beyond the owning Sec rules.

## § 10. Normal LLVM optimization (D14)

(1) Do not apply ordinary machine asm's unconditional
observable-by-default rule to the raw LLVM instruction payload.
After integration and verification, the LLVM instructions
participate in normal LLVM optimization; dead computations,
including unused pure results, may be removed. The fragment
does not guarantee emission of a specific machine instruction.

(2) Actual observable LLVM operations retain their usual LLVM
semantics, for example appropriate volatile memory operations,
atomic operations, calls and other declared effects. The author
is responsible for using correct LLVM memory semantics,
attributes and instructions. They do not automatically
supply independent verified Sec guarantees.

(3) Earlier Sec/MLIR stages must preserve the opaque fragment
and boundary semantics unless a sound canonical proof permits
elimination or transformation. Do not infer purity solely from
absence of outputs, omit source-expression effects, or treat
unknown LLVM instructions as no-ops. The optimized integrated
module must preserve the enclosing Sec contract.

## § 11. Verification, diagnostics and tooling

(1) Preserve explicit unsafe authorization and mandatory
front-end checks: payload selection, section grammar, ordinary
Sec expression and type validity, canonical identities, source
ownership/borrow boundaries, output declarations, and known
target/context/effect constraints.

(2) Parse the LLVM payload with the selected supported LLVM
toolchain. Validate its instruction and declaration forms,
scope, types, supported intrinsic/target capabilities, SSA,
control-flow and boundary bindings; validate the integrated
compiler-owned module before publication or native generation.
LLVM structural verification complements, but does not replace,
the applicable Sec semantic and platform checks.

(3) Fail closed where a required representation, LLVM feature,
canonical integration, verification, target or effect guarantee
is unsupported. Do not expose a successful `emit-llvm` artifact
that contains unresolved fragment instructions, malformed
types, inconsistent ABI or a missing continuation. Maintain
the existing one-track behavior of compiler commands; intermediate
MLIR output may retain the explicit unmaterialized raw payload
and its resolved boundary where appropriate.

(4) Use existing unsafe CTE restrictions. Raw LLVM fragments
do not become a host execution facility or a new CTE capability.
Selected target facts, not host facts, control native materialization.

(5) Formatter/CST must preserve both raw payloads, with normal
Sec formatting for the surrounding boundary sections. Diagnostics
and LSP map errors to precise Sec or LLVM source spans and
explain the selected target/toolchain, aliases and availability.
Do not make lightweight editor validation perform expensive
native compiler work unconditionally: follow the existing
progressive validation model and distinguish pending LLVM
verification from verified output.

## § 12. Grammar and normative integration

(1) Amend grammar.md § 65 in place, keeping the MD-177 structured
machine-asm form. The conceptual LLVM alternative is:

```text
StructuredLLVMAsm
    ::= "asm" "{"
        LLVMAsmItems
        "}"

LLVMAsmItems
    ::= one LLVMPayload
        [ one LLVMDeclarations ]
        { applicable LLVMAsmSection }
        # items use structured section boundaries

LLVMPayload
    ::= Contextual("llvm") "{" LLVMInstructionFragmentText "}"

LLVMDeclarations
    ::= Contextual("declarations") "{" LLVMDeclarationText "}"

LLVMAsmSection
    ::= LLVMInputs | LLVMOutputs
      | AsmSymbols | AsmMemory
      | applicable shared clobber and temporary-stack contracts
      | Contextual("noreturn")

LLVMInput
    ::= Identifier "(" Expression ")"
      | Identifier "(" "<-" Expression ")"

LLVMOutput
    ::= Identifier "(" Identifier ":" Type ")"
```

Use existing section headers, operand lists, contextual marker
rules, ordinary Sec attributes, source expressions, consuming
operand checking, symbol and type productions. The pseudo grammar
specifies membership, not a new required section ordering; the
examples show the accepted forms. A duplicated payload,
incompatible language-specific section or duplicated/conflicting
singleton contract is an error. LLVM's internal grammar is
owned by the selected LLVM version, not reimplemented in Sec.

(2) Amend inline_assembly.md §§ 5, 6, 42–45, 155–157 and relevant
contract sections to distinguish machine assembly from raw LLVM
fragments, including the explicit scope of shared contracts.
Preserve existing paragraph numbers. Synchronize unsafe.md § 56
and the ordinary lexical unsafe rule, grammar.md § 65, attributes.md,
effect_analysis.md, ownership/borrowing/destruction and stack/ISR
references without duplicating their normative semantics.

(3) Synchronize compiler_pipeline.md §§ 45–50 and 61, semantic_ir.md,
the owning MLIR dialect/lowering books, linking/FFI, CTE,
diagnostics, formatter and LSP as applicable. Existing MD-052
MLIR bodies are unchanged. Where the MD-177 correction has not
yet been integrated, coordinate its shared syntax and contracts;
do not reintroduce the old machine-output inference or different
effect syntax.

## § 13. Required conformance and negative tests

| ID | Coverage |
|---|---|
| T1 | Raw nested LLVM payload, optional separate declaration payload, source spelling preservation; reject standalone LLVM, LLVM function bodies, mixed/missing/duplicate payloads. |
| T2 | Input expressions evaluate once; explicit SSA/output naming, mixed types, aggregate/physical representation, unsupported type or mismatch, output visibility and use/dominance; no implicit value conversion. |
| T3 | Internal branches and phi, final implicit normal continuation, output available on every normal path; reject direct ret, nonlocal CFG, malformed terminators and invalid output dominance. |
| T4 | Terminal noreturn, no output, invalid normal fallthrough; preserve existing surrounding Sec destruction and abnormal termination semantics. |
| T5 | Supported intrinsic and explicit external declaration, merging and conflicts, target/LLVM mismatch, undefined link dependency; reject arbitrary function/module/global definition injection. |
| T6 | Canonical Sec callable and static references through symbols and @alias, visibility/ambiguity, ABI mismatch, link dependencies, collisions and editor navigation. |
| T7 | Non-consuming input, explicit consuming transfer, post-move availability, valid typed owner output and normal destruction, known violations rejected; trust-limited raw author responsibility. |
| T8 | Existing effect attributes and precise/unknown memory contracts, known contradictions, operand evaluation effects, no physical-register binding, unchanged borrow/ISR/target obligations. |
| T9 | LLVM stack allocation surviving normal fragment exit, bounded/unbounded stack analysis, dynamic or repeated allocation, no fabricated lifetime or finite stack proof. |
| T10 | One track through Semantic IR, MLIR and actual integrated LLVM, verification before artifact publication, supported target execution, no text-as-machine-asm fallback. |
| T11 | Normal LLVM optimization removes unused pure computation where legal; actual observable operations and Sec boundary effects remain. |
| T12 | CTE restrictions, multiline spans, formatter/parser round trip and recovery, CLI/LSP parity appropriate to validation stage, target-sensitive caching and no unsupported-code fallback. |

## § 14. Governance and closure

(1) Reuse `platform.llvm-ir-in-asm-specification` and
PLAT-000303, the existing owner for the separate MD-175 contract.
Preserve the completed PLAT-000302 verification that raw LLVM IR
outside asm is rejected. No duplicate governance integration or
point ID is allocated.

(2) The companion YAML is a merge supplement, not a replacement
for platform.yaml. Record specification and implementation work
against the existing point and its test matrix. Do not mark the
implementation complete based solely on this correction.

(3) Remove MD-175 from the active missing-decision register once
the owning rulebooks and affected governance are synchronized,
following the register's own closure policy. This decision does
not report any completed implementation work.

## Appendix A — Owner decision trace

| Decision | Accepted rule |
|---|---|
| D1 | B: contextual llvm block within asm; no standalone llvm (reconfirmed). |
| D2 | A: explicit SSA-to-Sec input/output names and output types. |
| D3 | B: local LLVM CFG, single entry and exit, no enclosing function return. |
| D4 | B: supported intrinsics and explicit external LLVM declarations. |
| D5 | B: separate declarations block. |
| D6 | Reuse canonical Sec symbol binding, using @alias in LLVM. |
| D7 | B: any supported physical representation with valid boundary; existing MD-052 principle. |
| D8 | B: integrate at canonical LLVM generation, no LLVM-to-MLIR round trip. |
| D9 | B: explicit consuming input, ultimate raw-author responsibility after semantic checks. |
| D10 | Explicit typed output hands valid ownership back to Sec without another move operator. |
| D11 | Reuse existing effect/memory/control contracts; no outer physical-register clobbers. |
| D12 | B: ordinary LLVM stack lifetime, including beyond the fragment. |
| D13 | A: implicit compiler-supplied terminator for final normal-exit block. |
| D14 | B: normal LLVM optimization; not unconditional machine-asm observability. |
