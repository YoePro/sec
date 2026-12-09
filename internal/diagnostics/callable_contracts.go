package diagnostics

import "fmt"

// Callable guarantee diagnostics are distinct from physical-domain stack budgets
// S1121-S1123 and from require(...) execution requirements. Invalid attribute
// arguments, attachment and duplication retain S1112-S1115; ordinary noAlloc,
// noPanic and noBlock violations retain their existing identities.
// These registrations allocate identities, not analysis proofs or trust.
// Rules: rules/tooling/diagnostics.md — §5(16);
// rules/foundations/attributes.md — §§96-98;
// rules/corrections/applied/MD-045-callable-and-external-stack-contracts-correction-2026-12-08-20261208.md — §10(1-2), T65.
const (
	// CallableStackBoundExceeded reports an exact demand exceeding the
	// callable's bound at the specified measurement level.
	CallableStackBoundExceeded = "S1294"
	// CallableStackBoundProofUnavailable includes unknown demand and an upper
	// bound too large to prove the guarantee; neither proves exact excess.
	CallableStackBoundProofUnavailable = "S1295"
	// CallableStackBoundUnboundedDemand reports proven unbounded demand.
	CallableStackBoundUnboundedDemand = "S1296"
	// CallableGuaranteeMismatch rejects conformance or conversion that cannot
	// supply the destination's callable guarantees, independently of require.
	CallableGuaranteeMismatch = "S1297"
	// CallableNoReentryProofFailed identifies the required boundary or unknown
	// reentry path for which the source guarantee cannot be established.
	CallableNoReentryProofFailed = "S1298"

	// ConfigurationAnalysisContractsInvalidMetadata rejects malformed contract
	// schema, identity, version or records, including ambiguous eligible records.
	ConfigurationAnalysisContractsInvalidMetadata = "C1005"
	// ConfigurationAnalysisContractsIncompatible rejects an explicitly selected
	// configuration incompatible with the contract's declared coverage.
	ConfigurationAnalysisContractsIncompatible = "C1006"
	// ConfigurationAnalysisTrustInvalid rejects malformed or duplicate package
	// identities in an explicit external-contracts authorization list.
	ConfigurationAnalysisTrustInvalid = "C1007"
	// ConfigurationAnalysisTrustUnresolved rejects an explicitly authorized
	// package that the selected plan cannot resolve.
	ConfigurationAnalysisTrustUnresolved = "C1008"
	// ConfigurationAnalysisTrustAmbiguous rejects an explicitly authorized
	// package with multiple eligible providers in the selected plan.
	ConfigurationAnalysisTrustAmbiguous = "C1009"
)

// init publishes MD-045 identities through the central active/retired registry.
// Missing evidence for a valid source guarantee is S, never a malformed-config C.
// Rules: rules/tooling/diagnostics.md — §§5(8-10),5(16).
func init() {
	for _, definition := range []Definition{
		{ID: CallableStackBoundExceeded, Name: "stack.callable-bound-exceeded", Family: "stack"},
		{ID: CallableStackBoundProofUnavailable, Name: "stack.callable-bound-proof-unavailable", Family: "stack"},
		{ID: CallableStackBoundUnboundedDemand, Name: "stack.callable-bound-unbounded-demand", Family: "stack"},
		{ID: CallableGuaranteeMismatch, Name: "functions.callable-guarantee-mismatch", Family: "functions"},
		{ID: CallableNoReentryProofFailed, Name: "functions.no-reentry-proof-failed", Family: "functions"},
		{ID: ConfigurationAnalysisContractsInvalidMetadata, Name: "configuration.analysis-contracts.invalid-metadata", Family: "configuration"},
		{ID: ConfigurationAnalysisContractsIncompatible, Name: "configuration.analysis-contracts.incompatible", Family: "configuration"},
		{ID: ConfigurationAnalysisTrustInvalid, Name: "configuration.analysis-trust.invalid-list", Family: "configuration"},
		{ID: ConfigurationAnalysisTrustUnresolved, Name: "configuration.analysis-trust.unresolved-provider", Family: "configuration"},
		{ID: ConfigurationAnalysisTrustAmbiguous, Name: "configuration.analysis-trust.ambiguous-provider", Family: "configuration"},
	} {
		if _, exists := registry[definition.ID]; exists {
			panic(fmt.Sprintf("diagnostic %s is already registered", definition.ID))
		}
		definition.DefaultSeverity = SeverityError
		definition.Mandatory = true
		registry[definition.ID] = definition
	}
}
