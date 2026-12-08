package sema

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// SpawnTransferInput is a presentation snapshot of an already validated input.
// Missing canonical facts are explicit; tooling never guesses transferability,
// runtime creation success, borrow duration or a physical destination thread.
// Rules: rules/compiler/semantic_ir.md — §109(1–4);
// rules/concurrency/spawn.md — §§10–13,16.
type SpawnTransferInput struct {
	Role                            string
	Source                          lexer.Token
	Action, Place, Type, Provenance string
	ReferenceKind                   string
	Origins                         []string
}

// SpawnTransferFact joins source provenance with the compiler's input ownership,
// reference and capture facts at one task/thread creation expression.
// Rules: rules/compiler/semantic_ir.md — §109(1–4).
type SpawnTransferFact struct {
	Source                            lexer.Token
	Kind, ChildResult, CreationResult string
	Inputs                            []SpawnTransferInput
}

// recordSpawnTransferFacts snapshots accepted preparation; it changes no flow
// state and adds no claim about creation commit or scheduler behavior.
// Rules: rules/concurrency/spawn.md — §§10(8),11(7),12,16;
// rules/compiler/semantic_ir.md — §109(1–4).
func (a *Analyzer) recordSpawnTransferFacts(expr *ast.SpawnExpression, child ast.Expression) {
	if a.summaryPass || (expr.Kind != "" && expr.Kind != "task" && expr.Kind != "thread") {
		return
	}
	result, ok := a.SpawnResultAt(expr.Token.File, expr.Token.Line, expr.Token.Column)
	if !ok {
		return
	}
	fact := SpawnTransferFact{Source: expr.Token, Kind: result.Kind,
		ChildResult: typeDisplayName(result.Result), CreationResult: typeDisplayName(result.Raw)}
	if expr.Configuration != nil {
		fact.Inputs = append(fact.Inputs, a.spawnTransferInput("configuration", expr.Configuration))
	}
	switch child := child.(type) {
	case *ast.CallExpression:
		if member, ok := child.Callee.(*ast.MemberExpression); ok {
			call, resolved := a.resolvedCalls[child]
			movedPlace, moved := a.ResolvedReceiverMoveOf(child)
			reference, reborrow := a.ResolvedReceiverReborrowOf(child)
			if moved || reborrow || (resolved && !call.Function.Static) {
				input := a.spawnTransferInput("receiver", member.Object)
				if moved {
					input.Action, input.Place, input.Type = "move", movedPlace.String(), typeDisplayName(movedPlace.Type)
				} else if reborrow {
					input = spawnReferenceInput(input, reference)
				}
				fact.Inputs = append(fact.Inputs, input)
			}
		}
		for i, argument := range child.Arguments {
			fact.Inputs = append(fact.Inputs, a.spawnTransferInput(fmt.Sprintf("argument %d", i+1), argument))
		}
	case *ast.LambdaExpression:
		captures, _ := a.ResolvedLambdaCapturesOf(child)
		for _, capture := range captures {
			input := SpawnTransferInput{Role: "capture " + capture.Name, Source: capture.Source,
				Action: string(capture.Mode), Place: capture.SourcePlace.String(), Type: typeDisplayName(capture.CapturedType)}
			for _, place := range capture.Dependencies.ReferentPlaces {
				input.Origins = append(input.Origins, place.String())
			}
			fact.Inputs = append(fact.Inputs, input)
		}
	}
	if a.spawnTransfers == nil {
		a.spawnTransfers = map[sourceTokenKey]SpawnTransferFact{}
	}
	a.spawnTransfers[sourceTokenLocation(expr.Token)] = fact
}

