package sema

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// SourceSelection is the part of a concrete CompilationPlan that selects
// active source (attributes.md §§ 13–28): the plan's target identity by
// selector name (os, arch, cpu, device, board; a selector the plan does not
// define never matches) and the typed compile-time parameters `config.<name>`.
// Normalize, when set, canonicalizes a selector value before comparison.
type SourceSelection struct {
	Target     map[string]string
	Parameters map[string]CompileTimeParameter
	Normalize  func(selector, value string) string
	// Impossible, when set, uses the compiler's target knowledge to find a
	// selector that no plan can match. It returns the selector and why.
	Impossible func(selectors []ast.TargetSelector) (selector ast.TargetSelector, reason error)
}

// CompileTimeParameter is one typed project parameter (projects.md § 24):
// Kind is "bool", "integer", "float" or "string"; Text is the canonical value.
type CompileTimeParameter struct {
	Kind string
	Bool bool
	Text string
}

// SetSourceSelection configures the plan facts that select active source.
// Without it every declaration is active, as before source selection.
func (a *Analyzer) SetSourceSelection(selection SourceSelection) {
	a.recordConfiguration(func(b *Analyzer) { b.SetSourceSelection(selection) })
	a.sourceSelection = &selection
}

// ActiveProgram is the program this analysis analyzed after source
// selection: excluded declarations are absent, so Semantic IR and lowering
// built from it never see them. Tooling keeps the complete parsed program.
func (a *Analyzer) ActiveProgram() *ast.Program {
	if a == nil {
		return nil
	}
	return a.activeProgram
}

// ExcludedDeclarations are the top-level statements source selection
// removed from this analysis, parsed but inactive (attributes.md § 13(2)).
func (a *Analyzer) ExcludedDeclarations() []ast.Statement {
	if a == nil {
		return nil
	}
	return append([]ast.Statement(nil), a.excludedStatements...)
}

// sourceActivity decides which statements of a program one plan selects: the
// file's #target, the enclosing declaration groups, and the statement's own
// @target and @when, combined by AND.
type sourceActivity struct {
	selection SourceSelection
	files     map[string]*ast.TargetDirective
	groups    []*ast.TargetGroup
}

// activity reads the file directives and declaration groups of statements.
// Rules: rules/foundations/attributes.md — §§ 13, 15, 16.1.
func (selection SourceSelection) activity(statements []ast.Statement) sourceActivity {
	activity := sourceActivity{selection: selection, files: map[string]*ast.TargetDirective{}}
	for _, statement := range statements {
		switch statement := statement.(type) {
		case *ast.TargetDirective:
			if statement != nil && activity.files[statement.Token.File] == nil {
				activity.files[statement.Token.File] = statement
			}
		case *ast.TargetGroup:
			if statement != nil {
				activity.groups = append(activity.groups, statement)
			}
		}
	}
	return activity
}

// enclosing returns the selectors of the declaration groups around a token,
// outermost first.
// Rules: rules/foundations/attributes.md — § 16.1(3).
func (activity sourceActivity) enclosing(token lexer.Token) []ast.TargetSelector {
	var selectors []ast.TargetSelector
	for _, group := range activity.groups {
		if group.Contains(token) {
			selectors = append(selectors, group.Attribute.TargetSelectors()...)
		}
	}
	return selectors
}

// fileActive reports whether the file of a token has no #target or one that
// matches the plan.
// Rules: rules/foundations/attributes.md — § 15.
func (activity sourceActivity) fileActive(file string) bool {
	directive := activity.files[file]
	return directive == nil || activity.selection.targetMatches(directive.Selectors)
}

// own evaluates the @target and @when of one statement. selects reports that
// it has any; a condition that has no value selects nothing.
// Rules: rules/foundations/attributes.md — §§ 16, 26–28.
func (activity sourceActivity) own(statement ast.Statement) (target []ast.TargetSelector, selects, active bool, problems []Error) {
	active = true
	for _, attribute := range ast.StatementAttributes(statement) {
		if attribute == nil || attribute.Name == nil {
			continue
		}
		switch attribute.Name.Value {
		case "target":
			selects = true
			target = attribute.TargetSelectors()
			active = active && activity.selection.targetMatches(target)
		case "when":
			selects = true
			if len(attribute.Arguments) != 1 || attribute.Arguments[0] == nil {
				continue
			}
			value, problem := activity.selection.whenValue(attribute.Arguments[0].Value)
			if problem != nil {
				problems = append(problems, *problem)
			}
			active = active && problem == nil && value
		}
	}
	return target, selects, active, problems
}

