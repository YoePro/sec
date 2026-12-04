package debuginfo_test

import (
	"reflect"
	"testing"

	d "sec/internal/debuginfo"
	"sec/internal/lexer"
)

// sourcePoint keeps source facts from actual Unicode-scalar lexer coordinates;
// semantic IDs come from the producer rather than lookup paths or line numbers.
// Rules: rules/compiler/debug_information.md §§9–10,53–55.
func sourcePoint(t *testing.T, lookupPath string) d.StepPointDefinition {
	t.Helper()
	l := lexer.NewWithFile("α β", lookupPath)
	token := l.NextToken()
	endLine, endColumn := token.EndPosition()
	return d.StepPointDefinition{
		Operation: "callable/operation-1", Scope: "callable/body",
		Source: d.SourceProvenance{Origin: d.UserAuthored, Range: d.SourceRange{
			File:    d.SourceFileIdentity{Module: "package-A/module", RelativePath: "main.sec"},
			Content: l.SourceContent().Identity,
			Start:   d.SourcePosition{Line: uint64(token.Line), Column: uint64(token.Column)},
			End:     d.SourcePosition{Line: uint64(endLine), Column: uint64(endColumn)},
		}},
	}
}

// Step points retain semantic IDs, Unicode ranges and exact input identity
// independently of source lookup remapping, module names and physical encoding.
// Rules: rules/compiler/debug_information.md §§9–10,53–55,60.
func TestStepPointSourceIdentity(t *testing.T) {
	first := sourcePoint(t, "/build/one/main.sec")
	remapped := sourcePoint(t, "/remapped/main.sec")
	if !reflect.DeepEqual(first, remapped) {
		t.Fatal("lookup paths changed canonical provenance")
	}
	point, err := d.NewStepPoint(first)
	if err != nil || !point.IsUserStep() {
		t.Fatal(point, err)
	}
	snapshot := point.Definition()
	if snapshot.Source.Range.Start.Column != 1 || snapshot.Source.Range.End.Column != 2 {
		t.Fatal(snapshot)
	}
	if match, err := snapshot.Source.Range.Content.Matches([]byte("α β")); err != nil || !match {
		t.Fatal(match, err)
	}
	if match, err := snapshot.Source.Range.Content.Matches([]byte("α γ")); err != nil || match {
		t.Fatal(match, err)
	}
	otherModule := first
	otherModule.Source.Range.File.Module = "package-B/module"
	if otherModule.Source.Range.File == first.Source.Range.File {
		t.Fatal("module identity collapsed")
	}
	if _, err := d.NewStepPoint(otherModule); err != nil {
		t.Fatal(err)
	}
	// Identical source ranges do not merge distinct semantic operations/scopes.
	second := first
	second.Operation, second.Scope = "callable/operation-2", "callable/nested"
	other, err := d.NewStepPoint(second)
	if err != nil || other.Definition().Operation == snapshot.Operation || other.Definition().Scope == snapshot.Scope {
		t.Fatal(other, err)
	}
	// Canonical coordinates do not truncate to a target line-table's width.
	wide := first
	wide.Source.Range.Start.Line = 1 << 40
	wide.Source.Range.End.Line = (1 << 40) + 1
	wide.Source.Range.End.Column = 1
	widePoint, err := d.NewStepPoint(wide)
	if err != nil || widePoint.Definition().Source.Range.Start.Line != 1<<40 {
		t.Fatal(widePoint, err)
	}
}

// Inline and synthetic attribution is detached at installation and inspection;
// generated code never impersonates a source step, even inside logical inlining.
// Rules: rules/compiler/debug_information.md §§9–11,15–18.
func TestStepPointOriginsAndIsolation(t *testing.T) {
	definition := sourcePoint(t, "main.sec")
	definition.Source.Origin = d.InlinedUser
	definition.Source.InlineChain = []d.InlineFrame{
		{Callable: "module/Outer[int]", CallSite: definition.Source.Range},
		{Callable: "module/Inner[string]", CallSite: definition.Source.Range},
	}
	point, err := d.NewStepPoint(definition)
	if err != nil || !point.IsUserStep() {
		t.Fatal(point, err)
	}
	definition.Source.InlineChain[0].Callable = "mutated"
	snapshot := point.Definition()
	snapshot.Source.InlineChain[1].Callable = "mutated"
	if frames := point.Definition().Source.InlineChain; frames[0].Callable != "module/Outer[int]" || frames[1].Callable != "module/Inner[string]" {
		t.Fatal(frames)
	}
	definition = point.Definition()
	definition.Source.Origin = d.Synthesized
	definition.Source.SyntheticOrigin = &d.SyntheticOrigin{Operation: "source/try", Source: definition.Source.Range}
	synthetic, err := d.NewStepPoint(definition)
	if err != nil || synthetic.IsUserStep() {
		t.Fatal(synthetic, err)
	}
	definition.Source.SyntheticOrigin.Operation = "mutated"
	snapshot = synthetic.Definition()
	snapshot.Source.SyntheticOrigin.Operation = "mutated"
	if synthetic.Definition().Source.SyntheticOrigin.Operation != "source/try" {
		t.Fatal("synthetic cause aliases mutable input/output")
	}
	// Machinery with no meaningful source attribution remains explicitly synthetic.
	definition.Source = d.SourceProvenance{Origin: d.Synthesized}
	unknown, err := d.NewStepPoint(definition)
	if err != nil || unknown.IsUserStep() || unknown.Definition().Source.Range != (d.SourceRange{}) {
		t.Fatal(unknown, err)
	}
	// A missing end is preserved as missing, rather than replaced by the start.
	definition = sourcePoint(t, "main.sec")
	definition.Source.Range.End = d.SourcePosition{}
	unknownEnd, err := d.NewStepPoint(definition)
	if err != nil || unknownEnd.Definition().Source.Range.End != (d.SourcePosition{}) {
		t.Fatal(unknownEnd, err)
	}
}

