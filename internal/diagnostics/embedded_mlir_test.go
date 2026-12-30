package diagnostics

import "testing"

// Rules: MD-052 §10; rules/tooling/diagnostics.md §§5,7,16.
func TestEmbeddedMLIRRegistry(t *testing.T) {
	for id, class := range map[string]DiagnosticClass{
		LexerUnterminatedMLIRBody: ClassSource, ParserMLIRBodyPlacement: ClassSource,
		ParserMLIRRequiresUnsafe: ClassSource, MLIRBinding: ClassSource,
		MLIRInvalidIR: ClassSource, MLIRCompatibility: ClassSource,
		MLIRTarget: ClassTarget, MLIRLoweringUnavailable: ClassCompilerCapability,
	} {
		definition, ok := Lookup(id)
		if !ok || !definition.Mandatory || definition.DefaultSeverity != SeverityError ||
			definition.ShortMessageKey == "" || Classify(id) != class {
			t.Fatalf("%s: %+v, class %s", id, definition, Classify(id))
		}
		if IsImplementationCapability(id) != (class == ClassCompilerCapability) {
			t.Fatalf("%s: incorrect capability classification", id)
		}
	}
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
}

// Rules: MD-052 §10(1)-(2); rules/tooling/diagnostics.md §§7,10.
func TestEmbeddedMLIRContextPreservesDetail(t *testing.T) {
	const detail = "error: 'vendor.op' invalid Ω\n  note: expected i32, got i64"
	context := MLIRDiagnosticContext{Callable: "F[Ω]", Operation: "vendor.op", Dialect: "vendor", Target: "selected-target"}
	arguments := context.Arguments(detail)
	if arguments["mlir_detail"] != detail || len(arguments) != 5 {
		t.Fatal(arguments)
	}
	arguments["mlir_detail"] = "changed"
	if context.Arguments(detail)["mlir_detail"] != detail {
		t.Fatal("arguments alias a previous snapshot")
	}
	unknown := (MLIRDiagnosticContext{}).Arguments(detail)
	if len(unknown) != 1 || unknown["mlir_detail"] != detail {
		t.Fatal("invented missing context", unknown)
	}
	for _, id := range []string{MLIRBinding, MLIRInvalidIR, MLIRCompatibility, MLIRTarget, MLIRLoweringUnavailable} {
		definition, _ := Lookup(id)
		if len(definition.Arguments) != 5 || definition.Arguments[0].Name != "mlir_detail" || !definition.Arguments[0].Required {
			t.Fatal(definition)
		}
		definition.Arguments[0].Name = "changed"
		again, _ := Lookup(id)
		if again.Arguments[0].Name != "mlir_detail" {
			t.Fatal("registry snapshot aliases arguments")
		}
	}
}
