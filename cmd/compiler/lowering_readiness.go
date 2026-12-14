package main

// requireOutputLoweringReadiness enforces owner-produced iterator
// prerequisites before an output pipeline runs. Fixed floating unit
// conversion plans need no gate here any more: every output pipeline lowers
// through Semantic IR, which keeps each plan as an explicit unit.convert or
// stops with a named unsupported-lowering boundary (semantic_ir.md § 20(4)-(6)).
// Rules: rules/compiler/compiler_pipeline.md — §§32–34;
// rules/corrections/applied/semantic-ir-units-correction-20260818.md — Erasure boundary;
// rules/compiler/semantic_ir.md — § 20(4)-(6).
func requireOutputLoweringReadiness(analyzed analyzedProgram, inputFile string) {
	requireIteratorReadiness(analyzed, inputFile)
}