// Active returns the activity of the statements of one program under the plan.
// Loaders use it to leave out the files and imports that the plan excludes, so
// they agree with the analysis that follows.
// Rules: rules/foundations/attributes.md — §§ 13, 31, 79; rules/projects/modules.md — § 3.
func (selection SourceSelection) Active(program *ast.Program) func(ast.Statement) bool {
	if program == nil || selection.Target == nil {
		return func(ast.Statement) bool { return true }
	}
	activity := selection.activity(program.Statements)
	return func(statement ast.Statement) bool {
		token := selectionStatementToken(statement)
		_, _, active, _ := activity.own(statement)
		return active && activity.fileActive(token.File) && selection.targetMatches(activity.enclosing(token))
	}
}

// FileActive reports whether the #target of a parsed source file admits the
// plan. A file without one belongs to every plan.
// Rules: rules/foundations/attributes.md — §§ 15, 25; rules/projects/modules.md — § 3.
func (selection SourceSelection) FileActive(program *ast.Program) bool {
	for _, directive := range program.FileTargetDirectives() {
		if selection.Target != nil && !selection.targetMatches(directive.Selectors) {
			return false
		}
	}
	return true
}

// selectActiveSource applies #target, @target (statements and declaration
// groups) and @when (attributes.md § 13 steps 2–5) and returns the active
// program with the selection diagnostics.
// Rules: rules/foundations/attributes.md — §§ 13, 15–17, 21–28; rules/projects/projects.md — § 24.
func (a *Analyzer) selectActiveSource(program *ast.Program) (*ast.Program, []Error) {
	a.excludedStatements = nil
	a.sourceActivity = sourceActivity{}
	if program == nil || a.sourceSelection == nil {
		return program, nil
	}
	selection := *a.sourceSelection
	activity := selection.activity(append(append([]ast.Statement(nil), program.Statements...), program.ExcludedSources...))
	a.sourceActivity = activity
	errors := []Error{}
	fileImpossible := map[string]bool{}
	files := []string{}
	for file := range activity.files {
		files = append(files, file)
	}
	sort.Strings(files)
	for _, file := range files {
		found := selection.impossibleTarget("#target", activity.files[file].Selectors)
		fileImpossible[file] = len(found) != 0
		errors = append(errors, found...)
	}
	// A condition is judged together with the ones around it. Where those are
	// impossible already, one report is enough.
	combined := func(token lexer.Token, outer, own []ast.TargetSelector) []Error {
		if directive := activity.files[token.File]; directive != nil {
			outer = append(append([]ast.TargetSelector(nil), directive.Selectors...), outer...)
		}
		if fileImpossible[token.File] || len(selection.impossibleTarget("@target", outer)) != 0 {
			return nil
		}
		return selection.impossibleTarget("@target", append(append([]ast.TargetSelector(nil), outer...), own...))
	}
	for _, group := range activity.groups {
		errors = append(errors, combined(group.Token, activity.enclosing(group.Token), group.Attribute.TargetSelectors())...)
	}
	active := make([]ast.Statement, 0, len(program.Statements))
	variants := []selectionVariant{}
	for _, statement := range program.Statements {
		if _, group := statement.(*ast.TargetGroup); group {
			continue
		}
		token := selectionStatementToken(statement)
		if !activity.fileActive(token.File) {
			if _, directive := statement.(*ast.TargetDirective); !directive {
				a.excludedStatements = append(a.excludedStatements, statement)
			}
			continue
		}
		groups := activity.enclosing(token)
		own, selects, selected, problems := activity.own(statement)
		errors = append(errors, problems...)
		if len(own) != 0 {
			errors = append(errors, combined(token, groups, own)...)
		}
		target := append(groups, own...)
		selected = selected && selection.targetMatches(target)
		if selects || len(groups) != 0 {
			if name, kind, ok := selectionIdentity(statement); ok {
				variants = append(variants, selectionVariant{statement: statement, name: name, kind: kind, target: target, active: selected})
			}
		}
		if !selected {
			a.excludedStatements = append(a.excludedStatements, statement)
			continue
		}
		active = append(active, statement)
	}
	for _, statement := range program.ExcludedSources {
		switch statement.(type) {
		case *ast.TargetDirective, *ast.TargetGroup:
		default:
			a.excludedStatements = append(a.excludedStatements, statement)
		}
	}
	shapeErrors, duplicates := checkSelectionVariants(variants, selection)
	errors = append(errors, shapeErrors...)
	if len(duplicates) > 0 {
		filtered := active[:0:0]
		for _, statement := range active {
			if !duplicates[statement] {
				filtered = append(filtered, statement)
			}
		}
		active = filtered
	}
	selected := *program
	selected.Statements, selected.ExcludedSources = active, nil
	return &selected, errors
}

