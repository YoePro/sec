package main

import (
	"errors"
	"fmt"
	"io/fs"

	"sec/internal/diagnostics"
	"sec/internal/linking"
	"sec/internal/sema"
)

// semanticDiagnosticFailure is a boundary adapter for owner-produced proof
// failures. It exposes structured occurrences without parsing error strings.
// Rules: rules/compiler/compiler_analysis.md — §§6(4), 7(3–8), 58(3).
type semanticDiagnosticFailure interface {
	SemanticDiagnostics() []sema.Error
}

// reportPipelineError preserves owner-supplied proof states and locations
// through output commands. Wrappers and joined failures retain every cause;
// unsupported representation remains an implementation capability failure,
// and unrelated tool failures receive no fabricated source proof state.
// Rules: rules/compiler/compiler_pipeline.md — §§2(8–9), 32(2–4), 33(3);
// rules/compiler/compiler_analysis.md — §§7(4–8), 58(3);
// rules/tooling/diagnostics.md — §§8–10, 14, 28.
func reportPipelineError(stage string, err error) {
	cliDiagnostics.pipelineError(stage, err)
}

// pipelineError emits separate occurrences for independent joined failures,
// unwrapping error chains only to find structured owner facts. The outer
// wrapper explanation is retained as a note on the underlying occurrence.
// Rules: rules/compiler/compiler_analysis.md — §7(4–8), §58(3);
// rules/tooling/diagnostics.md — §§8–10, 14.
func (r *diagnosticReporter) pipelineError(stage string, err error) {
	if err == nil {
		return
	}
	switch failure := err.(type) {
	case semanticDiagnosticFailure:
		values := failure.SemanticDiagnostics()
		if len(values) != 0 {
			for _, value := range values {
				r.pipelineSemanticDiagnostic(stage, value)
			}
			return
		}
	case sema.Error:
		r.pipelineSemanticDiagnostic(stage, failure)
		return
	case *sema.Error:
		r.pipelineError(stage, *failure)
		return

	case *linking.Failure:
		message := r.userSourcePaths(failure.Error())
		occurrence := newOccurrence(failure.DiagnosticID(), diagnostics.SeverityError, stage, message)
		for key, value := range map[string]string{"diagnostic_class": string(failure.Class), "tool": failure.Tool, "target": failure.Target, "output": failure.Output} {
			if value != "" {
				value = r.userSourcePaths(value)
				occurrence.Arguments[key] = value
				occurrence.Message.Arguments[key] = value
			}
		}
		occurrence.addHelp(failure.Help())
		r.record(occurrence, fmt.Sprintf("%s error [%s]: %s\n  help: %s\n", stage, failure.DiagnosticID(), message, failure.Help()))
		return
	case interface {
		DiagnosticID() string
		Help() string
	}:
		// Registered pipeline boundaries such as MD-095 missing atomic
		// evidence (S1265/S1266) carry their own ID and help.
		message := r.userSourcePaths(err.Error())
		occurrence := newOccurrence(failure.DiagnosticID(), diagnostics.SeverityError, stage, message)
		occurrence.addHelp(failure.Help())
		r.record(occurrence, fmt.Sprintf("%s error [%s]: %s\n  help: %s\n", stage, failure.DiagnosticID(), message, failure.Help()))
		return
	case diagnostics.CapabilityFailure:
		fact := failure.ImplementationCapability()
		message := r.userSourcePaths(failure.Error())
		occurrence := newOccurrence("", diagnostics.SeverityError, stage, message)
		occurrence.Class = diagnostics.ClassCompilerCapability
		for key, value := range map[string]string{"category": "unsupported-lowering", "diagnostic_class": "compiler-capability", "feature": fact.Feature, "boundary": fact.Boundary, "callable": fact.Callable} {
			if value != "" {
				occurrence.Arguments[key] = value
				occurrence.Message.Arguments[key] = value
			}
		}
		occurrence.addHelp("The selected compiler path cannot lower this construct yet. This is an implementation capability limitation, not a proven source violation or a missing language-validity proof.")
		if fact.File != "" && fact.Line > 0 && fact.Column > 0 {
			position := occurrencePosition{Line: fact.Line, Column: fact.Column}
			occurrence.Primary = &occurrenceLocation{Span: occurrenceSpan{File: r.userSourceFile(fact.File), Start: position, End: position}}
		}
		r.record(occurrence, fmt.Sprintf("%s error [unsupported-lowering]: %s\n  help: %s\n", stage, message, occurrence.Help[0].Text))
		return
	case *diagnostics.PlatformError:
		// The producer named the cause, such as a tool that is not installed.
		message := r.userSourcePaths(failure.Error())
		occurrence := newOccurrence("", diagnostics.SeverityError, stage, message)
		occurrence.Arguments = diagnostics.WithPlatformCause(occurrence.Arguments, failure.Cause)
		if failure.Cause == diagnostics.MissingToolchainSupport {
			occurrence.Class = diagnostics.ClassToolchain
		}
		r.record(occurrence, fmt.Sprintf("%s error: %s\n", stage, message))
		return
	case *fs.PathError:
		// The operation and path are the message; the cause alone says less.
	case interface{ Unwrap() []error }:
		causes := failure.Unwrap()
		if len(causes) != 0 {
			for _, cause := range causes {
				r.pipelineError(stage, cause)
			}
			return
		}
	case interface{ Unwrap() error }:
		if cause := failure.Unwrap(); cause != nil {
			before := len(r.occurrences)
			r.pipelineError(stage, cause)
			for index := before; index < len(r.occurrences); index++ {
				r.occurrences[index].Notes = append(r.occurrences[index].Notes,
					occurrenceMessage{Key: "pipeline.context", Arguments: map[string]string{}, Text: r.userSourcePaths(err.Error())})
			}
			if r.format == diagnosticFormatHuman {
				fmt.Fprintf(r.output, "  context: %s\n", r.userSourcePaths(err.Error()))
			}
			return
		}
	}
	message := r.userSourcePaths(err.Error())
	occurrence := newOccurrence("", diagnostics.SeverityError, stage, message)
	if stage == moduleABIStage {
		// Two compiled modules disagree about a call: their objects cannot be
		// linked, whatever each source means (generics_lowering.md § 8).
		occurrence.Class = diagnostics.ClassLink
	}
	if internalStage(stage) && !fileFailure(err) {
		occurrence.Class = diagnostics.ClassICE
		occurrence.addHelp("The compiler broke one of its own invariants; the source is not at fault. Please report it with the source and the command.")
		r.record(occurrence, fmt.Sprintf("%s error: %s\n  help: %s\n", stage, message, occurrence.Help[0].Text))
		return
	}
	r.record(occurrence, fmt.Sprintf("%s error: %s\n", stage, message))
}

