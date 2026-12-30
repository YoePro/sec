# Embedded MLIR diagnostic identities

MD-052 §10 uses the ordinary Sec registry and CLI/LSP occurrences. The current
categories are:

| ID | Meaning | Responsibility |
| --- | --- | --- |
| L1022 | Unterminated source body | Source |
| P2046 | Body on an unsupported callable form | Source |
| P2047 | Native callable missing `unsafe` | Source |
| S1326 | Scope or entry/SSA binding violation | Source |
| S1327 | Invalid authored MLIR | Source |
| S1328 | Identifiable IR/dialect compatibility violation | Source |
| S1329 | Selected-target restriction | Target |
| S1330 | Required body/operation lowering unavailable | Compiler capability |

The semantic categories carry `mlir_detail` verbatim. Optional `callable`,
`operation`, `dialect` and `target` arguments contain owner-supplied facts only.
`sema.MLIRDiagnostic` adapts these facts to the existing `sema.Error`; the usual
CLI occurrence and LSP diagnostic converters retain them. No generated file or
separate diagnostic protocol is required. Compiler-generated invalid IR must
use the existing internal compiler failure path, never S1327.

The current parser emits L1022/P2046/P2047. The Semantic IR body capability gate
emits S1330 while retaining `UnsupportedFeatureError` for typed callers. Registering
the other categories does not implement MLIR parsing, verification, dialect
loading or lowering. Those stages can use the registered identities when their
own implementation lands. Exact authored-operation source mapping and
transformation provenance remain DIAG-000099.