// reportDeprecatedTargetSelectors warns about `arch: "any"` in the program's
// own sources, selected by the plan or not.
// Rules: rules/foundations/attributes.md — § 17(8).
func (a *Analyzer) reportDeprecatedTargetSelectors(program *ast.Program) {
	if program == nil {
		return
	}
	report := func(attribute *ast.Attribute) {
		if attribute == nil || !a.userSource(attribute.Token) {
			return
		}
		for _, selector := range attribute.TargetSelectors() {
			if ast.UnrestrictedSelector(selector.Name, selector.Value) {
				a.addWarningAtTokenWithMetadata(selector.Token, diagnostics.DeprecatedTargetSelector,
					"Omit `arch`; a selection without it matches every architecture.",
					"arch: %q in %s%s is deprecated", selector.Value, attribute.Token.Lexeme, attribute.Name.Value)
			}
		}
	}
	for _, statement := range append(append([]ast.Statement(nil), program.Statements...), program.ExcludedSources...) {
		switch statement := statement.(type) {
		case *ast.TargetDirective:
			if statement != nil {
				report(statement.Attribute)
			}
		case *ast.TargetGroup:
			if statement != nil {
				report(statement.Attribute)
			}
		default:
			for _, attribute := range ast.StatementAttributes(statement) {
				if attribute != nil && attribute.Name != nil && attribute.Name.Value == "target" {
					report(attribute)
				}
			}
		}
	}
}

// restrictingSelectors leaves out the wildcard, which restricts nothing.
// Rules: rules/foundations/attributes.md — § 17(8).
func restrictingSelectors(selectors []ast.TargetSelector) []ast.TargetSelector {
	restricting := make([]ast.TargetSelector, 0, len(selectors))
	for _, selector := range selectors {
		if !ast.UnrestrictedSelector(selector.Name, selector.Value) {
			restricting = append(restricting, selector)
		}
	}
	return restricting
}

// targetMatches applies logical AND over the supplied selectors; a selector
// the plan does not define does not match (attributes.md § 17(4)–(6)).
func (selection SourceSelection) targetMatches(selectors []ast.TargetSelector) bool {
	for _, selector := range restrictingSelectors(selectors) {
		planValue, defined := selection.Target[selector.Name]
		if !defined {
			return false
		}
		value := selector.Value
		if selection.Normalize != nil {
			value = selection.Normalize(selector.Name, value)
			planValue = selection.Normalize(selector.Name, planValue)
		}
		if value != planValue {
			return false
		}
	}
	return true
}

// impossibleTarget reports a selection that no plan can match: a value the
// compiler's target knowledge does not have, or values that exclude each other.
// Rules: rules/foundations/attributes.md — § 20(4).
func (selection SourceSelection) impossibleTarget(form string, selectors []ast.TargetSelector) []Error {
	if selection.Impossible == nil {
		return nil
	}
	selector, reason := selection.Impossible(restrictingSelectors(selectors))
	if reason == nil {
		return nil
	}
	issue := selectionError(selector.Token, diagnostics.ImpossibleTargetSelection,
		"Correct the selector, or remove a declaration that no target can select. `sec platform target list` shows the targets.",
		"%s can never match: %s", form, reason)
	issue.Arguments = diagnostics.WithPlatformCause(nil, diagnostics.PlatformCauseOf(reason))
	return []Error{issue}
}

