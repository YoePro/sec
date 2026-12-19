package sema

import (
	"sort"
	"strings"

	"sec/internal/layout"
	"sec/internal/lexer"
)

// LayoutQueryFact is the canonical answer of one static type layout query
// (`T.SizeOf`) under the analyzer's selected plan. Semantic IR folds the same
// resolver result to its `uint` constant, and LSP hover and `sec analyse`
// present Display, so compiler and tooling agree byte for byte.
type LayoutQueryFact struct {
	Source lexer.Token
	// Subject is the display name of the queried type.
	Subject string
	// Resolved reports a complete canonical layout under a selected plan;
	// SizeBytes and AlignBytes are its exact decimal values.
	Resolved    bool
	SizeBytes   string
	AlignBytes  string
	StrideBytes string
	// FieldOffsets are a struct's stored fields as `name@offset` in
	// declaration order (layout.md § 9); empty for other layouts.
	FieldOffsets []string
	// Target is the plan's os-arch, empty without a selected plan.
	Target    string
	Stability string
	// Missing explains an unresolved query: no plan or the missing facts.
	Missing []string
	// Descriptor marks a descriptor-sized type whose value SizeOf is a
	// payload observation instead (string, StringView).
	Descriptor bool
}

// LayoutQueryFacts lists every resolved type receiver of `T.SizeOf` in
// source order with its canonical layout answer.
// Rules: rules/compiler/compiler_known_members.md — § 15(4);
// rules/memory/layout.md — §§ 7, 18-19.
func (a *Analyzer) LayoutQueryFacts() []LayoutQueryFact {
	if a == nil {
		return nil
	}
	keys := make([]sourceTokenKey, 0, len(a.sizeOfTypeSubjects))
	for key := range a.sizeOfTypeSubjects {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].File != keys[j].File {
			return keys[i].File < keys[j].File
		}
		if keys[i].Line != keys[j].Line {
			return keys[i].Line < keys[j].Line
		}
		return keys[i].Column < keys[j].Column
	})
	facts := make([]LayoutQueryFact, 0, len(keys))
	for _, key := range keys {
		facts = append(facts, a.layoutQueryFact(key))
	}
	return facts
}

// LayoutQueryFactAt answers the `T.SizeOf` query whose SizeOf token is at
// the exact source position.
// Rules: rules/compiler/compiler_known_members.md — § 15(4).
func (a *Analyzer) LayoutQueryFactAt(file string, line, column int) (LayoutQueryFact, bool) {
	if a == nil {
		return LayoutQueryFact{}, false
	}
	key := sourceTokenKey{File: file, Line: line, Column: column}
	if _, ok := a.sizeOfTypeSubjects[key]; !ok {
		return LayoutQueryFact{}, false
	}
	return a.layoutQueryFact(key), true
}

// layoutQueryFact resolves one recorded subject through the same resolver
// ResolvedTypeSizeOf and the Semantic IR fold use; without a plan the
// answer stays unresolved instead of guessing host widths.
// Rules: rules/memory/layout.md — §§ 7, 9, 18-19; rules/types/types.md — Valid UTF-8 invariant.
func (a *Analyzer) layoutQueryFact(key sourceTokenKey) LayoutQueryFact {
	subject := a.sizeOfTypeSubjects[key]
	fact := LayoutQueryFact{
		Source:     lexer.Token{File: key.File, Line: key.Line, Column: key.Column, Lexeme: "SizeOf"},
		Subject:    typeDisplayName(subject),
		Descriptor: IsStringValueType(subject) || subject.Kind == StringViewType,
	}
	if os, arch := a.PlanTarget(); os != "" && arch != "" {
		fact.Target = os + "-" + arch
	}
	model := a.parameterCostModel()
	if model.resolver == nil {
		fact.Missing = []string{"no target plan is selected"}
		return fact
	}
	resolved := model.resolver.Resolve(a.LayoutRequirementOf(subject))
	fact.Stability = string(resolved.Stability)
	if !resolved.Complete() || resolved.SizeBytes == nil || resolved.AlignBytes == nil {
		fact.Missing = append([]string(nil), resolved.Missing...)
		if len(fact.Missing) == 0 {
			fact.Missing = []string{"layout is " + string(resolved.Completeness)}
		}
		return fact
	}
	fact.Resolved = true
	fact.SizeBytes = resolved.SizeBytes.String()
	fact.AlignBytes = resolved.AlignBytes.String()
	if stride, ok := a.ResolvedElementStrideOf(subject); ok {
		fact.StrideBytes = stride.String()
	}
	for _, field := range resolved.Fields {
		// Descriptor fields are plan-selected internals, not source fields.
		if resolved.Kind != layout.LayoutStruct || field.Offset == nil {
			continue
		}
		fact.FieldOffsets = append(fact.FieldOffsets, field.Name+"@"+field.Offset.String())
	}
	if fact.Stability == "" {
		fact.Stability = string(layout.LayoutStabilityUnknown)
	}
	return fact
}

// Display is the shared presentation of a layout query for hover and
// `sec analyse`: the exact value with its plan and stability, or why it is
// unresolved.
// Rules: rules/memory/layout.md — §§ 7, 33-35.
func (fact LayoutQueryFact) Display() string {
	query := "`" + fact.Subject + ".SizeOf`"
	if !fact.Resolved {
		return "Layout query " + query + ": unresolved (" + strings.Join(fact.Missing, "; ") + ")"
	}
	shape := "alignment " + fact.AlignBytes
	if fact.StrideBytes != "" {
		shape += ", stride " + fact.StrideBytes
	}
	if len(fact.FieldOffsets) != 0 {
		shape += "; fields " + strings.Join(fact.FieldOffsets, ", ")
	}
	text := "Layout query " + query + " = " + fact.SizeBytes + " bytes (" + shape + ") on " + fact.Target + ", " + fact.Stability
	if fact.Descriptor {
		text += "; descriptor size, a value's SizeOf is its UTF-8 byte count"
	}
	return text
}
