# MD-177 — Inline assembly contract syntax correction

- **Status:** Owner-decided; normative correction to integrate
- **Decision date:** 2027-01-01
- **Document revision:** 1.0
- **Sec language version:** 0.1.1
- **Repository baseline reviewed:** `71ce559eafb8437c4d08af4fecbf8485b4ef106e`
- **Decision register:** `missing-decisions.yaml`, MD-177
- **Primary rulebook:** `rules/platform/inline_assembly.md`
- **Governance owner:** `governance/platform.yaml`, `platform.inline-assembly-v1`
- **Companion synchronization fragment:** `MD-177-platform-governance-sync-20270101.yaml`

## § 1. Scope and authority

(1) Resolve the seven source-contract gaps listed in MD-177. This
correction extends ordinary target machine assembly; it does not define a
new assembly language, a new ownership model, or a new backend track.

(2) The existing normative rules for lexical `unsafe`, operand types and
logical widths, target and ABI validation, observability, clobbers, linking,
borrowing, control flow, stack analysis, and trust provenance remain in force.
This correction supersedes conflicting old syntax and implementation-era
restrictions in inline_assembly.md §§ 19, 21, 30–31, 35, 49, 68, 74, 79, and
157, and grammar.md § 65, to the extent explicitly stated below.

(3) MD-175 (LLVM IR inside `asm`) is a separate open decision.
No LLVM IR source form is authorized by this correction. Embedded MLIR function
bodies remain distinct under MD-052. Neither MD-163 nor any other independent
target-selection, platform, FFI, or effect decision is reopened.

(4) Owner decisions:

| Decision | Accepted form |
|---|---|
| D1 | Explicit type on each named output (B) |
| D2 | Compiler-resolved symbol alias (B; existing § 79 principle) |
| D3 | `stack: <maximum extra bytes>` (A) |
| D4 | Standalone `noreturn` (A) |
| D5 | Existing effect attributes before the assembly statement (B) |
| D6 | Separate precise `memory:` section (A) |
| D7 | Operand-class-first named operands (A) |

## § 2. D1 — Explicit types of named outputs

(1) Every named output declares its Sec type:

```sec
outputs:
    rax(result: int64)
    edx(status: uint32)
```

(2) A missing type in a named output, such as `rax(result)`, is a
mandatory diagnostic with guidance to write `rax(result: Type)`.
No inference from the enclosing function's return type, a default `int64`,
a fixed-register name, or a physical register-container width is permitted.

(3) Apply the existing direct-operand type and exact logical-width rules,
including the existing restrictions on target-sized types and high-level
types. A register may be both an input and an output; this neither mutates
the Sec input binding nor transfers ownership. The output declares a new
value in the normal surrounding scope and becomes available only on normal
completion. The enclosing function returns using its ordinary Sec return
mechanism.

(4) Do not silently reinterpret the existing bare fixed-register output
form as a typed Sec binding. It is an output whose value is not exposed
to Sec, as in the current parser and Sema; preserve that scope without
inventing a type or restoring the former implicit function-return behavior.
Clobbers remain the mechanism for declared destruction of machine resources.

## § 3. D2 — Compiler-visible symbol references

(1) A structured assembly statement can declare a `symbols:` section.
Each entry binds a local assembly alias to a canonical referenced declaration.

```sec
unsafe {
    asm {
        "call {target}"

        symbols:
            target(Calculate)
    }
}
```

The example shows the alias form, not a complete ABI or effect contract
for an arbitrary function.

(2) `Calculate` is resolved through ordinary Sec name lookup and visibility,
with the required unique declaration/specialization identity. This is a
symbol reference, not a Sec invocation or arbitrary runtime expression.
An unresolved, inaccessible, or ambiguous symbol is an error. Reuse
existing disambiguation mechanisms when available; do not invent a
separate overload-resolution or generic-specialization language for asm.

(3) A symbol may denote a callable or an addressable static object as
permitted by the existing symbol, target and ABI rules. The alias denotes
the resolved target symbol/relocation, not a Sec variable, source-text
injection, or the user's guess at a linker name.

(4) Retain the canonical declaration identity, BinarySymbolIdentity, link
dependency, relocation requirements and source provenance through the
resolved contract. Resolve final target spelling by the canonical linker/
backend path. Existing local numeric and .L labels remain assembler-owned.

(5) A machine call requires its actual target ABI, register clobber,
stack, ownership and effect contracts. The alias declaration by itself
proves none of these. In particular it cannot weaken the resolved callee's
known effects or bypass FFI and ISR restrictions. Address-taking need not be
treated as a call merely because the alias denotes a callable. Reject
unauthorized raw external symbol spellings as before.

## § 4. D3 — Bounded temporary stack use

(1) The source form is a single stack-use declaration in a structured asm:

