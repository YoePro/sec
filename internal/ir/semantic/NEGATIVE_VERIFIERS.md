# Negative verifier acceptance

Owner: `testing.compiler-verification-v1.negative-verifier-suite` in
`governance/testing.yaml`. Authority: `rules/compiler/compiler_testing.md`
§§ 8, 21–24, 43 and 53–54. Feature rulebooks still own each invariant.

`negative_verifier_contract_test.go` supplies a core invariant matrix alongside
existing feature-specific verifier tests. Every in-memory mutation starts from
a freshly constructed or source-built module which passes `Verify` first.
The control must also serialize successfully. The mutated representation must
produce its named invariant diagnostic on repeated verification and must not
publish bytes through `Serialize`.

| Invariant family | Negative evidence |
| --- | --- |
| Schema and representation integrity | nil module/type table/function/block, incompatible schema, unrepresented type, cyclic named type |
| CFG and SSA | absent terminator, missing successor, undefined operand, wrong branch-condition type, unknown operation |
| Specialization identity | concrete callable ID disagrees with retained specialization identity |
| Ownership and availability | use of a value consumed by `own.move`, cancellation of an unregistered cleanup action |
| Cleanup responsibility | an owned cleanup registration loses its destruction plan |
| Detached provenance | source-built slice provenance disagrees with its independent Place/reference facts |

The native portion uses the explicitly configured `sec-mlir-opt`, through the
existing `testsupport.RequireSecMLIROptPath`. It exercises Sec integer-result
and call-action verification, standard MLIR SSA dominance, reference validity
and metadata consistency, union-guard CFG, cleanup analysis and checked-integer
lowering preconditions. New native fixtures have ordinary lit `RUN`/`CHECK`
directives too. A positive companion proves that normalized builtin integer
results and correctly dominating SSA values are accepted; Semantic IR controls
similarly prevent an always-rejecting verifier from satisfying the matrix.

`testsupport.CheckVerifierRejection` requires all of:

- an explicit host-side deadline;
- a normal diagnostic failure (exit code 1);
- the expected invariant on a stderr `error:` line;
- no output truncation or known compiler-internal fault marker.

Exit zero, an unrelated diagnostic, source-text echo, stdout-only text, launch
failure, abnormal status/signal, timeout or internal compiler fault is not valid
negative evidence. Output retention is bounded. Self-tests deliberately produce
these misleading results and also test the positive-control oracle. The helper
is test infrastructure, not a source-language timeout or execution provider.

Run the complete core gate with the configured host tool directory:

```sh
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test -race \
  ./internal/ir/semantic ./internal/testsupport \
  -run 'Test(Negative|Verifier)' -count=1 -timeout=120s
```

Without `SEC_MLIR_BIN`, the native portion is explicitly skipped; that does not
certify the Sec MLIR layer. A configured but missing/broken tool fails. Ordinary
`go test ./internal/ir/semantic` still runs the in-memory matrix and existing
feature-specific tests. Structural acceptance does not prove source semantics,
physical layout, source/plan freshness, executable behavior or complete lowering.
This work does not close verifier fuzzing, general harness self-testing,
mutation-testing infrastructure or end-to-end Sec test-harness implementation.
