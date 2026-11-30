package diagnostics

// Execution-requirement diagnostics retain separate syntax, contract and
// invocation identities. Task/physical-thread root failures keep their existing
// registered IDs; a spawn mismatch belongs to the child boundary.
// Rules: rules/tooling/diagnostics.md §29(7); rules/concurrency/cancellation.md §60(5); MD-138 §10(7).
const (
	ParserExecutionRequirementEntry          = "P2040"
	ParserExecutionRequirementEmpty          = "P2041"
	ParserExecutionRequirementRepeatedEntry  = "P2042"
	ParserExecutionRequirementRepeatedClause = "P2043"
	ParserExecutionRequirementMalformed      = "P2044"
	ExecutionRequirementContractMismatch     = "S1270"
	ExecutionRequirementErasure              = "S1271"
	CancellableExecutionContextRequired      = "S1272"
	SpawnExecutionRequirementMismatch        = "S1273"
)