// selectionValue is a typed value of the @when condition language.
type selectionValue struct {
	kind string
	text string
}

// whenValue evaluates a restricted @when condition (attributes.md § 28):
// boolean `config.<name>` parameters, true, false, !, &&, ||, == and !=.
// It runs while the compilation is planned and never calls user code.
func (selection SourceSelection) whenValue(expr ast.Expression) (bool, *Error) {
	value, problem := selection.whenOperand(expr)
	if problem != nil {
		return false, problem
	}
	if value.kind != "bool" {
		e := selectionError(expressionToken(expr), diagnostics.UnknownConfigParameter,
			"An @when condition is boolean: use a bool parameter or compare a parameter with ==/!=.",
			"@when condition %s is %s, not bool", expr.String(), value.kind)
		return false, &e
	}
	return value.text == "true", nil
}

func (selection SourceSelection) whenOperand(expr ast.Expression) (selectionValue, *Error) {
	switch expr := expr.(type) {
	case *ast.BooleanLiteral:
		return selectionValue{kind: "bool", text: fmt.Sprint(expr.Value)}, nil
	case *ast.IntegerLiteral:
		return selectionValue{kind: "integer", text: expr.Token.Lexeme}, nil
	case *ast.StringLiteral:
		return selectionValue{kind: "string", text: expr.Value}, nil
	case *ast.MemberExpression:
		object, ok := expr.Object.(*ast.Identifier)
		if ok && object.Value == "config" && expr.Property != nil {
			parameter, defined := selection.Parameters[expr.Property.Value]
			if !defined {
				known := make([]string, 0, len(selection.Parameters))
				for name := range selection.Parameters {
					known = append(known, name)
				}
				sort.Strings(known)
				help := "Declare it under [parameters] in the project manifest."
				if len(known) > 0 {
					help += " Declared parameters: " + strings.Join(known, ", ") + "."
				}
				e := selectionError(expr.Property.Token, diagnostics.UnknownConfigParameter, help,
					"unknown compile-time parameter config.%s", expr.Property.Value)
				return selectionValue{}, &e
			}
			if parameter.Kind == "bool" {
				return selectionValue{kind: "bool", text: fmt.Sprint(parameter.Bool)}, nil
			}
			return selectionValue{kind: parameter.Kind, text: parameter.Text}, nil
		}
	case *ast.PrefixExpression:
		if expr.Operator == "!" {
			value, problem := selection.whenValue(expr.Right)
			if problem != nil {
				return selectionValue{}, problem
			}
			return selectionValue{kind: "bool", text: fmt.Sprint(!value)}, nil
		}
	case *ast.InfixExpression:
		switch expr.Operator {
		case "&&", "||":
			left, problem := selection.whenValue(expr.Left)
			if problem != nil {
				return selectionValue{}, problem
			}
			right, problem := selection.whenValue(expr.Right)
			if problem != nil {
				return selectionValue{}, problem
			}
			result := left && right
			if expr.Operator == "||" {
				result = left || right
			}
			return selectionValue{kind: "bool", text: fmt.Sprint(result)}, nil
		case "==", "!=":
			left, problem := selection.whenOperand(expr.Left)
			if problem != nil {
				return selectionValue{}, problem
			}
			right, problem := selection.whenOperand(expr.Right)
			if problem != nil {
				return selectionValue{}, problem
			}
			if left.kind != right.kind {
				e := selectionError(expr.Token, diagnostics.UnknownConfigParameter, "Compare a parameter with a literal of its own type.",
					"@when compares %s with %s", left.kind, right.kind)
				return selectionValue{}, &e
			}
			equal := left.text == right.text
			if expr.Operator == "!=" {
				equal = !equal
			}
			return selectionValue{kind: "bool", text: fmt.Sprint(equal)}, nil
		}
	}
	// The plan-time evaluator never calls user code: selecting the active
	// source graph cannot depend on that graph's semantics (§ 5(3)–(4)).
	if offending, what := planTimeViolation(expr); offending != nil {
		if _, call := offending.(*ast.CallExpression); call || what != "this expression" {
			e := planTimeArgumentError("when", offending, what)
			return selectionValue{}, &e
		}
	}
	e := selectionError(expressionToken(expr), diagnostics.AttributeInvalidArgument,
		"Target identity belongs in @target; @when combines config.<name> parameters only.",
		"@when conditions use config.<name>, true, false, !, &&, ||, ==, and != only")
	return selectionValue{}, &e
}

