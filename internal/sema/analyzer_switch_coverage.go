package sema

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

type switchCoverageTracker struct {
	subjectType  Type
	values       map[string]lexer.Token
	ranges       []switchConstRange
	boolValues   map[bool]lexer.Token
	stringValues map[string]lexer.Token
	// enumValues is keyed by canonical integer/string value class, not declaration name.
	enumValues map[string]lexer.Token
}

type switchConstRange struct {
	min          *big.Int
	minExclusive bool
	max          *big.Int
	maxExclusive bool
	token        lexer.Token
	relational   bool
}

func newSwitchCoverageTracker() *switchCoverageTracker {
	return &switchCoverageTracker{
		values:       map[string]lexer.Token{},
		boolValues:   map[bool]lexer.Token{},
		stringValues: map[string]lexer.Token{},
		enumValues:   map[string]lexer.Token{},
	}
}

// reportSwitchCoverage retains the covering source item and actionable help.
// Fully covered non-duplicate items use mandatory S3001; equivalent compile-time
// values retain the published mandatory duplicate-constant identity S1015.
// Rules: rules/control-flow/flowcontrol_switch.md §§20-22,34;
// rules/tooling/diagnostics.md §21(4)-(6).
func (a *Analyzer) reportSwitchCoverage(token, previous lexer.Token, id, format string, args ...any) {
	label := "earlier covering case"
	help := "The earlier case already covers this item. Remove it or change the cases so the later item has reachable values."
	if id == diagnostics.DuplicateSwitchCase {
		label = "earlier equivalent case"
		help = "Remove the duplicate case or combine its body with the first case for this value."
	}
	endLine, endColumn := token.EndPosition()
	a.appendError(Error{ID: id, Severity: diagnostics.SeverityError, Message: fmt.Sprintf(format, args...), Help: help,
		File: token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn,
		PreviousFile: previous.File, PreviousLine: previous.Line, PreviousColumn: previous.Column, RelatedLabel: label})
}

// analyzeSwitchRangeCase validates compatible ordered bounds. Primitive float
// bounds supply the same contextual scalar type as ordinary switch case values,
// so negative literals retain float32/target-float identity rather than acquiring
// the default literal format during their unary operation.
// Rules: rules/control-flow/flowcontrol_switch.md — §8;
// rules/types/types.md — numeric literals and contextual typing.
func (a *Analyzer) analyzeSwitchRangeCase(item *ast.SwitchRangeCase, subjectType Type) {
	if !isOrderedSwitchType(subjectType) {
		a.addErrorAtToken(item.Token, "switch range requires ordered subject type")
		return
	}
	if item.Range == nil {
		return
	}
	if item.Range.Start != nil {
		startType, _ := a.inferSwitchRangeBound(item.Range.Start, subjectType)
		if startType.Kind != InvalidType && !canRangeBoundType(subjectType, startType, item.Range.Start) {
			a.addErrorAtToken(expressionToken(item.Range.Start), "switch range must be compatible with subject type %s, got %s", typeDisplayName(subjectType), typeDisplayName(startType))
		}
	}
	if item.Range.End != nil {
		endType, _ := a.inferSwitchRangeBound(item.Range.End, subjectType)
		if endType.Kind != InvalidType && !canRangeBoundType(subjectType, endType, item.Range.End) {
			a.addErrorAtToken(expressionToken(item.Range.End), "switch range must be compatible with subject type %s, got %s", typeDisplayName(subjectType), typeDisplayName(endType))
		}
	}
}

