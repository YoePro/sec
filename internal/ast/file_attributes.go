package ast

// UnrestrictedSelector reports the deprecated wildcard `arch: "any"`, which
// selects every architecture as an omitted selector does.
// Rules: rules/foundations/attributes.md — § 17(8).
func UnrestrictedSelector(name, value string) bool {
	return name == "arch" && value == "any"
}

// TargetSelectors returns the named string selectors of an @target attribute
// or #target directive in source order, the wildcard included.
// Rules: rules/foundations/attributes.md — § 17.
func (a *Attribute) TargetSelectors() []TargetSelector {
	if a == nil {
		return nil
	}
	selectors := []TargetSelector{}
	for _, argument := range a.Arguments {
		if argument == nil || argument.Name == nil {
			continue
		}
		if literal, ok := argument.Value.(*StringLiteral); ok {
			selectors = append(selectors, TargetSelector{Token: argument.Token, Name: argument.Name.Value, Value: literal.Value})
		}
	}
	return selectors
}

// FileTargetDirectives returns the source-backed file selections in source
// order, each with its written selector list.
// Statement attributes are excluded. Deriving this view from Statements keeps
// it valid when compilation units are combined or source selection filters
// them, without a second attribute store that callers must synchronize.
//
// Rules:
//   - rules/foundations/attributes.md — §§ 14.1(2–3), 15, 25.
func (p *Program) FileTargetDirectives() []*TargetDirective {
	if p == nil {
		return nil
	}
	var directives []*TargetDirective
	for _, statement := range p.Statements {
		if directive, ok := statement.(*TargetDirective); ok && directive != nil {
			directives = append(directives, directive)
		}
	}
	return directives
}