```sec
stack: 16
```

The value is a non-negative compile-time integral byte count. It gives the
maximum additional temporary stack consumption of the assembly operation,
not the absolute stack size of the enclosing function, a requested
allocation, or permission to permanently change the stack pointer.

(2) The normal exit requires restoration of the stack pointer and all
enclosing stack invariants. The relevant target ABI supplies the required
alignment; no separately declared normal-exit delta or alignment is needed.
Respect the ABI at every applicable call and exit boundary.

(3) Without a sufficient explicit contract, retain the existing rejection
of stack-pointer writes. With a contract, permit bounded temporary use
subject to target verification and the existing stack rules. A known
violation of the bound, restoration or required alignment is an error.
Do not claim a positive stack proof from unrestricted or unknown use.

(4) Account for the bound in canonical stack analysis and materialization;
ensure compiler-owned live stack storage, including any ABI red-zone use,
cannot overlap the assembly's temporary stack use. Model machine-call ABI
and callee stack consumption using the existing canonical stack contract,
without losing or double-counting ABI-related contributions. A declared
local byte bound alone is not proof of an unknown callee's stack usage.

(5) This form does not authorize permanent stack switching, naked
functions, machine returns, or fabricated unwind information.

## § 5. D4 — Non-returning assembly

(1) The canonical source form is the standalone contextual marker
`noreturn` inside a structured asm; it takes no colon or value.

```sec
asm {
    ".Lagain:\njmp .Lagain"

    noreturn
}
```

This illustrative x86 target template still requires a lexical unsafe
context and ordinary target validation.

(2) The marker declares that the operation has no normal continuation to
the next Sec statement. The resolved Sec CFG and native materialization
must agree. No output operands may be declared on a `noreturn` asm; a
known fallthrough contradicting the contract must be diagnosed.

(3) Without the marker ordinary asm retains its normal fallthrough
contract. Non-returning asm is not a machine `ret` from the enclosing
function, an exception/interrupt return, general asm-goto, or permission
to jump outside the declared assembly boundary. Keep the existing rules
for platform transitions, termination, lifetime and cleanup; this marker
does not create new exceptions to them.

(4) The exact word is contextual inside structured asm, not a new
globally reserved Sec keyword.

## § 6. D5 — Existing effect attributes on asm

(1) The accepted source form is the existing attribute syntax, immediately
on the assembly statement:

```sec
unsafe {
    @noBlock
    @noAlloc
    @noPanic
    asm {
        "nop"
    }
}
```

This sample declares three independent facts about the assembly operation.
These attributes do not attach to the enclosing callable just because the
statement occurs within it.

(2) Reuse the canonical meanings in effect_analysis.md §§ 26–30 and
attributes.md. `@noBlock`, `@noAlloc`, and `@noPanic` assert the same
respective effect absences, not new effects or a generic promise of
purity, fault freedom, ISR safety, hardware ordering, or no suspension.

(3) At this unsafe boundary the assertions are programmer-supplied trusted
contracts, not independently verified Sec callable guarantees. Preserve
inline-assembly trust provenance for every asserted fact and its users.
Reject known contradictions, including known resolved callable effects.
Where a consumer requires a stronger proof than this trust origin can
provide, follow the existing effect/ISR/stack trust rules.

(4) Absent an attribute, preserve the existing conservative effect
classification and independently established facts. Attributes do not
erase the effects of Sec input/address/size expressions evaluated before
the assembly operation, or of other statements in the enclosing callable.
The compiler must not infer positive guarantees merely from mnemonics.

(5) Preserve existing lexical unsafe authorization, observable-by-default
behavior, and memory effects. There is no separate `effects:` section
and no new general attribute applicability to arbitrary Sec statements
introduced by MD-177.

## § 7. D6 — Precise memory footprints

(1) A separate `memory:` section declares the known memory footprint
of the assembly:

```sec
memory:
    read(source, length)
    write(destination, length)
    readwrite(buffer, size)
```

The first expression denotes the address; the second gives the byte
extent. `read` declares potentially read bytes, `write` potentially
written bytes, and `readwrite` both. These are footprint descriptions,
not Sec function calls or instructions that themselves access memory.

(2) Type-check address and size expressions under the existing address
operand and memory rules. Use the existing raw pointer/address
representations and ordinary Sec integer size type rules; no new
pointer type or implicit integer-pointer conversion is introduced.
Sizes are non-negative byte counts; expressions need not be compile-time
constants. Evaluate source expressions once before execution; retain
actual resolved values with the contract. Reject known invalid extents or
contradictory access claims. Do not equate an unknown extent, unknown
alias relation or unresolved address with disjoint or zero memory.

