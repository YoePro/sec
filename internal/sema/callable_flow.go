package sema

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Function values keep their possible bodies through fields, elements,
// payloads, calls and returns. What a value may be is a union of known bodies,
// of positions in the caller's arguments, and of the bindings of the current
// function that are assigned on more than one path.
//
// Rules:
//   - rules/analysis/closure_analysis.md — §§ 16-19, 23-33, 36, 38-43

const (
	// callableFlowLimit bounds the alternatives of one position (§ 42).
	callableFlowLimit = 32
	callableParameter = "$param:"
	callableLocal     = "$local:"
)

// callableFlow is what one function-valued position may hold. Unknown covers
// every alternative the other two do not name.
// Rules: rules/analysis/closure_analysis.md — §§ 18-19, 25.
type callableFlow struct {
	Unknown bool
	Bodies  []CallableBodyID
	Sources []string
}

// callableContents lists what each function-valued position of a value may
// hold. A position that is not covered by an entry, or by an entry above it,
// is not known. Pending marks a value a recursion has not produced yet: it
// adds no alternative.
// Rules: rules/analysis/closure_analysis.md — §§ 26-28, 38, 40.
type callableContents struct {
	Pending bool
	Parts   map[string]callableFlow
}

// unknownCallable is the value nothing is known about.
// Rules: rules/analysis/closure_analysis.md — §§ 19(4), 44.
func unknownCallable() callableContents {
	return callableContents{Parts: map[string]callableFlow{"": {Unknown: true}}}
}

// callableSource names a position of the caller, or a binding, as a whole.
// Rules: rules/analysis/closure_analysis.md — §§ 29(1), 30.
func callableSource(name string) callableContents {
	return callableContents{Parts: map[string]callableFlow{"": {Sources: []string{name}}}}
}

// joinCallableFlow unites two positions, and widens one with too many
// alternatives.
// Rules: rules/analysis/closure_analysis.md — §§ 25, 42-43.
func joinCallableFlow(left, right callableFlow) callableFlow {
	out := callableFlow{Unknown: left.Unknown || right.Unknown}
	out.Bodies = slices.Compact(slices.Sorted(slices.Values(slices.Concat(left.Bodies, right.Bodies))))
	out.Sources = slices.Compact(slices.Sorted(slices.Values(slices.Concat(left.Sources, right.Sources))))
	if len(out.Bodies)+len(out.Sources) > callableFlowLimit {
		return callableFlow{Unknown: true}
	}
	return out
}

// add joins flow into the position at path.
// Rules: rules/analysis/closure_analysis.md — §§ 25-26.
func (contents *callableContents) add(path string, flow callableFlow) {
	if contents.Parts == nil {
		contents.Parts = map[string]callableFlow{}
	}
	contents.Parts[path] = joinCallableFlow(contents.Parts[path], flow)
}

// addAll joins every position of other below path.
// Rules: rules/analysis/closure_analysis.md — §§ 25-26.
func (contents *callableContents) addAll(path string, other callableContents) {
	contents.Pending = contents.Pending || other.Pending
	for key, flow := range other.Parts {
		contents.add(path+key, flow)
	}
}

// part selects what lies at path of a value, and below it. An unknown index
// joins every element.
// Rules: rules/analysis/closure_analysis.md — §§ 26(2), 27(2)-(5), 28.
func (contents callableContents) part(path string) callableContents {
	if path == "" || contents.Pending {
		return contents
	}
	out := callableContents{}
	for key, flow := range contents.Parts {
		if containedPathMatches(path, key) {
			out.add("", flow)
			continue
		}
		for split := 0; split < len(key); split++ {
			if (key[split] == '.' || key[split] == '[') && containedPathMatches(path, key[:split]) {
				out.add(key[split:], flow)
				break
			}
		}
		for split := 0; split < len(path); split++ {
			if path[split] != '.' && path[split] != '[' || !containedPathMatches(path[:split], key) {
				continue
			}
			above := callableFlow{Unknown: flow.Unknown || len(flow.Bodies) != 0}
			for _, source := range flow.Sources {
				above.Sources = append(above.Sources, source+path[split:])
			}
			out.add("", above)
			break
		}
	}
	if len(out.Parts) == 0 {
		return unknownCallable()
	}
	return out
}

