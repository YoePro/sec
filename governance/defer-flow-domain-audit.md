# Defer registration and cleanup-time Sema state

Owner: `frontend.defer-cleanup-state-isolation` in `control_flow.yaml`.
Audit completed 2026-12-10 against `Analyzer`, `analyzeDeferStatement`, block,
branch, loop, assignment, reference, callable and resource producers.

Rules: `rules/control-flow/defer.md` §§8–11, 24, 26–30;
`rules/memory/borrowing.md` §21; `rules/errors/panic.md` §§15.6, 15.8;
`rules/analysis/closure_analysis.md` callable value flow;
`rules/compiler/semantic_ir.md` cleanup plans.

## Boundary

Registering a defer does not execute its body. The body checker validates an
available, definitely initialized entry environment, records future dependencies
and analyzes the body's own sequential effects. Ordinary continuation resumes
with its original execution state plus pending deferred-use borrow records.
Values in mutable captured Places are read at cleanup, after later writes.
An immutable value or a declared type contract remains usable; a registration-
time branch observation is not itself a cleanup-time proof.

The audit distinguishes mutable execution state from source-keyed analysis
results. Rolling back all Analyzer maps would erase the body, its diagnostics,
its call graph and the facts required by Semantic IR.

## Domain inventory and disposition

| Domain / fields | Registration versus cleanup disposition |
| --- | --- |
| Lexical bindings: `symbols`, `constInts` | A child symbol layer and copied integer constants isolate writes. Immutable constants remain; mutable registration values are forgotten on body entry. The parent layer/map is restored directly, without merging future writes. Mutable function identities/target sets are widened when the function-wide stability owner cannot establish stability. |
| Definite assignment: `assigned` | Copy the registration state for entry validation, update only the copy, restore the original. A later initialization cannot legalize an uninitialized captured read at registration (§26). |
| Ownership: `moved`, `availabilityStates` | Deep-copy existing Place state/reasons. Body moves/discards are validated locally and do not end current ownership. `incomingMoves` now has a copied map so future assignment cannot replace ordinary read provenance. Source-keyed `moveSources`, `placeUses`, `discardStates`, transfer plans and destinations remain published. |
| Borrow authority/origins: `borrows`, `localRefContainers` | Deep-copy records and origins. After checking, append only captured outer Place/reference-holder dependencies to the original borrows. Body-created holders and ended borrows do not leak. `resolvedPlaces`, reference plans/uses, expression origins and source-keyed lifetime/tooling records remain facts of their respective source operations. |
| Current resource lifecycle: `closedResources` | Copy for body checking and restore current execution for continuation. Completed 2026-12-11: binding-qualified lifecycle records independently track executed resolution and guaranteed ordinary-exit resolution. A validated defer contributes only the latter; independent meets retain mixed immediate/deferred coverage without making a pending join release current child retention. Early returns check the state at that exit, before later registrations. Generalized cleanup effects and actual cleanup-edge execution remain separate. |
| Child Arena retention: `spawnArena` | Copy retentions, their shared list/index identity, completions, pending spawns, handle and bound maps. Future moves/completions stay local, while the copied entry keeps dependencies needed to reject unsafe operations inside cleanup. Restore the original pointer. Current retention queries use executed resolution only; future cleanup guarantees satisfy invocation exit checks separately. |
| Arena epochs: `arenaGenerations`, `deferArenaEntries` | Copy generations, enter deterministic symbolic cleanup epochs and restore both entry maps. Deferred direct Reset/Release sites remain in `ResolvedDeferPlan`; they are not executed at registration. `currentArenaParameterResets` intentionally accumulates the enclosing invocation's may-reset summary: the invocation does perform its registered cleanup before returning. |
| Value/proof validity: `activeConditionFacts`, `conditionBindingVersions`, `conditionProofBarrier`, `arrayIndexMutationEpoch`, `arenaHeadroomBarrier`, `deferFactBase` | Start body path facts empty, use copied binding versions, restore all versions/barriers/facts after checking even on error. Body-local assertions and guards still prove following operations. Arena observation/binding maps, reset outcomes, advisories and headroom plans remain source-keyed records; no outer active fact is promoted into cleanup proof. |
| Loop constants: `firstIterationConsts`, `firstIterationDepth` | Start a new empty first-iteration domain and restore the outer domain. A future assignment cannot delete or advance the ordinary loop's first-iteration values. `blockExitConstInts`/`blockExitKnownVariants` are source-block results, not current continuation state. `firstIterationBranchDepths` has balanced lexical entry/exit in its owning branch checker. |
| Callable flow: `nestedCallableWrites`, `incomingMoves` | Copy maps and write-list storage; restore after checking. Future callback assignment cannot widen a current callback read or overwrite current ownership origin. `currentStableBindings`, `currentVersionTrackedBindings` and `loopWrittenNames` are read-only function-wide inputs, not executed assignments. Source-keyed target/closure facts and `staticWriteFacts` remain callable summaries. |
| Active iteration: `activeCollectionIterations`, `activeIterationDependencies`, `loopBreakFrames`, `loopBackedgePlaces`, `loopStarts` | Enter with no enclosing execution-loop context; a deferred body does not execute while the registering loop is iterating. Its own loops install their own contexts. Restore the enclosing contexts afterwards. Keep lexical `loopDepth`/`scopeDepth` for registration multiplicity, diagnostics and declaration identity; defer transfer restrictions still reject break/continue/fallthrough. |
| Cleanup model: `cleanupIdentities`, `cleanupScopes`, `cleanupDefers`, `cleanupFlow`, owned cleanup registration/assignment/cancellation maps | Retain source/action identities and plans, rather than rolling them back as runtime state. The body has its own callable root; scope entry/exit restores `currentCleanupScope`. Exits/try sites name their invocation. Body records do not register executed cleanup in the parent. P17 consumers still own physical execution and loop instances. |
| Callable/checking context: `currentCallable`, `inDeferBlock`, `deferOuterSymbols`, `deferCaptures`, `blockFrameBase` | Save/restore explicitly; body has its own callable and captures. Block result channels cannot escape into enclosing frames. `statementFrames`, unsafe contexts, match/try bindings, allocation contexts and temporary expression modes have balanced lexical push/pop in their existing owners. Return metadata remains available to diagnose forbidden transfer, not to propagate a deferred return. |
| Registries, source facts and diagnostics | Type/generic/CTE caches, binding/Place identity allocators, resolved expression/statement/construction/iteration/resource plans, call graph and effects, reference/escape/parameter summaries, definition journals and diagnostics intentionally survive. They describe checked code or the complete invocation, not operations executed at defer registration. Pending collection transactions are keyed by the exact call expression; body calls cannot consume another call's transaction. |

