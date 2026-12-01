# MD-053 — Verified Effect Guarantees on Interface Method Requirements

- **Status:** Owner-approved design correction; pending rulebook integration and implementation verification
- **Created:** 2026-12-01
- **Last updated:** 2026-12-01
- **Document revision:** 1.0
- **Sec language version:** 0.1 (retained in 0.1.1)
- **Decision:** MD-053 — constraint-effect-contracts
- **Repository baseline:** `0f409db2ad11cc4df261156ccc0a2f66d1c7041a`
- **Affected rulebooks:** `rules/declarations/interfaces.md`, `rules/declarations/generics.md`, `rules/foundations/attributes.md`, `rules/foundations/grammar.md`, `rules/compiler/monomorphization.md`
- **Related decisions:** MD-030, MD-057, MD-138

## § 1 Scope and decision

**§ 1(1)** An interface method requirement may declare any combination of the existing verified effect guarantees `@noAlloc`, `@noPanic`, and `@noBlock`. These declarations are behavioral obligations of interface conformance and facts available to callers through the corresponding interface contract.

**§ 1(2)** The meanings of these guarantees remain those of `attributes.md` §§ 55–67 and their owning effect rulebooks. This correction introduces no new effect category, runtime effect check, attribute spelling, or general effect-polymorphism mechanism.

**§ 1(3)** A concrete implementation may provide stronger guarantees than the interface requires. It must not provide weaker guarantees. Explicit repetition of an interface attribute on the implementing method is not required if the compiler can verify the corresponding guarantee.

**§ 1(4)** These rules apply both to interface-constrained generic calls and to calls through valid borrowed interface views. They do not introduce owned interface values, new dispatch mechanisms, or new receiver modes.

## § 2 Syntax and attribute attachment

**§ 2(1)** The three permitted attributes attach to an individual interface method requirement, before that requirement's ordinary declaration. Each attribute occupies its own line in canonical formatting.

```sec
interface Counter {
    @noAlloc
    @noPanic
    @noBlock
    fn Value() int
}
```

**§ 2(2)** The permission applies to every already legal interface method category, including shared, mutable and static methods. It does not independently legalize a method category or ownership form not permitted by the active interface rules.

```sec
interface Resettable {
    @noAlloc
    mut fn Reset() void
}

interface Factory {
    @noBlock
    static fn Create() Self
}
```

**§ 2(3)** Amend `grammar.md` § 27 without renumbering its existing paragraphs. Replace the `InterfaceMethod` production with the following factored production, preserving the existing method alternatives and all existing semantic restrictions:

```text
InterfaceMethod
    ::= { InterfaceEffectGuarantee } InterfaceMethodDeclaration

InterfaceEffectGuarantee
    ::= "@" "noAlloc"
      | "@" "noPanic"
      | "@" "noBlock"

InterfaceMethodDeclaration
    ::= "fn" MethodSignature
      | "mut" "fn" MethodSignature
      | "->" "fn" MethodSignature
      | "static" "fn" MethodSignature
```

The production is a grammatical description of existing attribute tokens, not a change to lexical tokenization. A shared parser may parse the general attribute syntax and validate the permitted attachment in Sema, provided the same source acceptance and diagnostic behavior are achieved. The existing `MethodSignature` and execution-requirement clauses are unchanged.

**§ 2(4)** The attribute list is normalized according to the existing attribute rules. Attribute order does not change the declared effect set. Existing duplicate-attribute validation remains applicable.

**§ 2(5)** This correction is limited to interface method requirements. It does not permit these attributes on complete interface declarations, properties, property accessors, events, generic parameters, or function types. Existing valid body-bearing attribute placements, including MD-030, remain unchanged. Other interface attribute placements require separate normative authorization.

## § 3 Conformance and proof

**§ 3(1)** Let `G` be the set of verified effect guarantees explicitly declared on the resolved interface method requirement. Let `P` be the set of guarantees that the compiler can establish for its concrete implementation under the applicable semantic context and CompilationPlan. Conformance requires `G ⊆ P`, in addition to all existing signature, receiver, ownership, visibility and execution-requirement compatibility rules.

**§ 3(2)** For each member of `G`, the compiler shall verify the implementation using the same transitive proof obligations as a corresponding explicit attribute on a concrete callable body. Merely declaring the attribute is not proof. Failure to establish any required guarantee invalidates that conformance, including when the type has no current caller using the interface.

