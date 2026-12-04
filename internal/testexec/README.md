# Test execution-provider boundary

`Provider` is the compiler/tooling boundary after a selected test image has
been built. The boundary and its native launcher are not a Sec interpreter
or a substitute for harness generation.

The compiler supplies `Request` with the image path, compilation-plan identity,
variant, resolved scalar/target facts and selected top-level identities from
Sema. `Test.Source` retains host-side source metadata; this does not require
embedding names or paths in an embedded image. Generated function symbols are
never used as test identities.

`Run(ctx, provider, request)` probes the exact artifact, then executes it only
when the provider declares support. Native, simulator, emulator, probe and farm
providers can implement the same interface. The provider owns deployment,
launch, collection and transport resources. There is no implicit host rebuild,
UART reservation, default source timeout or automatic recovery/retry.

Callers must examine `Execution.Status` before publishing test outcomes:

- `Completed`: the report passed validation. Inspect each invocation's outcome;
  a completed execution can contain ordinary failed tests.
- `Unavailable`: the image may be buildable, but no provider can execute it.
- `ExecutionFailed`: execution or reporting failed. The report remains evidence,
  including any partial observations; it is not a validated completed run.

Compilation failures occur before this boundary and retain their existing CLI
classification. Missing test results never become passed or skipped tests.
Fail-fast omissions must be explicit and accompanied by an observed failure.

Faults distinguish processor faults, panic, process crash, target reset,
provider loss, timeout and interruption from ordinary expectation failures.
Only known active-test attribution is supplied. The provider reports whether
continuation, restart or redeployment is possible; the coordinator never
silently retries an observed failure.

`Request.Timeout` is optional runner policy. Providers must cooperate with the
context and return after cleanup; the coordinator does not leave a launcher
running in a detached goroutine. Host-side code can use optional `Control`
actions only when `Probe` advertises the capability and `Controller` exists.
There is no prescribed debugger or result-event wire protocol.

The coordinator tests use injected providers and real compiler-owned metadata
from `testdata/testing/provider/selection_test.sec`. They do not execute Sec
source. The static harness and CLI execution wiring remain separate
implementation work in `governance/testing.yaml`.

## Hosted native execution

`NewNativeProvider(artifact)` admits one caller-qualified hosted artifact;
`Run(ctx, provider, request)` executes it. The caller must first resolve and
qualify the image's native ABI/environment using compiler target policy.
Construction is an explicit choice, never automatic native compatibility
inference: OS/architecture/profile checks are only additional guards. The
admission snapshots the absolute artifact path, plan ID, variant, canonical
plan fingerprint and selected Sema metadata. Changed metadata/plans are
unavailable rather than rebuilt for the host. File-content integrity and
qualification remain the artifact producer's responsibility.

The initial native implementation supports Linux, launches the image directly
without a shell and advertises execution only. It isolates a process group,
kills that group on cancellation and cleans residual descendants after exit.
Timeout is exclusively the request/caller context policy. There are no retries,
implicit source-directory cwd changes or testing environment variables. Other
hosts remain unavailable until their process cleanup is supported.

The internal hosted transport is `sec.test.native/1`:

- stdin: one JSON `NativeRequest` (`Protocol`, `RunID`, `PlanID`, `Variant`,
  `Tests`, `FailFast`), followed by EOF;
- stdout: exactly one JSON `NativeResponse` with `Protocol` and `Report` using
  the existing structured `Report` fields; assertions/logs belong in that
  report, not unstructured stdout;
- stderr: diagnostic text, with at most 64 KiB retained on failure;
- stdout results are limited to 8 MiB. Truncation, unknown fields, unsupported
  protocol versions, additional JSON/output, absent results or malformed data
  fail execution. Exit zero alone never passes tests;
- ordinary failed assertions are completed outcomes reported by an exit-zero
  harness. Nonzero exit or a signal is a process fault, even if a report was
  emitted. Decodable observations are retained as evidence. Run/plan IDs and
  all selected invocations must still pass the shared report validator.

This is a provider-specific implementation transport, not a new source-language
ABI or required firmware protocol. A generated native harness must implement
it after ordinary test-boundary cleanup. No such Sec harness is claimed here.
Compilation errors remain classified before the provider boundary; an absent
launcher is `Unavailable`, process/report faults are `ExecutionFailed`, and
validated pass/fail/skip reports are `Completed`.

`TestNativeProvider` builds an independent `-trimpath` Go transport fixture and
runs actual subprocesses with compiler-owned Sec test identities. It covers
completed outcomes, fail-fast, rejected foreign plans/selections, malformed or
missing reports, crashes, launch failure and process-group timeout/cancellation.
The fixture is not a Sec test interpreter or compiler-generated harness.
`sec test` still reports execution unavailable until its separate static
harness/lowering and CLI execution-wiring points are implemented.