// selectionVariant is one top-level declaration carrying selection
// attributes, with its logical identity.
type selectionVariant struct {
	statement ast.Statement
	name      string
	kind      string
	target    []ast.TargetSelector
	active    bool
}

// selectionIdentity names the logical symbol a selectable declaration
// defines: functions by name and impl target, types, variables and
// interfaces by name.
func selectionIdentity(statement ast.Statement) (string, string, bool) {
	switch statement := statement.(type) {
	case *ast.FunctionDeclaration:
		if statement.Name == nil {
			return "", "", false
		}
		return statement.Name.Value, "function", true
	case *ast.LetStatement:
		if statement.Name == nil {
			return "", "", false
		}
		return statement.Name.Value, "variable", true
	case *ast.TypeDeclStatement:
		if statement.Name == nil {
			return "", "", false
		}
		return statement.Name.Value, "type", true
	case *ast.EnumDeclaration:
		if statement.Name == nil {
			return "", "", false
		}
		return statement.Name.Value, "type", true
	case *ast.InterfaceDeclaration:
		if statement.Name == nil {
			return "", "", false
		}
		return statement.Name.Value, "type", true
	}
	return "", "", false
}

// exclusiveTargets reports whether two @target selections can never both
// match one plan: some selector both name has different values.
// Rules: rules/foundations/attributes.md — §§ 17(8), 20(3), 21.
func (selection SourceSelection) exclusiveTargets(left, right []ast.TargetSelector) bool {
	normal := func(selector ast.TargetSelector) string {
		if selection.Normalize == nil {
			return selector.Value
		}
		return selection.Normalize(selector.Name, selector.Value)
	}
	for _, l := range restrictingSelectors(left) {
		for _, r := range restrictingSelectors(right) {
			if l.Name == r.Name && normal(l) != normal(r) {
				return true
			}
		}
	}
	return false
}

// checkSelectionVariants validates declaration variants (attributes.md
// §§ 21–23): mutually exclusive variants of one symbol must have the same
// public shape, and two variants active in this plan with the same shape
// are an overlap rejected rather than resolved by specificity. It returns
// the later overlapping declarations, which are removed so ordinary
// duplicate checks do not report them again.
func checkSelectionVariants(variants []selectionVariant, selection SourceSelection) ([]Error, map[ast.Statement]bool) {
	errors := []Error{}
	duplicates := map[ast.Statement]bool{}
	for i := 0; i < len(variants); i++ {
		for j := i + 1; j < len(variants); j++ {
			left, right := variants[i], variants[j]
			if left.name != right.name || left.kind != right.kind {
				continue
			}
			leftShape, rightShape := declarationShape(left.statement), declarationShape(right.statement)
			if selection.exclusiveTargets(left.target, right.target) {
				if leftShape != rightShape {
					e := selectionError(selectionStatementToken(right.statement), diagnostics.IncompatibleVariantShape,
						"Target variants of one symbol keep one public shape; only bodies, addresses and private details may differ.",
						"target variant of `%s` has public shape %s, but the variant at %d:%d has %s", right.name, rightShape,
						selectionStatementToken(left.statement).Line, selectionStatementToken(left.statement).Column, leftShape)
					attachPrevious(&e, selectionStatementToken(left.statement))
					errors = append(errors, e)
				}
				continue
			}
			if left.active && right.active && (left.kind != "function" || leftShape == rightShape) && !duplicates[right.statement] {
				plan := []string{}
				for _, name := range []string{"os", "arch", "cpu", "device", "board"} {
					if value, ok := selection.Target[name]; ok {
						plan = append(plan, name+" = "+value)
					}
				}
				e := selectionError(selectionStatementToken(right.statement), diagnostics.OverlappingTargetVariants,
					"Make the variants' selectors mutually exclusive; the compiler never picks the more specific one.",
					"multiple active target variants define `%s` for this compilation plan (%s)", right.name, strings.Join(plan, ", "))
				attachPrevious(&e, selectionStatementToken(left.statement))
				errors = append(errors, e)
				duplicates[right.statement] = true
			}
		}
	}
	return errors, duplicates
}

