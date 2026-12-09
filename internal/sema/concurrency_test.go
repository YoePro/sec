package sema

import "testing"

// rules/concurrency/tasks.md section 16: awaiting Task[T] consumes the handle
// and produces the complete TaskOutcome[T], never a flow-dependent bare T.
func TestSpawnAwaitAndTaskOutcomeType(t *testing.T) {
	input := `
module main

fn Calculate() int {
    return 42
}

fn Run() void {
    let work := try spawn Calculate() { Err(_) => { return } }
    let outcome := await work
    discard outcome
}
`

	analyzer, errors := analyzeSourceWithAnalyzer(t, input)
	assertSemaErrors(t, errors, nil)
	outcome := analyzer.completionSymbols.get("outcome").Type
	if got := typeDisplayName(outcome); got != "TaskOutcome[int]" {
		t.Fatalf("wrong await outcome type. got=%q", got)
	}
	if len(outcome.UnionVariants) != 4 || outcome.UnionVariants[0].Payload == nil || outcome.UnionVariants[0].Payload.Kind != IntType {
		t.Fatalf("TaskOutcome[int] variants = %+v, want Completed(int) plus three terminal alternatives", outcome.UnionVariants)
	}
}

// rules/concurrency/tasks.md sections 11-12: a task function's Result remains
// nested inside Completed and is not reclassified as task execution failure.
func TestSpawnAwaitPreservesNestedResultReturnType(t *testing.T) {
	input := `
module main

enum IOError error {
    Invalid,
}

fn Load() Result[int, IOError] {
    return Ok(1)
}

fn Run() void {
    let work := try spawn Load() { Err(_) => { return } }
    let outcome: TaskOutcome[Result[int, IOError]] := await work
    discard outcome
    return
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, nil)
}

func TestSpawnKindModifiersResolveHandleTypes(t *testing.T) {
	input := `
module main

fn Calculate() int {
    return 42
}

fn Run() void {
    let taskHandle := try spawn task Calculate() { Err(_) => { return } }
    let threadHandle := try spawn thread Calculate() { Err(_) => { return } }
    let outcome := await taskHandle
}
`

	analyzer, errors := analyzeSourceWithAnalyzer(t, input)
	assertSemaErrors(t, errors, []string{
		"owned task taskHandle is unresolved at scope exit at 9:9",
		"owned thread threadHandle is unresolved at scope exit at 10:9",
	})

	if got := typeDisplayName(analyzer.completionSymbols.get("taskHandle").Type); got != "Task[int]" {
		t.Fatalf("wrong task handle type. got=%q", got)
	}
	if got := typeDisplayName(analyzer.completionSymbols.get("threadHandle").Type); got != "Thread[int]" {
		t.Fatalf("wrong thread handle type. got=%q", got)
	}
	if got := typeDisplayName(analyzer.completionSymbols.get("outcome").Type); got != "TaskOutcome[int]" {
		t.Fatalf("wrong await outcome type. got=%q", got)
	}
}

// rules/concurrency/tasks.md section 12(9): void completion is payload-less,
// while cancellation, panic, and execution failure remain distinct variants.
func TestTaskOutcomeVoidHasPayloadlessCompletedVariant(t *testing.T) {
	input := `
module main

fn Work() void {
}

fn Run() void {
    let work := try spawn Work() { Err(_) => { return } }
    let outcome: TaskOutcome[void] := await work
    discard outcome
}
`

	analyzer, errors := analyzeSourceWithAnalyzer(t, input)
	assertSemaErrors(t, errors, nil)
	outcome := analyzer.completionSymbols.get("outcome").Type
	if len(outcome.UnionVariants) != 4 {
		t.Fatalf("TaskOutcome[void] variants = %+v, want four variants", outcome.UnionVariants)
	}
	if completed := outcome.UnionVariants[0]; completed.Name != "Completed" || completed.Payload != nil {
		t.Fatalf("TaskOutcome[void].Completed = %+v, want payload-less variant", completed)
	}
}

func TestDetachConsumesVoidTaskAndThreadHandles(t *testing.T) {
	input := `
module main

fn Work() void {
}

fn Run() void {
    let taskHandle := try spawn Work() { Err(_) => { return } }
    detach taskHandle
    let threadHandle := try spawn thread Work() { Err(_) => { return } }
    detach threadHandle
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, nil)
}

func TestDetachNonVoidHandleRequiresDiscard(t *testing.T) {
	input := `
module main

fn Calculate() int {
    return 1
}

fn Invalid() void {
    let taskHandle := try spawn Calculate() { Err(_) => { return } }
    let threadHandle := try spawn thread Calculate() { Err(_) => { return } }
    detach taskHandle
    detach threadHandle
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"owned task taskHandle is unresolved at scope exit at 9:9",
		"detaching Task[int] with non-void result requires explicit discard at 11:12",
		"detaching Thread[int] with non-void result requires explicit discard at 12:12",
		"owned thread threadHandle is unresolved at scope exit at 10:9",
	})
}

func TestDetachDiscardConsumesNonVoidHandle(t *testing.T) {
	input := `
module main

fn Calculate() int {
    return 1
}

fn Run() void {
    let taskHandle := try spawn Calculate() { Err(_) => { return } }
    detach taskHandle discard
    let threadHandle := try spawn thread Calculate() { Err(_) => { return } }
    detach threadHandle discard
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, nil)
}