**§ 3(3)** Proof includes the reachable operations, calls, compiler-generated behavior and cleanup covered by the owning effect rulebooks. Unknown effect facts do not prove a guarantee. A possible effect does not become permitted merely because it occurs in a generic specialization, an unsafe region, or through an FFI boundary. Existing trusted-fact rules remain authoritative.

**§ 3(4)** A guarantee may be established by analysis without an explicit attribute on the concrete method. A concrete method's separately declared guarantees remain independently verified, whether or not an interface requires them.

```sec
interface Measurable {
    @noAlloc
    @noPanic
    @noBlock
    fn Value() int
}

type Reading struct {
    value: int
}

impl Reading implements Measurable {
    fn Value() int {
        return self.value
    }
}
```

This conformance is valid when the body and its complete invocation effects satisfy all three guarantees. No additional attribute is required on `Reading.Value`.

**§ 3(5)** Guarantees on a generic interface requirement or generic implementing method apply for every valid substitution of the relevant parameters. Template proof shall use only facts established by its contracts; proof of one concrete specialization cannot substitute for a required universal guarantee. Existing specialization-specific proof may refine concrete inferred effects, not excuse a failed explicit contract.

**§ 3(6)** Effect guarantees are postconditions on permitted invocation effects, not additional caller requirements. Their compatibility is independent of the MD-138 `require(...)` implication check. Neither a stronger guarantee nor a weaker execution requirement may compensate for incompatibility in another part of the member contract.

## § 4 Interface inheritance and constraint resolution

**§ 4(1)** Inherited interface method requirements retain their declared effect sets. A derived interface does not silently remove or add guarantees to an inherited method.

**§ 4(2)** For purposes of the existing duplicate/conflicting inherited requirement rule in `interfaces.md` § 5, the normalized declared guarantee set is part of semantic requirement identity. Otherwise identical inherited requirements with different effect sets are not semantically identical and are rejected under that rule. Equal sets with different attribute ordering remain equivalent.

**§ 4(3)** This is not a new inheritance-merging mechanism. The compiler shall not synthesize a union or intersection of effect sets to resolve incompatible inherited requirements. The existing member resolution and ambiguity rules also remain authoritative for multiple generic constraints (`generics.md` §§ 11–14).

**§ 4(4)** When a concrete method independently implements requirements from several interfaces, it must satisfy every applicable conformance obligation. This does not merge the public contracts of those interfaces. A call through one interface sees its own resolved member contract.

**§ 4(5)** Effect guarantees do not distinguish overloads. They must not be used to select an otherwise ambiguous method or overload, or to change the existing overload signature rules.

## § 5 Calls through abstract contracts and specialization

**§ 5(1)** A call through a resolved interface method requirement may use the guarantees explicitly declared by that requirement. This applies to generic-constraint dispatch and to valid interface-view dispatch. A guarantee not declared there is not available merely because a currently known implementation happens to satisfy it.

```sec
interface Counter {
    @noAlloc
    fn Value() int
}

@noAlloc
fn Read[T: Counter](counter: ref T) int {
    return counter.Value()
}
```

**§ 5(2)** The declaration above permits verification of the call against `@noAlloc`. The enclosing callable's complete effects, including argument evaluation, dispatch-related operations and cleanup, must also satisfy the guarantee. The interface method guarantee does not cover unrelated caller-side operations.

**§ 5(3)** In the absence of a declared guarantee, the abstract call does not acquire that guarantee from the interface contract. Independent proof may establish a fact where the concrete callee is statically known and the existing effect analysis permits such proof. Unknown abstract effects remain unknown, rather than being assumed absent.

**§ 5(4)** `monomorphization.md` §§ 5.4 and 12.5 remain authoritative. Template checking must use the resolved generic contracts without demanding all possible concrete instantiations. A concrete specialization may refine an inferred effect summary using stronger verified facts. No specialization or shared physical body may weaken a declared guarantee or bypass its verification.

**§ 5(5)** Guarantees do not change Result/Option propagation, panic semantics, allocation failure semantics or cancellation behavior. For example, an explicit error result is not itself a panic, and a fallible allocation is still allocation. All existing rules defining the scope of each guarantee continue to apply.

## § 6 Frontend, semantic facts, diagnostics and tooling

**§ 6(1)** The parser, AST/CST and formatter shall preserve per-method attribute attachment. Semantic resolution shall retain the canonical interface identity, resolved member identity, normalized guarantee set, and relevant generic substitutions. Conformance proof shall bind the implementation and verified obligations to those identities, not to the member's spelling alone.

