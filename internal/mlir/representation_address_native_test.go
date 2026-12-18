package mlir

import "testing"

// P24-46: schema-20 Places rooted in local struct, array and Result storage
// lower to byte addresses at the recorded offsets and strides. The linked
// program writes through each Place and reads the same storage back through
// the value path, so both representations must agree on every byte position.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 35(5), 36-38;
// rules/mlir/lowering-versions/sec_mlir_lowering_v20.md — §§ 6-7, 9-10.
func TestRepresentationAddressesRunNatively(t *testing.T) {
	runFloatNativeFixture(t, "../../mlir/test/Conversion/SecToLLVM/representation-address-execution.mlir")
}

// P24-46 / MD-019: records with placement = "explicit" run as packed
// structs with explicit padding; a Place write to a field below its natural
// alignment, a 16-aligned minAlign slot and a natural struct holding an
// explicit one agree with the value path byte for byte.
// Rules: rules/declarations/struct.md — § 15A;
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 35(4)-(5), 36-37, 39.
func TestExplicitLayoutRecordsRunNatively(t *testing.T) {
	runFloatNativeFixture(t, "../../mlir/test/Conversion/SecToLLVM/explicit-layout-execution.mlir")
}