// declarationShape renders the public shape of a declaration variant
// (attributes.md § 23(2)–(4)).
func declarationShape(statement ast.Statement) string {
	switch statement := statement.(type) {
	case *ast.FunctionDeclaration:
		parameters := []string{}
		for _, parameter := range statement.Parameters {
			if parameter != nil && parameter.Type != nil {
				parameters = append(parameters, typeReferenceDisplayName(parameter.Type))
			}
		}
		result := "void"
		if statement.ReturnType != nil {
			result = typeReferenceDisplayName(statement.ReturnType)
		}
		shape := fmt.Sprintf("fn[%d](%s) %s", len(statement.GenericParameters), strings.Join(parameters, ", "), result)
		if statement.Unsafe {
			shape = "unsafe " + shape
		}
		if statement.Extern {
			abi := statement.ABI
			if abi == "" {
				abi = "default"
			}
			shape = "extern(" + abi + ") " + shape
		}
		if effects := declaredEffectShape(statement.Attributes); effects != "" {
			shape += " " + effects
		}
		return shape
	case *ast.LetStatement:
		declared := "inferred"
		if statement.Type != nil {
			declared = typeReferenceDisplayName(statement.Type)
		}
		mutable := ""
		if statement.Mutable {
			mutable = "mut "
		}
		return "let " + mutable + declared
	}
	return fmt.Sprintf("%T", statement)
}

// variantEffectAttributes are the declared effect and callable guarantees
// that belong to a function variant's public shape (attributes.md § 23(2)
// "compatible declared effects"); selection attributes and target-binding
// details such as @address or @interrupt vectors may differ (§ 23(5)).
var variantEffectAttributes = map[string]bool{
	"noAlloc": true, "noPanic": true, "noBlock": true, "isr": true,
	"interruptSafe": true, "stackBound": true, "noReentry": true,
}

// declaredEffectShape renders the declared guarantees of a variant in a
// canonical order, with their arguments, so variants that promise different
// effects to callers have different public shapes.
//
// Rules: rules/foundations/attributes.md — § 23(2), § 76 "Attribute order".
func declaredEffectShape(attributes []*ast.Attribute) string {
	effects := []string{}
	for _, attribute := range attributes {
		if attribute == nil || attribute.Name == nil || !variantEffectAttributes[attribute.Name.Value] {
			continue
		}
		arguments := []string{}
		for _, argument := range attribute.Arguments {
			if argument == nil || argument.Value == nil {
				continue
			}
			text := argument.Value.String()
			if argument.Name != nil {
				text = argument.Name.Value + ": " + text
			}
			arguments = append(arguments, text)
		}
		sort.Strings(arguments)
		effect := "@" + attribute.Name.Value
		if len(arguments) > 0 {
			effect += "(" + strings.Join(arguments, ", ") + ")"
		}
		effects = append(effects, effect)
	}
	sort.Strings(effects)
	return strings.Join(effects, " ")
}

func attachPrevious(e *Error, previous lexer.Token) {
	e.PreviousFile, e.PreviousLine, e.PreviousColumn = previous.File, previous.Line, previous.Column
	e.RelatedLabel = "other variant"
}

func selectionError(token lexer.Token, id, help, format string, args ...any) Error {
	endLine, endColumn := token.EndPosition()
	return Error{ID: id, Severity: diagnostics.SeverityError, Help: help, Message: fmt.Sprintf(format, args...),
		File: token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn}
}

// selectionStatementToken locates a top-level statement.
func selectionStatementToken(statement ast.Statement) lexer.Token {
	switch statement := statement.(type) {
	case *ast.FunctionDeclaration:
		if statement.Name != nil {
			return statement.Name.Token
		}
	case *ast.LetStatement:
		if statement.Name != nil {
			return statement.Name.Token
		}
	case *ast.TypeDeclStatement:
		if statement.Name != nil {
			return statement.Name.Token
		}
	}
	return statementToken(statement)
}