// callableContentsOf reads what the function values inside the value of expr
// may be. It resolves no name anew and infers no type.
// Rules: rules/analysis/closure_analysis.md — §§ 16, 21, 23-24, 26-33.
func (a *Analyzer) callableContentsOf(expr ast.Expression) callableContents {
	if known, recorded := a.callableExpressions[expr]; recorded {
		return known
	}
	if identity, resolved := a.resolvedCallableIdentities[expr]; resolved && identity.Targets.IsClosed && !identity.Targets.HasOpenContract {
		return callableContents{Parts: map[string]callableFlow{"": {Bodies: slices.Clone(identity.Targets.KnownTargets)}}}
	}
	if _, constructed := a.resolvedUnionConstructions[expr]; constructed {
		return a.constructedCallables(expr)
	}
	switch expr := expr.(type) {
	case *ast.Identifier:
		return a.boundCallables(expr.Value)
	case *ast.LambdaExpression:
		body := CallableBodyID("callable-body|" + a.callableIdentityKey("lambda", expr.Token))
		return callableContents{Parts: map[string]callableFlow{"": {Bodies: []CallableBodyID{body}}}}
	case *ast.PrefixExpression:
		if expr.Operator == "<-" {
			return a.callableContentsOf(expr.Right)
		}
	case *ast.ConversionExpression:
		return a.callableContentsOf(expr.Value)
	case *ast.CallExpression:
		if operand, converted := a.borrowKeepingConversion(expr); converted {
			return a.callableContentsOf(operand)
		}
	case *ast.MemberExpression:
		if expr.Property != nil && storedField(a.expressionTypes[expr.Object], expr.Property.Value) {
			return a.callableContentsOf(expr.Object).part("." + expr.Property.Value)
		}
	case *ast.IndexExpression:
		if a.expressionTypes[expr.Left].Kind != ArrayType || arrayShapeOf(a.expressionTypes[expr.Left]) != ArrayShapeFixed {
			return unknownCallable()
		}
		index := "*"
		if value, constant := a.integerConstantValue(expr.Index); constant {
			index = value.String()
		}
		return a.callableContentsOf(expr.Left).part("[" + index + "]")
	case *ast.StructLiteral:
		return a.structCallables(expr)
	case *ast.ArrayLiteral:
		contents := callableContents{Parts: map[string]callableFlow{}}
		for index, element := range expr.Elements {
			if _, spread := element.(*ast.SpreadExpression); spread {
				return unknownCallable()
			}
			contents.addAll("["+strconv.Itoa(index)+"]", a.callableContentsOf(element))
		}
		return contents
	case *ast.OkExpression:
		return a.payloadCallables(".Ok", expr.Value)
	case *ast.ErrExpression:
		return a.payloadCallables(".Err", expr.Value)
	}
	return unknownCallable()
}

// storedField reports a field the aggregate type stores itself; a property
// computes its value.
// Rules: rules/declarations/properties.md — § 4; rules/analysis/closure_analysis.md — § 26.
func storedField(typ Type, name string) bool {
	if typ.Kind != StructType {
		return false
	}
	_, found := lookupStructField(typ, name)
	return found
}

// payloadCallables places the callables of a payload under its variant.
// Rules: rules/analysis/closure_analysis.md — § 28.
func (a *Analyzer) payloadCallables(variant string, value ast.Expression) callableContents {
	contents := callableContents{Parts: map[string]callableFlow{}}
	if value != nil && a.holdsCallable(value) {
		contents.addAll(variant, a.callableContentsOf(value))
	}
	return contents
}

// constructedCallables reads the payload of a constructed Option or union.
// Rules: rules/analysis/closure_analysis.md — § 28; rules/declarations/unions.md — § 5.
func (a *Analyzer) constructedCallables(expr ast.Expression) callableContents {
	plan := a.resolvedUnionConstructions[expr]
	contents := callableContents{Parts: map[string]callableFlow{}}
	for _, operand := range plan.PayloadPreparation {
		path := "." + plan.VariantName
		if plan.Kind == ResolvedUnionVariantFields {
			path += "." + operand.FieldName
		}
		switch {
		case operand.Defaulted || operand.Source == nil:
			contents.add(path, callableFlow{Unknown: true})
		case a.holdsCallable(operand.Source):
			contents.addAll(path, a.callableContentsOf(operand.Source))
		}
	}
	return contents
}

// structCallables reads the fields of a struct literal. A field the literal
// leaves to its default is not known.
// Rules: rules/analysis/closure_analysis.md — § 26.
func (a *Analyzer) structCallables(expr *ast.StructLiteral) callableContents {
	contents := callableContents{Parts: map[string]callableFlow{}}
	written := map[string]bool{}
	for _, field := range expr.Fields {
		if field == nil || field.Spread || field.Name == nil || field.Value == nil {
			return unknownCallable()
		}
		written[field.Name.Value] = true
		if a.holdsCallable(field.Value) {
			contents.addAll("."+field.Name.Value, a.callableContentsOf(field.Value))
		}
	}
	for _, field := range a.expressionTypes[expr].Fields {
		if !written[field.Name] && typeHoldsCallable(field.Type) {
			contents.add("."+field.Name, callableFlow{Unknown: true})
		}
	}
	return contents
}