// spawnTransferInput projects only resolved owning/reference use plans, including
// marker-free borrows and existing reference holders. It never resolves a Place
// afresh after ownership validation has already changed flow state.
// Rules: rules/compiler/semantic_ir.md — §109(2);
// rules/memory/copy_move.md — §§8–11; rules/concurrency/spawn.md — §§11–13.
func (a *Analyzer) spawnTransferInput(role string, expression ast.Expression) SpawnTransferInput {
	source := explicitMoveSource(expression)
	input := SpawnTransferInput{Role: role, Source: expressionToken(source), Action: "facts unavailable"}
	if plan, ok := a.ResolvedTransferPlanOf(source); ok {
		input.Action, input.Place, input.Type = string(plan.Action), plan.Source.String(), typeDisplayName(plan.Source.Type)
		if plan.SourceFresh {
			input.Place = "fresh value"
		}
	}
	if plan, ok := a.ResolvedReferencePlanOf(source); ok {
		return spawnReferenceInput(input, plan.Facts)
	}
	if use, ok := a.ResolvedReferenceUseOf(source); ok {
		return spawnReferenceInput(input, use.Facts)
	}
	if identifier, ok := source.(*ast.Identifier); ok {
		if facts, ok := a.ResolvedHolderReadOf(identifier); ok {
			return spawnReferenceInput(input, facts)
		}
	}
	if typ, ok := a.ResolvedTypeOf(source); ok && input.Type == "" {
		input.Type = typeDisplayName(typ)
	}
	return input
}

// spawnReferenceInput retains canonical origin and authority; it never equates
// passing a reference holder with moving ownership of its referent.
// Rules: rules/concurrency/spawn.md — §§12–13;
// rules/memory/reference_model.md — reference values and provenance.
func spawnReferenceInput(input SpawnTransferInput, facts ReferenceFacts) SpawnTransferInput {
	input.ReferenceKind, input.Provenance = string(facts.Kind), string(facts.Provenance)
	if input.Action == "facts unavailable" {
		input.Action = "reference input"
	}
	if input.Type == "" {
		input.Type = typeDisplayName(facts.Referent)
	}
	for _, place := range facts.OriginPlaces {
		input.Origins = append(input.Origins, place.String())
	}
	return input
}

// SpawnTransfers returns detached, deterministic facts from this analysis only.
// Querying never performs inference or changes ownership and borrow state.
// Rules: rules/compiler/semantic_ir.md — §109(1–4);
// rules/compiler/compiler_analysis.md — §55 "Analysis snapshot consistency".
func (a *Analyzer) SpawnTransfers() []SpawnTransferFact {
	if a == nil {
		return nil
	}
	facts := make([]SpawnTransferFact, 0, len(a.spawnTransfers))
	for _, fact := range a.spawnTransfers {
		fact.Inputs = append([]SpawnTransferInput(nil), fact.Inputs...)
		for i := range fact.Inputs {
			fact.Inputs[i].Origins = append([]string(nil), fact.Inputs[i].Origins...)
		}
		facts = append(facts, fact)
	}
	sort.Slice(facts, func(i, j int) bool {
		a, b := facts[i].Source, facts[j].Source
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
	return facts
}

// Display shares the exact provenance description between CLI and editor.
// Transfers are plans, never evidence that fallible creation succeeded.
// Rules: rules/compiler/semantic_ir.md — §109(1–4);
// rules/concurrency/spawn.md — §§10(8),11(7).
func (fact SpawnTransferFact) Display() string {
	lines := []string{fmt.Sprintf("spawn %s: child result %s; creation result %s; planned input transfers (creation success not assumed)", fact.Kind, fact.ChildResult, fact.CreationResult)}
	for _, input := range fact.Inputs {
		description := input.Role + ": " + input.Action
		if input.Place != "" {
			description += " of " + input.Place
		}
		if input.Type != "" {
			description += " (" + input.Type + ")"
		}
		if input.ReferenceKind != "" {
			description += "; reference " + input.ReferenceKind
		}
		if len(input.Origins) > 0 {
			description += "; origins " + strings.Join(input.Origins, ", ")
		}
		if input.Provenance != "" {
			description += "; provenance " + input.Provenance
		}
		description += fmt.Sprintf(" at %d:%d", input.Source.Line, input.Source.Column)
		lines = append(lines, description)
	}
	return strings.Join(lines, "; ")
}
