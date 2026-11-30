# MD-123 — Returning a reference carried by a heterogeneous parameter pack

- **Document revision:** 1.0
- **Date:** 2026-11-30
- **Status:** Owner-approved; existing normative rules confirmed; integration pending
- **Language versions:** Sec 0.1 and 0.1.1
- **Decision:** MD-123 (`returning-a-pack-element-directly`)
- **Classification:** Localized clarification; no new language feature
- **Repository baseline:** `fb92bceeff678023c746762aa7d7d37b451b13b4`
- **Governance owner:** Existing MD-117 pack-provenance coverage, `interprocedural.lifetime-analysis`, with the existing generic-template and return-type checks
- **Related decisions:** MD-117, MD-119

## § 1. Resolution

§ 1(1) Close MD-123 using alternative A in `missing-decisions.yaml`: retain the existing rules. The question does not require a new return-type facility, a new generic constraint, or an exception to template validity.

§ 1(2) Permission to return a reference carried by a parameter pack establishes a possible lifetime and provenance path. It does not establish that the reference is assignable to the callable's declared return type. Both requirements must hold independently.

§ 1(3) The following declaration is invalid:

```sec
fn First[...T](values: ...ref T) ref int {
    return values[0]
}
```

The generic declaration does not establish that position zero has referent type `int`. A heterogeneous pack may also be empty. Knowing the index at compile time does not establish the element's type or the existence of that position for every admissible pack. The return-type mismatch is sufficient to reject this declaration.

§ 1(4) Report the template-independent error at the generic declaration, even if no specialization is requested or every observed call happens to pass a reference to an `int` as its first argument. Monomorphization does not retroactively establish an undeclared type guarantee. This clarification does not change the existing rules for operations that are legitimately resolved per concrete pack specialization.

## § 2. Existing valid expression of the intent

§ 2(1) An explicit leading generic parameter establishes the result type without introducing any new pack syntax:

```sec
fn First[T, ...R](first: ref T, rest: ...ref R) ref T {
    return first
}
```

The leading parameter establishes both the required argument and its type. The remaining pack may be empty. Returned-reference provenance and ordinary borrow rules still apply.

§ 2(2) When a concrete `int` reference is required, a named leading parameter may establish that requirement explicitly:

```sec
fn FirstInt[...R](first: ref int, rest: ...ref R) ref int {
    return first
}
```

§ 2(3) Forwarding a pack to a callable with an established return type remains governed by the existing call, spread, specialization and reference-provenance rules. No forwarding operation may bypass those rules.

## § 3. Normative authority and scope

§ 3(1) The existing authorities are sufficient:

| Rulebook | Existing rule |
| --- | --- |
| `rules/declarations/functions.md` § 12 | The returned expression must be assignable to the declared return type. |
| `rules/declarations/functions.md` § 38A(2), (4), (5), (8) | Ordered heterogeneous packs, potentially empty; compile-time positional access; specialization rules; carried-reference provenance; no synthesized common return type. |
| `rules/declarations/generics.md` § 16A(1)–(5) | Type-pack identity, permitted positions, per-element operations, and exclusion of return-type packs. |
| `rules/compiler/monomorphization.md` §§ 5.1–5.3, 20.2 | Template validity precedes specialization; concrete arguments cannot repair a template-independent error; diagnose at the declaration. |
| `rules/memory/references.md` §§ 3.4(10), 9(11) | Distinction between carried references and pack storage; returned-reference origin and authority. |

§ 3(2) No new grammar, return-type inference, position-dependent type expression in a signature, implicit conversion, runtime type check, type erasure or lifetime annotation is authorized. Do not introduce a blanket prohibition on returning references carried by packs. The existing reference rules continue to permit a return or forwarding operation when both type compatibility and provenance are established.

§ 3(3) No normative rulebook rewrite is required. If an explanatory cross-reference is useful, add one to the existing return-type or pack-provenance paragraph without renumbering existing paragraphs or changing their meaning.

## § 4. Conformance and diagnostics

§ 4(1) Add or retain the negative conformance test in § 1(3). It must fail semantic analysis at the declaration, including in a compilation unit without a call to `First`. It must not pass solely because a particular call has a first argument of type `ref int`.

§ 4(2) Retain positive coverage of the leading-parameter form in § 2(1), including an empty trailing pack and a heterogeneous trailing pack. The returned reference must preserve the actual caller-side origin of `first`. The concrete leading-parameter form in § 2(2) must accept compatible arguments and reject an incompatible first argument under ordinary call typing.

§ 4(3) Retain existing negative coverage for references into pack-owned storage escaping the invocation, expired origins and illegal mutable-reference authority. These are independent lifetime failures, not substitutes for the return-type diagnostic.

§ 4(4) Use the existing return-type or generic-template diagnostic family. Explain that the declared generic contract does not establish `ref int` for the selected pack element; suggest an explicitly typed leading parameter where appropriate. No new diagnostic identifier is allocated by this confirmation.

## § 5. Integration and governance

§ 5(1) Mark MD-123 closed/decided using the established status convention in `missing-decisions.yaml` after integrating this record. Record that the existing rules already resolve the question, with references to § 3(1) of this document. Archive the confirmation using the existing applied-correction workflow.

§ 5(2) Reconcile the existing MD-117 pack-provenance and generic/return-analysis governance entries with the actual test evidence. Do not create a parallel implementation owner or mark broader pack, lifetime or monomorphization implementation complete solely because this decision is closed.

§ 5(3) No compiler changes are required if the existing rejection and positive cases already conform. Verify with the relevant semantic-analysis and lifetime tests. This document confirms the normative decision only; test execution, repository integration and implementation-status reconciliation have not been performed as part of its preparation.