(3) A precise footprint is an unsafe declaration about actual possible
access. Retain the information in compiler memory/alias reasoning and
lowering wherever supported. Only claim precision that can be preserved
soundly, taking every entry and additional known or unknown effect into
account. Known writes invalidate affected proof facts; reads do not
become writes merely because they occur in assembly.

(4) `clobbers: memory` retains its existing unknown read/write meaning
and dominates any narrower information for conservative alias reasoning.
A precise footprint is not a hardware fence, atomic operation, or
permission to violate active loans, ownership, volatility, validity or
memory-ordering obligations. Calls or additional unknown effects that are
not covered by a sufficient contract must remain conservative.

(5) The `mem` operand form (§ 8) and this section serve distinct
purposes: target addressing/operand materialization versus the compiler's
semantic description of possible memory accesses. Neither automatically
confers the other's semantics.

## § 8. D7 — Operand-class-first named operands

(1) Existing fixed-register inputs remain valid:

```sec
inputs:
    rax(value)
```

The extended form uses the operand constraint first and a template-local
name before the colon for named inputs:

```sec
inputs:
    reg(src: value)
    imm(shift: 8)
    mem(data: ptr)
    addr(base: ptr)

outputs:
    reg(result: int64)
```

The forms are shown together to illustrate the grammar; a real target
template must use appropriate operands and satisfy its entire contract.

(2) Generic constraint categories:

| Name | Meaning |
|---|---|
| `reg` | Compiler-selected compatible register |
| `imm` | Compile-time immediate constant |
| `mem` | Target memory operand |
| `addr` | Target address operand |

The target defines supported classes, forms, widths, ranges, and
allocation restrictions. Additional target-defined constraint names follow
the same constraint-first form. They are not raw LLVM constraint strings.
For fixed register inputs the named form `rax(src: value)` uses that same
rule as well as the existing unnamed form. An unsupported constraint or
unsupported direction on the selected target is a mandatory diagnostic.

(3) Resolve and type-check input expressions before materialization.
The `imm` expression must meet the existing compile-time requirement
and the selected target's immediate restrictions. Apply the existing
direct-register operand types and width rules to register inputs and
outputs. Do not introduce implicit conversions or higher-level register
representations. A `mem` or `addr` operand must meet the target's
applicable address and operand restrictions.

(4) Outputs that expose a Sec value use the explicit type from § 2,
including compiler-selected or target-defined output register classes.
No immediate output, implicit memory-place mutation, in/out operand,
or new high-level aggregate/output representation is introduced here.
Direction-specific support is determined by the canonical target
contract.

(5) Template references use `{alias}`, for example `{src}` and
`{result}`. Named input, output and symbol aliases must have a unique
identity within one asm statement for unambiguous resolution. They are
not interpolated Sec expressions; resolve and substitute the declared
operand or symbol through target materialization, not arbitrary source
text concatenation. Existing literal register spellings remain usable.

(6) Preserve real target assembly syntax and local labels. Only declared
aliases are substituted as placeholders; other brace syntax remains
assembler text subject to normal target validation. Do not change
ordinary assembly's string-literal decoding or introduce a general
string-interpolation scheme. Where an alias would collide with required
literal target spelling, choose an unambiguous alias instead.

## § 9. Grammar synchronization

(1) Amend grammar.md § 65 rather than creating a second assembly grammar.
The following is the conceptual delta; reuse the canonical Sec productions
for identifiers, expressions, types, attributes, and contextual names.

```text
AsmStatement
    ::= ExistingApplicableAsmAttributes? AsmBody

AsmBody
    ::= "asm" StringLiteral
      | "asm" "(" StringLiteral ")"
      | StructuredAsm

StructuredAsm
    ::= "asm" "{" StringLiteral { AsmSection } "}"

AsmSection
    ::= AsmInputs
      | AsmOutputs
      | AsmClobbers
      | AsmSymbols
      | AsmStack
      | AsmMemory
      | Contextual("noreturn")

AsmInputs
    ::= Contextual("inputs") ":" { AsmInput [ "," ] }

AsmInput
    ::= ConstraintName "(" Expression ")"
      | ConstraintName "(" Identifier ":" Expression ")"

AsmOutputs
    ::= Contextual("outputs") ":" { AsmOutput [ "," ] }

AsmOutput
    ::= FixedRegisterName
      | ConstraintName "(" Identifier ":" Type ")"

AsmClobbers
    ::= Contextual("clobbers") ":" { Identifier [ "," ] }

AsmSymbols
    ::= Contextual("symbols") ":" { AsmSymbol [ "," ] }

AsmSymbol
    ::= Identifier "(" CanonicalSymbolReference ")"

AsmStack
    ::= Contextual("stack") ":" Expression

AsmMemory
    ::= Contextual("memory") ":" { AsmFootprint [ "," ] }

AsmFootprint
    ::= Contextual("read") "(" Expression "," Expression ")"
      | Contextual("write") "(" Expression "," Expression ")"
      | Contextual("readwrite") "(" Expression "," Expression ")"
```