// explainUnavailableVariants turns an unresolved use of a symbol that exists
// only in excluded variants into a target-aware diagnostic naming the plan
// and the variants that would provide it (attributes.md § 24).
// Rules: rules/foundations/attributes.md — § 24 "No active variant".
func (a *Analyzer) explainUnavailableVariants() {
	if a.sourceSelection == nil || len(a.excludedStatements) == 0 {
		return
	}
	variants := map[string][]string{}
	for _, statement := range a.excludedStatements {
		name, _, ok := selectionIdentity(statement)
		if !ok {
			continue
		}
		variants[name] = append(variants[name], a.variantCondition(statement))
	}
	if len(variants) == 0 {
		return
	}
	plan := []string{}
	for _, name := range []string{"os", "arch", "cpu", "device", "board"} {
		if value, ok := a.sourceSelection.Target[name]; ok {
			plan = append(plan, name+" = "+value)
		}
	}
	for index := range a.errors {
		message := a.errors[index].Message
		name := ""
		for _, prefix := range []string{"undefined variable ", "unknown function or type ", "unknown type "} {
			if strings.HasPrefix(message, prefix) {
				name = strings.TrimPrefix(message, prefix)
			}
		}
		available, excluded := variants[name]
		if name == "" || !excluded {
			continue
		}
		sort.Strings(available)
		a.errors[index].ID = diagnostics.NoActiveVariant
		a.errors[index].Message = fmt.Sprintf("`%s` is unavailable for this compilation plan (%s); available variants: %s", name, strings.Join(plan, ", "), strings.Join(available, "; "))
		a.errors[index].Help = "Select a plan that one of the variants matches, or add a variant for this plan."
	}
}

// variantCondition renders the selection that excluded a declaration: its
// #target, the @target of its groups and its own, and its @when condition.
func (a *Analyzer) variantCondition(statement ast.Statement) string {
	parts := a.variantConditionParts(statement)
	if len(parts) == 0 {
		return "unconditional"
	}
	return strings.Join(parts, ", ")
}

// variantConditionParts lists the selection conditions of one declaration.
// Rules: rules/projects/projects.md — source selection; rules/compiler/compiler_pipeline.md — selected source authority.
func (a *Analyzer) variantConditionParts(statement ast.Statement) []string {
	parts := []string{}
	token := selectionStatementToken(statement)
	outer := a.sourceActivity.enclosing(token)
	if directive := a.sourceActivity.files[token.File]; directive != nil {
		outer = append(append([]ast.TargetSelector(nil), directive.Selectors...), outer...)
	}
	for _, selector := range restrictingSelectors(outer) {
		parts = append(parts, selector.Name+" = "+strconv.Quote(selector.Value))
	}
	for _, attribute := range ast.StatementAttributes(statement) {
		if attribute == nil || attribute.Name == nil {
			continue
		}
		switch attribute.Name.Value {
		case "target":
			for _, selector := range restrictingSelectors(attribute.TargetSelectors()) {
				parts = append(parts, selector.Name+" = "+strconv.Quote(selector.Value))
			}
		case "when":
			if len(attribute.Arguments) == 1 && attribute.Arguments[0] != nil {
				parts = append(parts, "when "+attribute.Arguments[0].Value.String())
			}
		}
	}
	return parts
}

// SourceExclusion explains why source selection left a top-level statement
// out of the current compilation plan (attributes.md §§ 31, 81): Requires
// renders its #target, the @target selectors of its groups and its own, and and @when conditions,
// Current the plan's target identity and the values of the compile-time
// parameters its @when conditions read.
type SourceExclusion struct {
	Statement ast.Statement
	Requires  []string
	Current   []string
}

// SourceExclusionAt returns the exclusion of the excluded top-level
// statement whose parser-token span contains byte offset in file.
//
// Rules: rules/foundations/attributes.md — §§ 31, 81; rules/tooling/lsp.md — "Hover".
func (a *Analyzer) SourceExclusionAt(file string, offset int) (SourceExclusion, bool) {
	if a == nil || a.sourceSelection == nil {
		return SourceExclusion{}, false
	}
	for _, statement := range a.excludedStatements {
		if selectionStatementToken(statement).File != file {
			continue
		}
		start, end, ok := walk.Span(statement)
		if !ok || offset < start || offset >= end {
			continue
		}
		return SourceExclusion{Statement: statement, Requires: a.variantConditionParts(statement), Current: a.currentSelectionFacts(statement)}, true
	}
	return SourceExclusion{}, false
}

