# Call-spread borrow and provenance audit

Owner: `frontend.spread-validity-and-ownership` in `declarations.yaml`.
Audited: 2026-11-20; per-element support completed 2026-12-27. Defect: `BUG-000031`.

The audit covers prepared call arguments, not struct/array literal spread.
The contracts are `rules/declarations/spread.md` §§3–4,
`rules/memory/borrowing.md` §§15.2–15.5, and
`rules/memory/lifetime_analysis.md` §28.

## Findings and resolution

1. `validateCallArgumentBorrows` skipped every prepared slot. Thus
   `Exclusive(values, values...)` could borrow `values` exclusively for the
   first parameter and still read it to prepare later scalar copies. Sema now
   consumes the source/slot plan before borrow commit and checks each spread
   source read against earlier exclusive reservations. Referenced sources use
   their canonical referent Place, including field projections, rather than a
   reference holder's storage. One source occurrence produces at most one read
   conflict, regardless of its expansion count. The diagnostic is the existing
   mandatory `S1161`, with the earlier argument as its related source.

2. Prepared slots were also skipped by the returned-origin checks, which saw the
   repeated whole array or pack. An element that holds a reference or a callable
   is now named by its own index of the source, `source[i]`, so it has the origin,
   the call borrow and the returned dependency of the same element written out.
   The source is still evaluated once. In a source whose length is known only at
   run time, the element stands for any element, and every argument from the
   spread onward may supply a later pack position. An index known only at run
   time may likewise select any argument of a pack.

   A parameter that borrows a plain element (`ref int` from an `int[2]`) is an
   ordinary source error, `S1169`: spread does not invent implicit borrows
   (`spread.md` §4.3).

3. Expected-type generic overload selection passed runtime-segment flags to
   ownership/reference helpers where prepared-value flags were needed. That
   path now uses the same prepared flags as ordinary overload selection, so a
   consuming generic destination receives copies and cannot consume the
   original fixed array.

4. Declared heterogeneous-pack forwarding uses its existing separate
   specialization, loan and returned-origin machinery. It does not enter the
   ordinary prepared-slot bypass. Its whole-pack source-origin sets remain
   conservative, and its owned/shared/exclusive forwarding regressions remain
   part of verification. No independent lifetime engine was added.

5. A computed spread source such as `Snapshot(values)...` is checked like any
   other argument: its accesses end before the call, so it may read what an
   earlier argument borrows, and it is rejected with `S1162` when it relocates or
   ends that storage. Empty spreads retain their source evaluation despite
   supplying no slots, at their original position.

## Coverage

| Case | Result |
| --- | --- |
| Exclusive earlier argument, overlapping fixed-array source | `S1161` |
| Exclusive earlier argument, overlapping struct field source | `S1161` |
| Exclusive earlier argument, overlapping runtime slice source | `S1161` |
| Shared earlier borrow and scalar copies | Accepted |
| Scalar copies prepared before a later exclusive argument | Accepted |
| Distinct arrays or disjoint struct fields | Accepted |
| Duplicate scalar spreads, homogeneous forwarding and whole-pack transfer | Accepted |
| Expected-type consuming generic call followed by original-array use | Accepted |
| Element with a stored reference or a callable | Origin of the element, as written out |
| Plain element into a `ref` or `ref mut` parameter | `S1169` |
| Computed source evaluated after a borrowed argument | Accepted, or `S1162` when it relocates the borrowed storage |
| Fixed array spread through a reference | Accepted; runs natively |

The new source fixtures run at Interactive, Standard and Deep depth on both
32-bit and 64-bit plans. CLI check/IR and unsaved LSP tests retain the same
diagnostic identities and source links. Existing pack/reference regressions
cover the separate forwarding path.

Semantic IR and native code read a fixed array through a reference once and copy
its elements. An array whose elements are references stops at a named boundary
until stored references have a native representation, as the same array does
without a spread. Runtime homogeneous packs belong to the pack items of
`declarations.yaml`.