(2) Semantic constraints distinguish an unnamed fixed-register input
from new named operand classes (which require a template alias), stack
constant requirements, existing named-output types, and admissible symbol
references. Do not invent a new Sec expression or type subgrammar. The
existing section separator and recovery rules remain in force; recognize
the new section headers and contextual standalone marker at section
boundaries. Retain old simple asm spellings. Multiple contradictory
declarations of a singleton contract or ambiguous alias are errors.

## § 10. Compiler, tooling and migration synchronization

(1) Integrate the correction into the owning rulebook without renumbering
existing sections. Update §§ 157(5), (7) and (8) to distinguish the
former implementation restrictions from the new explicit contracts.
Do not remove the remaining safety checks or unrelated prohibitions.
Update grammar.md § 65, attributes.md (applicability of the three
attributes to asm), effect_analysis.md §§ 67 and 96, and references in
unsafe, stack, ISR, target, FFI, linking, Semantic IR, Sec MLIR, formatter,
diagnostics and LSP as needed without duplicating their normative ownership.

(2) Parser/CST, formatter, Sema, target resolution, Semantic IR, Sec MLIR
verification, canonical native lowering and LSP consume the same resolved
contract and source identities. A new accepted form must not silently
degrade to an incorrect backend contract or take a second native track.
When target support or preservation is missing, fail closed with
an actionable diagnostic rather than reporting false support/proofs.

(3) Preserve existing source spans and diagnostic categories where
applicable. Describe violations using Sec types, declared operands,
symbol identities and target constraints; never expose raw backend
constraint spellings as the source remedy. The formatter retains
attributes and section spellings, and semantic fixes must not invent
output types from the old enclosing-return-type inference.

(4) Review all current asm examples, compiler fixtures and affected
library/platform sources for the intentional named-output syntax
migration. Correct named outputs according to the actual low-level
representation required. Follow repository ownership boundaries for
edits to Sec-owned library or platform source; report owner-action items
where write permission is absent. Do not migrate unrelated syntax.

(5) Add/extend regressions in the existing governance test matrix:
- Explicit mixed-width/mixed-kind output types; missing type, invalid
  kind and mismatched width; output visibility only after normal
  completion and unchanged enclosing function return.
- Symbol aliases, ordinary lookup and visibility, unresolved or ambiguous
  identities, address vs call, linking reachability and relocations,
  known ABI/effect violations, local label isolation, and LSP navigation.
- Stack byte bounds, restoration/alignment, missing or contradicted
  contracts, compiler live stack/red-zone preservation, and actual stack
  analysis contribution.
- Non-returning CFG and native terminator, no output, known fallthrough
  contradiction, existing ordinary-return/branch prohibitions, and
  unreachable-code diagnostics under current rules.
- Trusted effect attributes on asm, known contradiction, conservative
  absent claims, unchanged effects of pre-assembly Sec evaluation,
  provenance through the caller graph/ISR analysis and LSP, and preserved
  observability.
- Precise read/write/readwrite, overlapping or unresolved regions,
  dynamic extents, known invalid extent, unknown memory clobber dominance,
  borrow preservation, and sound lowering.
- Named register/immediate/memory/address operands across target plans,
  target class support, immediate constness/range, unknown and duplicate
  aliases, ordinary literal brace syntax, and exact logical widths.
- Format/reparse, invalid syntax recovery, CLI/LSP parity, Semantic IR and
  MLIR verification, native execution on supported targets, and relevant
  optimization/separate-compilation/cache regressions.

## § 11. Governance and closure

(1) Synchronize the seven existing open implementation IDs
PLAT-000263, PLAT-000264, PLAT-000265, PLAT-000269, PLAT-000277,
PLAT-000280 and PLAT-000282 under `platform.inline-assembly-v1`.
Retain their prior work and do not allocate duplicate IDs.

(2) D5 extends PLAT-000291's already implemented effect-propagation
slice with the newly accepted attribute source contract. Move that
point to partial while preserving its prior verification evidence; the
existing effect-propagation implementation is not invalidated.
Synchronize existing PLAT-000259 (cross-rulebook consistency) and
PLAT-000301 (regression matrix). Other integration responsibilities
remain with their canonical owners.

(3) The companion YAML is a merge supplement, not a replacement for
platform.yaml. Preserve unrelated points, their ownership and their
evidence. Do not mark the new source forms implemented based only on
this decision document. Close MD-177 in the active decision register
when the owning rulebooks and affected governance are synchronized,
following the register's own closure policy.

(4) MD-175 and PLAT-000303 remain independent; do not infer LLVM IR
syntax or implementation from MD-177.