// typeHoldsCallable reports a type with a function value in it; a type
// parameter may be one.
// Rules: rules/analysis/closure_analysis.md — §§ 26-28, 58.
func typeHoldsCallable(typ Type) bool {
	return typeContainsFunction(typ, map[string]bool{}) || typeContainsGeneric(typ, map[string]bool{})
}

// holdsCallable reports whether the value of expr can hold a function value.
// An expression without a recorded type may.
// Rules: rules/analysis/closure_analysis.md — §§ 26-28.
func (a *Analyzer) holdsCallable(expr ast.Expression) bool {
	typ, known := a.expressionTypes[expr]
	return !known || typeHoldsCallable(typ)
}

// boundCallables reads what a binding holds. A parameter nothing changes is
// what the caller passed; a binding assigned on several paths, or in parts, is
// the union of everything the function stores in it.
// Rules: rules/analysis/closure_analysis.md — §§ 23-26, 29, 39.
func (a *Analyzer) boundCallables(name string) callableContents {
	symbol, found := a.symbols.lookup(name)
	if !found || !symbol.Local || symbol.Volatile || symbol.Type.Kind == ReferenceType {
		return unknownCallable()
	}
	fixed := !symbol.Mutable || symbol.keepsCallables || a.currentStableBindings[name]
	if symbol.Mutable && a.callableReceivers[name] && symbol.Type.Kind != FunctionType {
		return unknownCallable()
	}
	if symbol.callables != nil && (fixed || a.callableWrites.straight(symbol) && !a.loopWrittenNames[name]) {
		return *symbol.callables
	}
	if symbol.Parameter && fixed {
		for index, parameter := range a.currentFunctionMetadata.Parameters {
			if parameter.Name == name && !parameter.Variadic && sourceTokenLocation(parameter.Token) == sourceTokenLocation(symbol.Token) {
				return callableSource(callableParameter + strconv.Itoa(index))
			}
		}
	}
	if a.callableWrites.tracks(name) && !symbol.Parameter {
		return callableSource(callableLocal + name)
	}
	return unknownCallable()
}

// callableWriteLog collects everything the current function stores in the
// bindings it only ever assigns directly. expected counts the assignments in
// the source, so a store the analysis did not see leaves the binding unknown.
// Rules: rules/analysis/closure_analysis.md — §§ 19(4), 23, 38-39.
type callableWriteLog struct {
	expected map[string]int
	partial  map[string]bool
	seen     map[string]map[sourceTokenKey]bool
	nested   map[string]bool // stored in a block that has ended, on a path not joined here
	depth    map[string]int  // the block of the latest store
	stored   map[string]callableContents
}

// tracks reports a binding whose every change is a direct assignment.
// Rules: rules/analysis/closure_analysis.md — § 23.
func (log *callableWriteLog) tracks(name string) bool {
	if log == nil {
		return false
	}
	_, tracked := log.expected[name]
	return tracked
}

// straight reports that the binding was only assigned as a whole and on the
// path that reaches the current point, so it holds its last value.
// Rules: rules/analysis/closure_analysis.md — § 23(3)-(4).
func (log *callableWriteLog) straight(symbol Symbol) bool {
	return log.tracks(symbol.Name) && !log.partial[symbol.Name] && !log.nested[symbol.Name]
}

// leaveBlock forgets the exact value of every outer binding stored in the
// block that ends: the path around the block did not store it.
// Rules: rules/analysis/closure_analysis.md — §§ 25, 38.
func (log *callableWriteLog) leaveBlock(depth int) {
	if log == nil {
		return
	}
	for name, stored := range log.depth {
		if stored >= depth {
			log.nested[name], log.depth[name] = true, depth-1
		}
	}
}