// checkSwitchValueCoverage rejects duplicate bool, string, integer, and
// nominal enum value classes, normalizing declared aliases to their shared
// runtime value class and retaining the first equivalent case as provenance.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §20 "Duplicate compile-time values"
//   - rules/declarations/enums.md — §7 "Value aliases"
func (a *Analyzer) checkSwitchValueCoverage(expr ast.Expression, tracker *switchCoverageTracker) {
	if tracker == nil {
		return
	}
	if literal, ok := expr.(*ast.BooleanLiteral); ok && tracker.subjectType.Kind == BoolType {
		if previous, exists := tracker.boolValues[literal.Value]; exists {
			a.reportSwitchCoverage(expressionToken(expr), previous, diagnostics.DuplicateSwitchCase, "duplicate switch case value %t", literal.Value)
			return
		}
		tracker.boolValues[literal.Value] = expressionToken(expr)
		return
	}
	if tracker.subjectType.Kind == StringType {
		// Coverage consumes the existing resolved equality relation and shared
		// constant value; calls/getters are not executed to infer case identity.
		// Rules: flowcontrol_switch.md — §§20,25;
		// rules/compiler/compile_time_evaluation.md — semantic constant facts.
		typ, resolved := a.ResolvedTypeOf(expr)
		if !resolved || !canCompareEquality(tracker.subjectType, typ) {
			return
		}
		value, outcome := a.semanticCompileTimeConstant(expr)
		if outcome != compileTimeEvaluated || value.Kind != StringType {
			return
		}
		if previous, exists := tracker.stringValues[value.String]; exists {
			a.reportSwitchCoverage(expressionToken(expr), previous, diagnostics.DuplicateSwitchCase, "duplicate switch case value %q", value.String)
			return
		}
		tracker.stringValues[value.String] = expressionToken(expr)
		return
	}
	if _, key, ok := a.switchEnumCaseVariant(expr, tracker.subjectType); ok {
		if previous, exists := tracker.enumValues[key]; exists {
			a.reportSwitchCoverage(expressionToken(expr), previous, diagnostics.DuplicateSwitchCase, "duplicate switch case enum underlying value")
			return
		}
		tracker.enumValues[key] = expressionToken(expr)
		return
	}
	value, ok := a.switchCaseConstant(expr, tracker.subjectType)
	if !ok {
		return
	}
	key := value.String()
	display := key
	if _, plain := expr.(*ast.IntegerLiteral); !plain {
		display = expr.String() // keep the unit or named conversion visible
	}
	if previous, exists := tracker.values[key]; exists {
		a.reportSwitchCoverage(expressionToken(expr), previous, diagnostics.DuplicateSwitchCase, "duplicate switch case value %s", display)
		return
	}
	for _, previous := range tracker.ranges {
		if previous.contains(value) {
			a.reportSwitchCoverage(expressionToken(expr), previous.token, diagnostics.UnreachableArm, "switch case value %s is already covered by previous case", display)
			return
		}
	}
	tracker.values[key] = expressionToken(expr)
}

// switchEnumCaseVariant resolves a type-qualified enum member to its canonical
// integer/string value-class key for switch coverage.
//
// Rules:
//   - rules/declarations/enums.md — §7 "Value aliases"
//   - rules/declarations/enums.md — §15 "switch"
func (a *Analyzer) switchEnumCaseVariant(expr ast.Expression, subjectType Type) (string, string, bool) {
	if subjectType.Kind != EnumType {
		return "", "", false
	}
	member, ok := expr.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return "", "", false
	}
	// MD-016: `TensorLayout[Rank].Variant` names its rank-specific enum
	// through an indexed owner (shaped-types.md § 7.1).
	if layout, resolved := a.expressionTypes[member]; resolved && layout.Name == "TensorLayout" && layout.Kind == EnumType {
		if !sameConcreteType(subjectType, layout) {
			return "", "", false
		}
		key, ok := enumValueClassKey(layout.EnumConsts[member.Property.Value])
		return member.Property.Value, key, ok
	}
	owner := member.Object
	if indexed, ok := owner.(*ast.IndexExpression); ok && len(member.OwnerGenericArguments) > 0 {
		owner = indexed.Left
	}
	typeName, ok := typePathFromExpression(owner)
	if !ok {
		return "", "", false
	}
	typeName = a.resolveTypeName(typeName)
	typ, ok := a.types[typeName]
	if ok && len(member.OwnerGenericArguments) > 0 {
		// `Mode[string].A` names a member of one concrete enum, whose type
		// the case expression already carries (enums.md "Generic enums").
		typ, ok = a.expressionTypes[member]
	}
	if !ok || typ.Kind != EnumType || !sameConcreteType(subjectType, typ) {
		return "", "", false
	}
	value, ok := typ.EnumConsts[member.Property.Value]
	key, ok := enumValueClassKey(value)
	if !ok {
		return "", "", false
	}
	return member.Property.Value, key, true
}