// moduleABIStage compares the call plans of separately built modules.
// Rules: rules/platform/abi.md — § 33; rules/compiler/generics_lowering.md — § 8.
const moduleABIStage = "module ABI compatibility"

// internalStage names the stages that read verified compiler facts only, so an
// error without an owner classification there is a broken invariant: neither a
// source error, a missing capability nor a tool failure.
// Rules: rules/compiler/compiler.md — §§ 55(4), 81, 94(14);
// rules/compiler/generics_lowering.md — § 8.
func internalStage(stage string) bool {
	switch stage {
	case "semantic IR", "semantic IR verification/serialization", "Sec MLIR lowering":
		return true
	}
	return false
}

// fileFailure reports an error of the file system rather than of the compiler.
// Rules: rules/compiler/compiler.md — § 94(14).
func fileFailure(err error) bool {
	var path *fs.PathError
	return errors.As(err, &path)
}

// pipelineSemanticDiagnostic renders the same mandatory/advisory occurrence
// at a pipeline boundary with its original identity, help and proof outcome.
// Rules: rules/compiler/compiler_analysis.md — §58(3);
// rules/tooling/diagnostics.md — §§5, 10, 14.
func (r *diagnosticReporter) pipelineSemanticDiagnostic(stage string, value sema.Error) {
	identity := ""
	if value.ID != "" {
		identity = "[" + value.ID + "]"
	}
	severity := value.Severity
	if severity == "" {
		severity = diagnostics.SeverityError
	}
	human := fmt.Sprintf("%s %s%s: %s\n", stage, severity, identity, value)
	if value.Help != "" {
		human += "  help: " + value.Help + "\n"
	}
	r.semaDiagnostic(value, human, stage)
}
