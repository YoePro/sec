# BUG-000065 — Callee Arena Reset missed through an explicit `ref mut` argument

## Status

Fixed, 2026-11-30.

## Report and reproduction

Found while preparing P19-20 parameter Arena lowering. A callee that resets
its `ref mut Arena` parameter is summarized (`ArenaParameterResets`), and a
caller passing the Arena as `Fill(mem)` advances its epoch, so a later use of
an earlier allocation is rejected. Passing the same Arena as an explicit
borrow, `Fill(ref mut mem)`, skipped the summary: the caller kept using an
allocation after the callee's Reset without any diagnostic.

```sec
fn Wipe(arena: ref mut Arena) void {
    arena.Reset()
}

fn F() Result[int64, AllocationError] {
    let mut buffer: byte[256]
    let mut arena := Arena.FromBuffer(ref mut buffer[..])
    let cell := try arena.New[int64]()
    Wipe(ref mut arena)
    return Ok(*cell)    // accepted before the fix
}
```

## Expected behavior and scope

`rules/memory/arena.md` §§ 36, 44 and 68(3)-(4): a call that may Reset the
caller's Arena advances its epoch and invalidates earlier allocations, however
the Arena reference is spelled at the call. Owner: `lowering.sec-mlir-package19`
(P19-20 Reset dependency).

## Resolution

`applyCalleeArenaParameterResets` unwraps an explicit mutable `ref mut`
argument to its Arena binding before applying the callee summary.
Regression: `TestCalleeArenaResetInvalidatesCallerAllocations` case
"explicit borrow".