// newCallableWriteLog finds the bindings of function that are only assigned
// directly, and counts their assignments.
// Rules: rules/analysis/closure_analysis.md — §§ 23, 26, 39.
func (a *Analyzer) newCallableWriteLog(function *ast.FunctionDeclaration) *callableWriteLog {
	log := &callableWriteLog{expected: map[string]int{}, partial: map[string]bool{}, seen: map[string]map[sourceTokenKey]bool{},
		nested: map[string]bool{}, depth: map[string]int{}, stored: map[string]callableContents{}}
	if function == nil || function.Body == nil {
		return log
	}
	for name := range versionTrackedBindingsOf(function) {
		log.expected[name] = 0
	}
	for name := range a.implicitlyBorrowedNames(function) {
		delete(log.expected, name)
	}
	for name := range a.callableReceivers {
		delete(log.expected, name)
	}
	walkASTValue(reflect.ValueOf(function.Body), func(node any) {
		switch node := node.(type) {
		case *ast.LetStatement:
			if node != nil && node.Name != nil && log.tracks(node.Name.Value) {
				log.expected[node.Name.Value]++
			}
		case *ast.AssignmentStatement:
			if node == nil {
				return
			}
			if root, ok := expressionRootName(node.Target); ok && log.tracks(root) {
				log.expected[root]++
				if _, whole := node.Target.(*ast.Identifier); !whole {
					log.partial[root] = true
				}
			}
		}
	})
	return log
}

// methodReceivers names the bindings of function a declared method is called
// on: the method may store in the fields of its receiver.
// Rules: rules/declarations/impl.md — § 8; rules/analysis/closure_analysis.md — § 19(4).
func (a *Analyzer) methodReceivers(function *ast.FunctionDeclaration) map[string]bool {
	receivers := map[string]bool{}
	if function == nil || function.Body == nil {
		return receivers
	}
	walkASTValue(reflect.ValueOf(function.Body), func(node any) {
		call, ok := node.(*ast.CallExpression)
		if !ok || call == nil {
			return
		}
		member, ok := call.Callee.(*ast.MemberExpression)
		if !ok || member == nil || member.Property == nil || !a.namesDeclaredMethod(member.Property.Value) {
			return
		}
		if root, named := expressionRootName(member.Object); named {
			receivers[root] = true
		}
	})
	return receivers
}

// namesDeclaredMethod reports whether some type declares a method called name.
// Rules: rules/declarations/impl.md — § 8.
func (a *Analyzer) namesDeclaredMethod(name string) bool {
	if a.declaredMethodNames == nil {
		a.declaredMethodNames = map[string]bool{}
		for key := range a.functions {
			if dot := strings.LastIndex(key, "."); dot >= 0 {
				a.declaredMethodNames[key[dot+1:]] = true
			}
		}
		for _, typ := range a.types {
			for _, method := range typ.InterfaceMethods {
				a.declaredMethodNames[method.Name[strings.LastIndex(method.Name, ".")+1:]] = true
			}
		}
	}
	return a.declaredMethodNames[name]
}

// changesCapture reports whether the body of a closure may change its own copy
// of the captured binding name. A closure inside the body counts, and so does
// a method called on the binding.
// Rules: rules/declarations/lambda-functions.md — § 18; rules/analysis/closure_analysis.md — §§ 12, 19(4).
func (a *Analyzer) changesCapture(body *ast.BlockStatement, name string) bool {
	changed := false
	roots := func(expr ast.Expression) {
		root, named := expressionRootName(expr)
		changed = changed || named && root == name
	}
	walkASTValue(reflect.ValueOf(body), func(node any) {
		switch node := node.(type) {
		case *ast.AssignmentStatement:
			if node != nil {
				roots(node.Target)
			}
		case *ast.RefExpression:
			if node != nil && node.Mutable {
				roots(node.Value)
			}
		case *ast.CallExpression:
			if node == nil {
				return
			}
			if member, ok := node.Callee.(*ast.MemberExpression); ok && member != nil && member.Property != nil && a.namesDeclaredMethod(member.Property.Value) {
				roots(member.Object)
			}
			for _, argument := range node.Arguments {
				if _, whole := argument.(*ast.Identifier); !whole {
					roots(argument)
				}
			}
		case *ast.LambdaExpression, *ast.SpawnExpression:
			walkASTValue(reflect.ValueOf(node), func(inner any) {
				if identifier, ok := inner.(*ast.Identifier); ok && identifier != nil && identifier.Value == name {
					changed = true
				}
			})
		}
	})
	return changed
}

// bindCallables keeps what a binding is initialized with, or assigned as a
// whole.
// Rules: rules/analysis/closure_analysis.md — §§ 23-24.
func (a *Analyzer) bindCallables(name string, value ast.Expression) {
	symbol, found := a.symbols.lookup(name)
	if !found || !symbol.Local {
		return
	}
	if !typeHoldsCallable(symbol.Type) {
		symbol.callables = nil
		a.symbols.set(name, symbol)
		return
	}
	contents := a.callableContentsOf(value)
	symbol.callables = &contents
	a.symbols.set(name, symbol)
	a.logCallableWrite(symbol, "", expressionToken(value), contents)
}

