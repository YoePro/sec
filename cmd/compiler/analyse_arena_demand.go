package main

import (
	"fmt"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// analysisArenaDemand is the JSON form of one Arena domain's demand: the
// callable that creates it, the canonical kind (constant, unknown or
// unbounded), the exact byte bound when constant, the symbolic derivation
// and the fixed backing capacity when known.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 79-81, 130.
type analysisArenaDemand struct {
	Callable           string         `json:"callable"`
	Location           occurrenceSpan `json:"location"`
	Domain             uint32         `json:"domain"`
	Kind               string         `json:"kind"`
	Bytes              string         `json:"bytes,omitempty"`
	CapacityBytes      string         `json:"capacity_bytes,omitempty"`
	Expression         string         `json:"expression"`
	ProvenPayloadBytes string         `json:"proven_payload_bytes,omitempty"`
}

// addArenaDemand presents the recorded upper bound and backing extent.
// Policy diagnostics are produced by Sema and presented by the shared reporter.
// Rules: rules/memory/arena.md §114A(3), (6)-(8); P19 §§79-81,130.
func (r *analyseReport) addArenaDemand(analyzer *sema.Analyzer, inSelection func(lexer.Token) bool) {
	section := r.section("arena demand")
	for _, report := range analyzer.ArenaDemandReports() {
		if !inSelection(report.Source) {
			continue
		}
		for _, summary := range report.Summaries {
			entry := analysisArenaDemand{Callable: report.Name, Domain: uint32(summary.Domain), Kind: summary.Kind, Expression: summary.Expression,
				Location: occurrenceSpan{File: report.Source.File, Start: occurrencePosition{Line: report.Source.Line, Column: report.Source.Column}, End: occurrencePosition{Line: report.Source.Line, Column: report.Source.Column}}}
			line := fmt.Sprintf("%s: Arena domain #%d: %s demand", report.Name, summary.Domain, summary.Kind)
			if summary.Bytes != nil {
				entry.Bytes = summary.Bytes.String()
				line = fmt.Sprintf("%s: Arena domain #%d: peak demand upper bound %s bytes", report.Name, summary.Domain, summary.Bytes)
			}
			if summary.CapacityBytes != nil {
				entry.CapacityBytes = summary.CapacityBytes.String()
				line += fmt.Sprintf(" of a %s-byte backing", summary.CapacityBytes)
			}
			if summary.Exceedance != nil {
				entry.ProvenPayloadBytes = summary.Exceedance.PayloadBytes.String()
				line += "; proven capacity exceedance (at least " + entry.ProvenPayloadBytes + " payload bytes)"
			} else if summary.UpperBoundExceedsBacking() {
				line += "; fit is unproven"
			}
			section.add("%s (%s)", line, summary.Expression)
			r.arenaDemand = append(r.arenaDemand, entry)

		}
	}
}