**§ 6(2)** Effect analysis and downstream semantic consumers shall distinguish a declared abstract contract from a concrete inferred or verified effect fact. Semantic IR, imported semantic metadata and specialization machinery shall preserve the contract information where required by existing effect-analysis and lowering boundaries. Stale or incompatible proof data shall not satisfy a guarantee.

**§ 6(3)** Failure to satisfy an interface guarantee is a mandatory compile-time error. The primary diagnostic should identify the implementation/conformance and the unsatisfied guarantee. Related locations should identify the interface requirement and, when available, the operation or unknown callee preventing proof. Distinguish invalid attachment, incompatible inherited requirements, and an effect proof failure using their existing diagnostic classes.

**§ 6(4)** Use existing suitable diagnostic definitions. If a distinct diagnostic is necessary, allocate a stable ID through `rules/tooling/diagnostics.md`; no unverified numeric ID is assigned by this correction. A diagnostic must not suggest repeating an attribute as though that alone would establish the guarantee.

**§ 6(5)** LSP hover and related navigation shall show declared interface effect guarantees separately from stronger concrete inferred facts where those facts are available. Formatter output retains the attributes on their own lines and must not add, remove, relocate or weaken guarantees automatically.

**§ 6(6)** No runtime attribute check, runtime effect flag, extra dispatch kind, or effect-dependent ABI representation is introduced by this decision. An existing interface dispatch or generic lowering must preserve the verified semantic obligations.

## § 7 Rulebook and governance integration

**§ 7(1)** Integrate this correction without renumbering existing normative paragraphs. Update the rulebook headers and add an MD-053 cross-reference at each amended location. Suggested integration points:

| Canonical rulebook | Existing location | Required integration |
| --- | --- | --- |
| `rules/declarations/interfaces.md` | §§ 2, 5, 6, 7 | Method attachment, inheritance identity, conformance proof and abstract-call effects |
| `rules/declarations/generics.md` | §§ 11–14 | Use of verified requirement effects and constraint satisfaction |
| `rules/foundations/attributes.md` | §§ 55–67, 68 | Retain effect definitions; extend permitted targets explicitly in § 68 |
| `rules/foundations/grammar.md` | § 27 | Add method-level attribute syntax and validation reference |
| `rules/compiler/monomorphization.md` | §§ 5.4, 12.5 | Make declared member guarantees available to template verification; retain universal proof |

**§ 7(2)** Replace the outstanding MD-053 reservation in the MD-138 amendment to `interfaces.md` § 6 with a reference to the integrated guarantee rules. Do not alter the already defined execution-requirement semantics or language-version staging of MD-138.

**§ 7(3)** Record MD-053 as resolved after normative integration according to the repository's existing decision-ledger conventions. The design decision is separate from implementation completion.

**§ 7(4)** Update the existing governance items for interface conformance, generic constraints, grammar, verified effect attributes and effect analysis, including `frontend.allocation` in `governance/allocation.yaml` where applicable. Record actual code and test evidence in their owning fragments. Do not invent a new governance ID if an existing owner covers the work. Do not mark the independent concrete specialization effect-analysis gap as implemented solely because MD-053 is resolved.

**§ 7(5)** All implementation statuses and test results require actual verification. No compiler implementation, repository modification or test execution is claimed by this design correction.

## § 8 Required conformance coverage

**§ 8(1)** Test the following cases across the applicable frontend and semantic-effect paths. Tests referring to effects must use operations that are canonically classified under the existing effect rulebooks. Cases depending on a particular version or supported target run under the corresponding valid CompilationPlan.