## Confirmed defects repaired by the audit

The checker previously allowed a deferred assignment/call to invalidate the
ordinary continuation's proof versions, and a deferred callable assignment to
pollute its target set. It also imported registration-time branch/constant and
mutable callable evidence into cleanup. The focused implementation now isolates
those domains, loop context, incoming-move provenance and child-retention records.

`defer_flow_isolation_test.go` and the source fixtures under
`testdata/control_flow/defer_flow_isolation/` cover both directions: valid
continuations retain proofs and callable identity, while a future assertion or
call cannot rely on a mutable value observed at registration. Tests also cover
fresh body guards, error recovery without a published invalid plan, mutable
integer replacement before cleanup, deep-copy alias
coherence and restoration of every auxiliary domain after body checking.
Existing defer/Arena/borrow/ownership regressions cover the original copied
domains and retained pending-use restrictions.

## Existing implementation boundaries

The audit and current-versus-future resource lifecycle separation are complete,
not cleanup execution. The owner's remaining items continue to cover generalized
resolved Sema/Semantic IR effects and cleanup-edge Arena/resource invalidation.
The existing `frontend.defer-v2` owner retains physical lowering and complete
cross-layer regression coverage. No new syntax, cleanup order, panic/unwind
policy or runtime behavior is defined here; no new missing decision is needed.