// storeCallables keeps what an assignment puts in a part of a binding.
// Rules: rules/analysis/closure_analysis.md — §§ 26(3)-(5), 27(3)-(4).
func (a *Analyzer) storeCallables(statement *ast.AssignmentStatement) {
	if _, whole := statement.Target.(*ast.Identifier); whole {
		return
	}
	root, path, known := a.aggregateAccessPath(statement.Target)
	if !known {
		return
	}
	symbol, found := a.symbols.lookup(root)
	if !found || !symbol.Local || !a.callableWrites.tracks(root) {
		return
	}
	contents := callableContents{Parts: map[string]callableFlow{}}
	switch {
	case !a.storedPlace(statement.Target):
		// A setter stores wherever its body says.
		path, contents = "", unknownCallable()
	case a.holdsCallable(statement.Value):
		contents = a.callableContentsOf(statement.Value)
	}
	a.logCallableWrite(symbol, path, expressionToken(statement.Value), contents)
}

// storedPlace reports a target made of stored fields and array elements only.
// Rules: rules/declarations/properties.md — §§ 4, 15; rules/analysis/closure_analysis.md — § 26(2).
func (a *Analyzer) storedPlace(target ast.Expression) bool {
	switch target := target.(type) {
	case *ast.Identifier:
		return true
	case *ast.MemberExpression:
		return target.Property != nil && storedField(a.expressionTypes[target.Object], target.Property.Value) && a.storedPlace(target.Object)
	case *ast.IndexExpression:
		typ := a.expressionTypes[target.Left]
		return typ.Kind == ArrayType && arrayShapeOf(typ) == ArrayShapeFixed && a.storedPlace(target.Left)
	}
	return false
}

// logCallableWrite joins one store into everything the binding may hold.
// Rules: rules/analysis/closure_analysis.md — §§ 25, 38-39.
func (a *Analyzer) logCallableWrite(symbol Symbol, path string, source lexer.Token, contents callableContents) {
	log := a.callableWrites
	if !log.tracks(symbol.Name) {
		return
	}
	if path == "" {
		delete(log.nested, symbol.Name)
	}
	log.depth[symbol.Name] = a.scopeDepth
	if log.seen[symbol.Name] == nil {
		log.seen[symbol.Name] = map[sourceTokenKey]bool{}
	}
	log.seen[symbol.Name][sourceTokenLocation(source)] = true
	stored := log.stored[symbol.Name]
	stored.addAll(path, contents)
	log.stored[symbol.Name] = stored
}

// resolveLocalCallables replaces the bindings of the current function in
// contents by everything the function stores in them. It runs when the whole
// body has been seen.
// Rules: rules/analysis/closure_analysis.md — §§ 38-39, 42.
func (a *Analyzer) resolveLocalCallables(contents callableContents) callableContents {
	out := callableContents{Pending: contents.Pending}
	if contents.Parts != nil {
		out.Parts = map[string]callableFlow{}
	}
	type step struct{ path, source string }
	visited := map[step]bool{}
	var resolve func(path string, flow callableFlow)
	resolve = func(path string, flow callableFlow) {
		kept := callableFlow{Unknown: flow.Unknown, Bodies: flow.Bodies}
		for _, source := range flow.Sources {
			if !strings.HasPrefix(source, callableLocal) {
				kept.Sources = append(kept.Sources, source)
				continue
			}
			if at := (step{path, source}); visited[at] {
				continue
			} else {
				visited[at] = true
			}
			name := strings.TrimPrefix(source, callableLocal)
			below := ""
			if cut := strings.IndexAny(name, ".["); cut >= 0 {
				name, below = name[:cut], name[cut:]
			}
			if a.callableWrites.tracks(name) && a.callableWrites.stored[name].Pending {
				out.Pending = true
				continue
			}
			if len(visited) > callableFlowLimit*callableFlowLimit || !a.callableWrites.complete(name) {
				kept.Unknown = true
				continue
			}
			stored := a.callableWrites.stored[name].part(below)
			for _, key := range slices.Sorted(maps.Keys(stored.Parts)) {
				resolve(path+key, stored.Parts[key])
			}
		}
		out.add(path, kept)
	}
	for _, path := range slices.Sorted(maps.Keys(contents.Parts)) {
		resolve(path, contents.Parts[path])
	}
	return out
}

// complete reports that the analysis saw every store in the binding.
// Rules: rules/analysis/closure_analysis.md — § 19(4).
func (log *callableWriteLog) complete(name string) bool {
	return log.tracks(name) && log.expected[name] != 0 && len(log.seen[name]) == log.expected[name]
}