| ID | Case | Expected outcome |
| --- | --- | --- |
| MD053-T01 | Interface method with no guarantee | Existing behavior unchanged |
| MD053-T02 | Shared method with `@noAlloc` | Valid attachment |
| MD053-T03 | Shared method with `@noPanic` | Valid attachment |
| MD053-T04 | Shared method with `@noBlock` | Valid attachment |
| MD053-T05 | All three attributes on one method | Valid combined contract |
| MD053-T06 | Mutable method with guarantee | Valid attachment; receiver rules unchanged |
| MD053-T07 | Static method with guarantee | Valid attachment |
| MD053-T08 | Reordered guarantee list | Same normalized contract |
| MD053-T09 | Duplicate attribute | Existing duplicate validation |
| MD053-T10 | Guarantee on entire interface | Reject unsupported attachment |
| MD053-T11 | Guarantee on interface property or accessor | Not authorized by MD-053 |
| MD053-T12 | Unsupported attribute on method requirement | Reject unless separately authorized |
| MD053-T13 | Concrete method proves required effect without annotation | Conforms |
| MD053-T14 | Concrete method repeats and proves attribute | Conforms |
| MD053-T15 | Concrete method proves additional effects | Conforms; public interface unchanged |
| MD053-T16 | Concrete method allocates despite `@noAlloc` | Reject conformance |
| MD053-T17 | Concrete method can panic despite `@noPanic` | Reject conformance |
| MD053-T18 | Concrete method can block despite `@noBlock` | Reject conformance |
| MD053-T19 | One of several required guarantees fails | Reject conformance |
| MD053-T20 | Annotated implementation has unknown effect | Reject guarantee proof |
| MD053-T21 | Invalid conformance never called | Reject nevertheless |
| MD053-T22 | Required effect violated in transitive call | Reject conformance |
| MD053-T23 | Required effect violated by generated cleanup | Reject conformance |
| MD053-T24 | Unsafe/foreign call with insufficient effect facts | Reject guarantee proof |
| MD053-T25 | Fallible allocation under `@noAlloc` | Reject guarantee proof |
| MD053-T26 | Explicit error result with otherwise panic-free invocation | Does not itself violate `@noPanic` |
| MD053-T27 | Generic template calls member declaring required guarantee | Accept if remaining effects satisfy guarantee |
| MD053-T28 | Generic template calls abstract member with missing guarantee and no independent proof | Reject explicit guarantee |
| MD053-T29 | One specialization happens to satisfy missing template guarantee | Does not repair invalid template contract |
| MD053-T30 | Concrete specialization refines an inferred effect | Accept under existing proof rules |
| MD053-T31 | Generic interface instantiation with valid effect proof | Accept conformance |
| MD053-T32 | Generic implementation fails universal guarantee | Reject required guarantee |
| MD053-T33 | Valid interface-view dispatch through declared guarantee | Contract usable for call proof |
| MD053-T34 | Interface-view call with stronger concrete but undeclared guarantee | No abstract guarantee inferred from implementation alone |
| MD053-T35 | Argument evaluation violates enclosing guarantee | Reject enclosing guarantee |
| MD053-T36 | Inherited requirement retains effect set | Accept and preserve |
| MD053-T37 | Identical inherited requirements with equal normalized sets | Existing identical-requirement rule |
| MD053-T38 | Otherwise identical inherited requirements with different sets | Reject conflict |
| MD053-T39 | One method independently implements two interfaces | Verify both obligations |
| MD053-T40 | Multiple constraints with ambiguous member resolution | Existing ambiguity rule; no effect-based disambiguation |
| MD053-T41 | Overloads differing only in effect guarantees | Reject as overload discriminator |
| MD053-T42 | Compatible effect set but incompatible receiver or parameter mode | Reject conformance |
| MD053-T43 | Compatible guarantee but incompatible `require(...)` | Reject conformance in MD-138-enabled version |
| MD053-T44 | Formatter round trip of attributed interface | Preserve attachment and meaning |
| MD053-T45 | LSP hover of attributed requirement | Display declared effect set |
| MD053-T46 | Diagnostic on failed proof | Identify requirement and failed guarantee; mandatory Error |
| MD053-T47 | Stale imported proof or incompatible plan | Reject proof reuse |
| MD053-T48 | Semantic IR/specialization with verified contract | Preserve facts without introducing runtime effect mechanism |

**§ 8(2)** Completion requires integrated rulebook text and tests demonstrating both positive and negative conformance, template analysis, abstract dispatch, tooling and the applicable semantic/lowering boundaries. The test inventory above is a requirement, not evidence that these tests already exist or pass.

## § 9 Interpretation and scope notes

**§ 9(1)** The version scope is chosen as Sec 0.1 because the affected guarantees and generic interface constraints are already active there; this correction is also retained in 0.1.1. MD-138 compatibility tests apply only when its separately approved version is enabled.

**§ 9(2)** Exact grammar integration and preservation of existing inheritance/overload rules are direct consequences of the approved method-contract design. No property-accessor contract expansion, generalized callable effect type, owned interface value, or additional effect attribute is decided here.

**§ 9(3)** MD-053 is resolved at the design level by §§ 1–8. Repository integration, implementation and verified coverage remain separate tasks.