// ActivePlanSelection renders the plan's target identity in selector order
// (attributes.md § 81(1) "active compilation plan").
func (a *Analyzer) ActivePlanSelection() []string {
	if a == nil || a.sourceSelection == nil {
		return nil
	}
	plan := []string{}
	for _, name := range []string{"os", "arch", "cpu", "device", "board"} {
		if value, ok := a.sourceSelection.Target[name]; ok {
			plan = append(plan, name+" = "+strconv.Quote(value))
		}
	}
	return plan
}

// currentSelectionFacts lists the plan facts a statement's selection reads:
// the target identity and every config.<name> its @when conditions name.
// Rules: rules/projects/projects.md — source selection; rules/compiler/compiler_pipeline.md — selected source authority.
func (a *Analyzer) currentSelectionFacts(statement ast.Statement) []string {
	current := a.ActivePlanSelection()
	seen := map[string]bool{}
	for _, attribute := range ast.StatementAttributes(statement) {
		if attribute == nil || attribute.Name == nil || attribute.Name.Value != "when" {
			continue
		}
		walk.Inspect(attribute, func(node any) error {
			member, ok := node.(*ast.MemberExpression)
			if !ok || member.Property == nil {
				return nil
			}
			if object, ok := member.Object.(*ast.Identifier); !ok || object.Value != "config" || seen[member.Property.Value] {
				return nil
			}
			seen[member.Property.Value] = true
			parameter, defined := a.sourceSelection.Parameters[member.Property.Value]
			switch {
			case !defined:
				current = append(current, "config."+member.Property.Value+" is not declared")
			case parameter.Kind == "bool":
				current = append(current, fmt.Sprintf("config.%s = %t", member.Property.Value, parameter.Bool))
			case parameter.Kind == "string":
				current = append(current, "config."+member.Property.Value+" = "+strconv.Quote(parameter.Text))
			default:
				current = append(current, "config."+member.Property.Value+" = "+parameter.Text)
			}
			return nil
		})
	}
	return current
}

// CompileTimeParameterUse is one `config.<name>` read by an `@when`
// condition, with the typed value the active plan gives it. Declared is
// false when the plan's manifest defines no such parameter.
type CompileTimeParameterUse struct {
	Name      string
	Parameter CompileTimeParameter
	Declared  bool
	Token     lexer.Token
}

// CompileTimeParameterAt returns the `config.<name>` reference of an `@when`
// condition at a byte offset of file, in active or excluded source, resolved
// against the plan's typed compile-time parameters.
// Rules: rules/foundations/attributes.md — §§ 27, 28, 81; rules/projects/projects.md — §§ 24, 25.
func (a *Analyzer) CompileTimeParameterAt(file string, offset int) (CompileTimeParameterUse, bool) {
	if a == nil || a.sourceSelection == nil {
		return CompileTimeParameterUse{}, false
	}
	statements := append([]ast.Statement(nil), a.excludedStatements...)
	if a.activeProgram != nil {
		statements = append(statements, a.activeProgram.Statements...)
	}
	var found CompileTimeParameterUse
	ok := false
	for _, statement := range statements {
		if ok {
			break
		}
		walk.Inspect(statement, func(node any) error {
			attribute, isAttribute := node.(*ast.Attribute)
			if ok || !isAttribute || attribute == nil || attribute.Name == nil || attribute.Name.Value != "when" || attribute.Token.File != file {
				return nil
			}
			walk.Inspect(attribute, func(node any) error {
				member, isMember := node.(*ast.MemberExpression)
				if ok || !isMember || member.Property == nil {
					return nil
				}
				object, isIdentifier := member.Object.(*ast.Identifier)
				if !isIdentifier || object.Value != "config" || offset < object.Token.ByteStart || offset >= member.Property.Token.ByteEnd {
					return nil
				}
				parameter, declared := a.sourceSelection.Parameters[member.Property.Value]
				found = CompileTimeParameterUse{Name: member.Property.Value, Parameter: parameter, Declared: declared, Token: member.Property.Token}
				ok = true
				return nil
			})
			return nil
		})
	}
	return found, ok
}