func (a *Analyzer) warnIncompleteEnumSwitch(stmt *ast.SwitchStatement, tracker *switchCoverageTracker) {
	if stmt == nil || tracker == nil || tracker.subjectType.Kind != EnumType {
		return
	}
	if tracker.subjectType.BitWidth > 0 {
		return
	}
	missing := []string{}
	seenValues := map[string]bool{}
	for _, name := range tracker.subjectType.EnumValues {
		value, ok := tracker.subjectType.EnumConsts[name]
		if !ok {
			continue
		}
		key, ok := enumValueClassKey(value)
		if !ok || seenValues[key] {
			continue
		}
		seenValues[key] = true
		if _, covered := tracker.enumValues[key]; !covered {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return
	}
	a.addWarningAtTokenWithMetadata(
		expressionToken(stmt.Subject),
		diagnostics.IncompleteEnumSwitch,
		"Handle the missing values, add default, or use match when exhaustive variant handling is required.",
		"switch over %s omits known values: %s",
		typeDisplayName(tracker.subjectType),
		strings.Join(missing, ", "),
	)
}

func (t *switchCoverageTracker) isExhaustive() bool {
	if t == nil {
		return false
	}
	if t.subjectType.Kind == BoolType {
		return len(t.boolValues) == 2
	}
	if isIntegerType(t.subjectType) {
		return t.coversIntegers()
	}
	if t.subjectType.Kind != EnumType || t.subjectType.BitWidth > 0 {
		return false
	}
	classes := map[string]bool{}
	for _, value := range t.subjectType.EnumConsts {
		if key, ok := enumValueClassKey(value); ok {
			classes[key] = true
		}
	}
	return len(classes) > 0 && len(t.enumValues) == len(classes)
}

// coversIntegers reports whether the constant cases together admit every value
// of an integer subject. The width of int and uint depends on the target, so
// only a case without an upper (for int also a lower) bound reaches that end.
// Rules: rules/control-flow/flowcontrol_switch.md — §§ 22-23, 32.
func (t *switchCoverageTracker) coversIntegers() bool {
	minimum, maximum, known := integerTypeInterval(t.subjectType)
	if known && isTargetSizedInteger(t.subjectType) {
		if t.subjectType.MaxInteger.Cmp(maximum) == 0 {
			maximum = nil
		}
		if t.subjectType.Kind == IntType && t.subjectType.MinInteger.Cmp(minimum) == 0 {
			minimum = nil
		}
	}
	one := big.NewInt(1)
	covered := make([]switchConstRange, 0, len(t.ranges)+len(t.values))
	for _, item := range t.ranges {
		if item.min != nil && item.minExclusive {
			item.min = new(big.Int).Add(item.min, one)
		}
		if item.max != nil && item.maxExclusive {
			item.max = new(big.Int).Sub(item.max, one)
		}
		covered = append(covered, item)
	}
	for key := range t.values {
		if value, ok := new(big.Int).SetString(key, 10); ok {
			covered = append(covered, switchConstRange{min: value, max: value})
		}
	}
	slices.SortFunc(covered, func(left, right switchConstRange) int {
		switch {
		case left.min == nil && right.min == nil:
			return 0
		case left.min == nil:
			return -1
		case right.min == nil:
			return 1
		}
		return left.min.Cmp(right.min)
	})
	// next is the least value no earlier case admits; nil before the first one.
	next := minimum
	for index, item := range covered {
		if item.min != nil && (next == nil || item.min.Cmp(next) > 0) {
			return false
		}
		if item.max == nil {
			return true
		}
		if after := new(big.Int).Add(item.max, one); index == 0 && next == nil || after.Cmp(next) > 0 {
			next = after
		}
		if maximum != nil && next.Cmp(maximum) > 0 {
			return true
		}
	}
	return false
}

// checkSwitchRangeCoverage distinguishes full coverage from forbidden partial
// range overlap, retaining the earlier item as the unreachable proof witness.
// Rules: rules/control-flow/flowcontrol_switch.md §§21-22,34.
func (a *Analyzer) checkSwitchRangeCoverage(expr *ast.RangeExpression, tracker *switchCoverageTracker) {
	if tracker == nil || expr == nil {
		return
	}
	current, ok := a.switchConstRangeFromExpression(expr, tracker.subjectType)
	if !ok {
		return
	}
	for _, previous := range tracker.ranges {
		if current.coveredBy(previous) {
			a.reportSwitchCoverage(expr.Token, previous.token, diagnostics.UnreachableArm, "unreachable switch case; previous case already covers this condition")
			return
		}
		if !previous.relational && current.overlaps(previous) {
			a.addErrorAtToken(expr.Token, "switch case range overlaps previous case")
			return
		}
	}
	for key, previous := range tracker.values {
		value, ok := new(big.Int).SetString(key, 10)
		if ok && current.contains(value) {
			singleton := switchConstRange{min: value, max: value}
			if current.coveredBy(singleton) {
				a.reportSwitchCoverage(expr.Token, previous, diagnostics.UnreachableArm, "unreachable switch case; previous case already covers this condition")
			} else {
				a.addErrorAtToken(expr.Token, "switch case range overlaps previous case")
			}
			return
		}
	}
	tracker.ranges = append(tracker.ranges, current)
}

// checkSwitchRelationalCoverage reports only fully covered relational items;
// a finite earlier range cannot hide a later unbounded relation by mere overlap.
// Rules: rules/control-flow/flowcontrol_switch.md §§22-23,34.
func (a *Analyzer) checkSwitchRelationalCoverage(item *ast.SwitchRelationalCase, tracker *switchCoverageTracker) {
	if tracker == nil || item == nil {
		return
	}
	current, ok := a.switchConstRangeFromRelationalCase(item, tracker.subjectType)
	if !ok {
		return
	}
	for _, previous := range tracker.ranges {
		if current.coveredBy(previous) {
			a.reportSwitchCoverage(item.Token, previous.token, diagnostics.UnreachableArm, "unreachable switch case; previous case already covers this condition")
			return
		}
	}
	tracker.ranges = append(tracker.ranges, current)
}

func (a *Analyzer) switchConstRangeFromExpression(expr *ast.RangeExpression, subject Type) (switchConstRange, bool) {
	out := switchConstRange{token: expr.Token, maxExclusive: expr.Exclusive}
	if expr.Start != nil {
		value, ok := a.switchCaseConstant(expr.Start, subject)
		if !ok {
			return switchConstRange{}, false
		}
		out.min = value
	}
	if expr.End != nil {
		value, ok := a.switchCaseConstant(expr.End, subject)
		if !ok {
			return switchConstRange{}, false
		}
		out.max = value
	}
	out.normalizeBounds()
	return out, true
}

func (a *Analyzer) switchConstRangeFromRelationalCase(item *ast.SwitchRelationalCase, subject Type) (switchConstRange, bool) {
	value, ok := a.switchCaseConstant(item.Value, subject)
	if !ok {
		return switchConstRange{}, false
	}
	out := switchConstRange{token: item.Token, relational: true}
	switch item.Operator {
	case "<":
		out.max = value
		out.maxExclusive = true
	case "<=":
		out.max = value
	case ">":
		out.min = value
		out.minExclusive = true
	case ">=":
		out.min = value
	default:
		return switchConstRange{}, false
	}
	return out, true
}

func (r switchConstRange) contains(value *big.Int) bool {
	if r.min != nil {
		cmp := value.Cmp(r.min)
		if cmp < 0 || (cmp == 0 && r.minExclusive) {
			return false
		}
	}
	if r.max != nil {
		cmp := value.Cmp(r.max)
		if cmp > 0 || (cmp == 0 && r.maxExclusive) {
			return false
		}
	}
	return true
}

func (r switchConstRange) overlaps(other switchConstRange) bool {
	if r.max != nil && other.min != nil {
		cmp := r.max.Cmp(other.min)
		if cmp < 0 || (cmp == 0 && (r.maxExclusive || other.minExclusive)) {
			return false
		}
	}
	if other.max != nil && r.min != nil {
		cmp := other.max.Cmp(r.min)
		if cmp < 0 || (cmp == 0 && (other.maxExclusive || r.minExclusive)) {
			return false
		}
	}
	return true
}

func (r *switchConstRange) normalizeBounds() {
	if r == nil || r.min == nil || r.max == nil || r.min.Cmp(r.max) <= 0 {
		return
	}
	r.min, r.max = r.max, r.min
	r.minExclusive, r.maxExclusive = r.maxExclusive, r.minExclusive
}

func (r switchConstRange) coveredBy(other switchConstRange) bool {
	return lowerBoundCovers(other, r) && upperBoundCovers(other, r)
}

func lowerBoundCovers(outer switchConstRange, inner switchConstRange) bool {
	if outer.min == nil {
		return true
	}
	if inner.min == nil {
		return false
	}
	cmp := outer.min.Cmp(inner.min)
	if cmp < 0 {
		return true
	}
	if cmp > 0 {
		return false
	}
	return !outer.minExclusive || inner.minExclusive
}

func upperBoundCovers(outer switchConstRange, inner switchConstRange) bool {
	if outer.max == nil {
		return true
	}
	if inner.max == nil {
		return false
	}
	cmp := outer.max.Cmp(inner.max)
	if cmp > 0 {
		return true
	}
	if cmp < 0 {
		return false
	}
	return !outer.maxExclusive || inner.maxExclusive
}

// switchCaseConstant returns the compile-time integer coordinate of a switch
// case value in the subject's own representation, so duplicate and overlap
// checks compare like with like: a plain integer literal, a quantity literal
// whose unit is exactly the subject's unit, or an explicit conversion of such
// a value into the subject's named semantic type. A compatible but different
// unit (for example km against m) is left unproven rather than compared by
// raw coefficient.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §§ 20–21, § 26 "Named semantic types and units"
func (a *Analyzer) switchCaseConstant(expr ast.Expression, subject Type) (*big.Int, bool) {
	switch value := expr.(type) {
	case *ast.QuantityLiteral:
		typ, typed := a.expressionTypes[expr]
		if !typed || subject.Unit == "" || typ.Unit != subject.Unit {
			return nil, false
		}
		return constantIntegerValue(value.Value)
	case *ast.PrefixExpression:
		if value.Operator != "-" {
			break
		}
		if _, quantity := value.Right.(*ast.QuantityLiteral); !quantity {
			break
		}
		inner, ok := a.switchCaseConstant(value.Right, subject)
		if !ok {
			return nil, false
		}
		return new(big.Int).Neg(inner), true
	case *ast.CallExpression:
		if len(value.Arguments) != 1 || !subject.Named {
			return nil, false
		}
		typ, typed := a.expressionTypes[expr]
		if !typed || !sameConcreteType(typ, subject) {
			return nil, false
		}
		callee, isIdentifier := value.Callee.(*ast.Identifier)
		if !isIdentifier {
			return nil, false
		}
		if _, isType := a.types[a.resolveTypeName(callee.Value)]; !isType {
			return nil, false
		}
		// The converted operand is compared in the subject's carrier,
		// keeping its unit.
		carrier := subject
		carrier.Named = false
		return a.switchCaseConstant(value.Arguments[0], carrier)
	}
	if subject.Unit != "" {
		return nil, false
	}
	return constantIntegerValue(expr)
}
