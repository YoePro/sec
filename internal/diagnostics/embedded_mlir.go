package diagnostics

import "fmt"

// Embedded MLIR identities distinguish author errors, target restrictions and
// unavailable lowering without interpreting the verifier's rendered prose.
// Existing L1022 and P2046 retain their source-framing and placement identities.
// Rules: rules/memory/unsafe.md §56; MD-052 §10; rules/tooling/diagnostics.md §§5,7.
const (
	ParserMLIRRequiresUnsafe = "P2047"
	MLIRBinding              = "S1326"
	MLIRInvalidIR            = "S1327"
	MLIRCompatibility        = "S1328"
	MLIRTarget               = "S1329"
	MLIRLoweringUnavailable  = "S1330"
)

// MLIRDiagnosticContext contains only facts supplied by the owning MLIR stage.
// Empty fields stay absent; operation, dialect and target are never extracted
// from the diagnostic text or inferred from the host.
// Rules: MD-052 §10(1)-(2); rules/tooling/diagnostics.md §§7-10.
type MLIRDiagnosticContext struct {
	Callable, Operation, Dialect, Target string
}

// Arguments preserves the original MLIR detail verbatim as structured data.
// Each call returns an independent snapshot suitable for the existing Sec
// occurrence and LSP argument fields, not another diagnostic protocol.
// Rules: MD-052 §10(1)-(2); rules/tooling/diagnostics.md §§7,10,14,16.
func (c MLIRDiagnosticContext) Arguments(detail string) map[string]string {
	arguments := map[string]string{"mlir_detail": detail}
	for key, value := range map[string]string{
		"callable": c.Callable, "operation": c.Operation, "dialect": c.Dialect, "target": c.Target,
	} {
		if value != "" {
			arguments[key] = value
		}
	}
	return arguments
}

// init allocates the embedded-body categories in the existing registry. Invalid
// authored IR is a source category; transformation-introduced invalid IR must
// use the compiler-invariant path, never MLIRInvalidIR (MD-052 §10(1)).
// Rules: MD-052 §10; rules/tooling/diagnostics.md §§5(8)-(10),7.
func init() {
	for _, entry := range []struct{ id, name, category, family string }{
		{ParserMLIRRequiresUnsafe, "parser.mlir-requires-unsafe", "unsafe", "parser"},
		{MLIRBinding, "mlir.scope-binding", "scope-binding", "embedded-mlir"},
		{MLIRInvalidIR, "mlir.invalid-authored-ir", "invalid-ir", "embedded-mlir"},
		{MLIRCompatibility, "mlir.incompatible-ir", "compatibility", "embedded-mlir"},
		{MLIRTarget, "mlir.target", "target", "embedded-mlir"},
		{MLIRLoweringUnavailable, "mlir.lowering-unavailable", "unresolved-lowering", "compiler-capability"},
	} {
		if _, exists := registry[entry.id]; exists {
			panic(fmt.Sprintf("diagnostic %s is already registered", entry.id))
		}
		definition := Definition{ID: entry.id, Name: entry.name, Category: entry.category,
			Family: entry.family, DefaultSeverity: SeverityError, Mandatory: true}
		if entry.id != ParserMLIRRequiresUnsafe {
			definition.Arguments = []ArgumentDefinition{
				{Name: "mlir_detail", Kind: ArgumentText, Required: true, Description: "Original diagnostic detail from the owning MLIR stage."},
				{Name: "callable", Kind: ArgumentSymbol, Description: "Enclosing Sec callable, when known."},
				{Name: "operation", Kind: ArgumentIdentifier, Description: "Relevant MLIR operation, when known."},
				{Name: "dialect", Kind: ArgumentIdentifier, Description: "Relevant MLIR dialect, when known."},
				{Name: "target", Kind: ArgumentTarget, Description: "Selected CompilationPlan target, when known."},
			}
		}
		registry[entry.id] = definition
	}
}