// Invalid and contradictory facts fail before a usable step is published.
// Rules: rules/compiler/debug_information.md §§7,9–11,18,53–55.
func TestStepPointRejectsInvalidEvidence(t *testing.T) {
	cases := map[string]func(*d.StepPointDefinition){
		"no operation":         func(x *d.StepPointDefinition) { x.Operation = "" },
		"no scope":             func(x *d.StepPointDefinition) { x.Scope = "" },
		"unknown origin":       func(x *d.StepPointDefinition) { x.Source.Origin = d.UnknownOrigin },
		"invalid origin":       func(x *d.StepPointDefinition) { x.Source.Origin = 255 },
		"no module":            func(x *d.StepPointDefinition) { x.Source.Range.File.Module = "" },
		"absolute file":        func(x *d.StepPointDefinition) { x.Source.Range.File.RelativePath = "/host/main.sec" },
		"parent file":          func(x *d.StepPointDefinition) { x.Source.Range.File.RelativePath = "../main.sec" },
		"noncanonical file":    func(x *d.StepPointDefinition) { x.Source.Range.File.RelativePath = "a/../main.sec" },
		"windows file":         func(x *d.StepPointDefinition) { x.Source.Range.File.RelativePath = `C:\main.sec` },
		"no content":           func(x *d.StepPointDefinition) { x.Source.Range.Content = d.SourceContentIdentity{} },
		"no start":             func(x *d.StepPointDefinition) { x.Source.Range.Start = d.SourcePosition{} },
		"partial end":          func(x *d.StepPointDefinition) { x.Source.Range.End.Column = 0 },
		"reversed lines":       func(x *d.StepPointDefinition) { x.Source.Range.Start.Line = 3 },
		"reversed columns":     func(x *d.StepPointDefinition) { x.Source.Range.Start.Column = 3 },
		"inline without chain": func(x *d.StepPointDefinition) { x.Source.Origin = d.InlinedUser },
		"chain without inline origin": func(x *d.StepPointDefinition) {
			x.Source.InlineChain = []d.InlineFrame{{Callable: "callee", CallSite: x.Source.Range}}
		},
		"inline without identity": func(x *d.StepPointDefinition) {
			x.Source.Origin = d.InlinedUser
			x.Source.InlineChain = []d.InlineFrame{{CallSite: x.Source.Range}}
		},
		"inline without callsite": func(x *d.StepPointDefinition) {
			x.Source.Origin = d.InlinedUser
			x.Source.InlineChain = []d.InlineFrame{{Callable: "callee"}}
		},
		"user with synthetic cause": func(x *d.StepPointDefinition) {
			x.Source.SyntheticOrigin = &d.SyntheticOrigin{Operation: "cause", Source: x.Source.Range}
		},
		"synthetic without cause operation": func(x *d.StepPointDefinition) {
			x.Source.Origin = d.Synthesized
			x.Source.SyntheticOrigin = &d.SyntheticOrigin{Source: x.Source.Range}
		},
		"synthetic without cause source": func(x *d.StepPointDefinition) {
			x.Source.Origin = d.Synthesized
			x.Source.SyntheticOrigin = &d.SyntheticOrigin{Operation: "cause"}
		},
		"partial synthetic range": func(x *d.StepPointDefinition) {
			x.Source.Origin = d.Synthesized
			x.Source.Range = d.SourceRange{Start: d.SourcePosition{Line: 1, Column: 1}}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			definition := sourcePoint(t, "main.sec")
			mutate(&definition)
			point, err := d.NewStepPoint(definition)
			if err == nil || point.Validate() == nil || point.IsUserStep() {
				t.Fatal("published invalid evidence", point, err)
			}
		})
	}
	if (d.StepPoint{}).Validate() == nil || (d.StepPoint{}).IsUserStep() {
		t.Fatal("zero point invented user provenance")
	}
}
