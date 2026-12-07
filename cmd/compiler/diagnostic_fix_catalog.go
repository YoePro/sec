package main

// diagnosticFixFields and diagnosticTextEditFields publish the canonical nested
// payload alongside occurrence metadata without claiming every producer has fixes.
// Rules: rules/tooling/diagnostics.md §§11(1–7),13(4).
var diagnosticFixFields = []diagnosticCatalogField{
	{Name: "Title", Type: "DiagnosticMessage", Required: true, Description: "Stable message key, named arguments and fallback display title."},
	{Name: "Applicability", Type: "FixApplicability", Required: true, Description: "Automatic, ExplicitSafe or Suggestion; a shape check does not supply semantic proof."},
	{Name: "Edits", Type: "[]TextEdit", Required: true, Description: "Ordered concrete edits; only Suggestion may omit edits."},
}
var diagnosticTextEditFields = []diagnosticCatalogField{
	{Name: "Span", Type: "SourceSpan", Required: true, Description: "Original file and one-based Unicode-scalar coordinates with exclusive end."},
	{Name: "Replacement", Type: "string", Required: true, Description: "Exact replacement text; empty means deletion."},
}