func TestDetachRejectsNonLifecycleValueAndUseAfterDetach(t *testing.T) {
	input := `
module main

fn Work() void {
}

fn Invalid() void {
    let value := 1
    detach value
    let taskHandle := try spawn Work() { Err(_) => { return } }
    detach taskHandle
    await taskHandle
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"detach requires Task[T] or Thread[T], got int at 9:12",
		"value taskHandle was detached here and is no longer available at 12:11, ownership detached here at 11:12, source ownership established here at 10:9",
	})
}

func TestSpawnResultMustBeOwned(t *testing.T) {
	input := `
module main

fn Work() void {
    return
}

fn Invalid() void {
    spawn Work()
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"spawned task result must be owned, awaited, joined or detached at 9:5",
	})
}

func TestOwnedTaskMustBeResolvedAtScopeExit(t *testing.T) {
	input := `
module main

fn Work() int {
    return 1
}

fn Invalid() void {
    let work := try spawn Work() { Err(_) => { return } }
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"owned task work is unresolved at scope exit at 9:9",
	})
}

func TestAwaitRequiresTask(t *testing.T) {
	input := `
module main

fn Invalid() int {
    let value := 1
    return await value
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"await requires Task[T], got int at 6:18",
	})
}

// A live MutexGuard[T] may not cross await because await is a potential
// suspension point. Explicitly consuming the guard before await ends the
// acquisition and makes the boundary valid.
//
// Rules:
//   - rules/concurrency/await.md — §42 "Mutex guards across await"
//   - rules/concurrency/mutex.md — §41 "Await while holding a guard"
func TestAwaitRejectsLiveMutexGuard(t *testing.T) {
	input := `
module main

type State struct {
	value: int,
}

fn Work() int { return 1 }

fn Invalid(mutex: Mutex[State]) void {
	let guard := mutex.Lock()
	let work := try spawn Work() { Err(_) => { return } }
	let outcome := await work
	discard outcome
	discard guard
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"mutex guard guard remains active across await at 13:17, previous declaration at 11:6",
	})
}

func TestAwaitAllowsConsumedMutexGuard(t *testing.T) {
	input := `
module main

type State struct {
	value: int,
}

fn Work() int { return 1 }
fn Consume(guard: MutexGuard[State]) void {}

fn Valid(mutex: Mutex[State]) void {
	let guard := mutex.Lock()
	Consume(<-guard)
	let work := try spawn Work() { Err(_) => { return } }
	let outcome := await work
	discard outcome
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, nil)
}

// A function containing cancel requires a cancellable execution; the
// requirement is inferred and rejected where ordinary program entry calls it
// (cancellation.md §§ 19–22, scheduling.md § 22).
func TestCancelOutsideCancellableContext(t *testing.T) {
	input := `
module main

fn Invalid() void {
    cancel
    let value := 1
}

fn main() void {
    Invalid()
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"unreachable statement at 6:5",
		"call requires a current cancellable task or thread execution context because Invalid uses cancel at 5:5; ordinary program entry is not a cancellable task or thread at 10:5, current-execution requirement introduced here at 5:5",
	})
}

func TestCancelInsideOrdinaryLambdaIsRejected(t *testing.T) {
	input := `
module main

fn Invalid() void {
    let callback := fn() void {
        cancel
    }
    callback()
}

fn main() void {
    Invalid()
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"call requires a current cancellable task or thread execution context because lambda uses cancel at 6:9; ordinary program entry is not a cancellable task or thread at 12:5, current-execution requirement introduced here at 6:9",
	})
}

func TestCancelInsideSpawnedLambdaIsAllowed(t *testing.T) {
	input := `
module main

fn Run() void {
    let work := try spawn fn() void {
        cancel
    } { Err(_) => { return } }
    await work
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, nil)
}

func TestThreadHandleIsMoveOnlyAndNotDiscardable(t *testing.T) {
	input := `
module main

fn Invalid(worker: Thread[int]) void {
    discard worker
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"cannot discard unresolved Thread[int]; await, join or detach it explicitly at 5:13",
		"owned thread worker is unresolved at scope exit at 4:12",
	})
}

func TestThreadAndThreadLocalTypesResolve(t *testing.T) {
	input := `
module main

fn Use(worker: Thread[int], local: ThreadLocal[string], context: ThreadContext) void {
    join worker
    let status: ThreadStatus := ThreadStatus.Running
    discard status
    discard local
    discard context
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, nil)
}

func TestStaticLetAndCompilerKnownConcurrencyTypes(t *testing.T) {
	input := `
module main

type State struct {
    running: bool,
    count: int,
}

static let Ready: Atomic[bool] := Atomic(false)
static let Requests: Atomic[uint64] := Atomic(uint64(0))
static let AppState: Mutex[State] := Mutex(State {
    running: false,
    count: 0,
})

fn Run() bool {
    Ready.Store(true)
    Requests.FetchAdd(1u)
    let mut state := AppState.Lock()
    state.running = true
    return Ready.Load()
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, nil)
}

func TestImplStaticLetIsAccessedThroughType(t *testing.T) {
	input := `
module main

type Counter struct {
    value: int,
}

impl Counter {
    static let Maximum: int := 100
}

fn ReadMaximum() int {
    return Counter.Maximum
}
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, nil)
}

func TestAtomicRejectsUnsupportedElementType(t *testing.T) {
	input := `
module main

static let Bad: Atomic[string] := Atomic("no")
`

	errors := analyzeSourceRaw(t, input)
	assertSemaErrors(t, errors, []string{
		"type string is not supported by Atomic at 4:17",
	})
}
