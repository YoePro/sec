package sema

import (
	"reflect"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Non-lexical borrow liveness for reference holders (MD-061 § 4): locals of a
// reference, slice or view type, and aggregates of them that run no code when
// their scope ends.
//
// A borrow lives until its holder's last required use on every path, not
// until the end of the enclosing block. After each statement the analyzer
// ends the borrows of a local holder that can no longer be used. The rule is
// conservative: a holder stays live when it is named in
// any later statement of the current or an enclosing block, anywhere in an
// enclosing loop it was declared outside of (the backedge), inside any defer
// body or lambda of the function, or when another live local carries the same
// reference origin without its own borrow record (a derived reference the
// analysis cannot see). An aggregate with cleanup uses its references when its
// scope ends and keeps lexical borrows, like a closure that captures by
// reference.
//
// Rules:
//   - rules/memory/borrowing.md — § 8.1 "Compiler-derived liveness"
//   - rules/corrections/applied/md015-md061-duration-reborrow-correction-20261015.md — § 4

type statementFrame struct {
	block *ast.BlockStatement
	index int
	depth int
}

var (
	lexerTokenType     = reflect.TypeOf(lexer.Token{})
	identifierNodeType = reflect.TypeOf(&ast.Identifier{})
	deferNodeType      = reflect.TypeOf(&ast.DeferStatement{})
	lambdaNodeType     = reflect.TypeOf(&ast.LambdaExpression{})
	memberNodeType     = reflect.TypeOf(&ast.MemberExpression{})
	fieldInitNodeType  = reflect.TypeOf(&ast.StructLiteralField{})
)

// identifierUse is the set of identifier names an AST subtree mentions, and
// the names it mentions inside a defer body or lambda.
type identifierUse struct {
	names    map[string]bool
	deferred map[string]bool
	// captured names are taken by value into a closure, whose holder borrows
	// what they refer to in its own right.
	captured map[string]bool
}

func (a *Analyzer) identifierUseOf(node any) identifierUse {
	if node == nil {
		return identifierUse{}
	}
	if a.identifierUses == nil {
		a.identifierUses = map[any]identifierUse{}
	}
	if use, ok := a.identifierUses[node]; ok {
		return use
	}
	use := identifierUse{names: map[string]bool{}, deferred: map[string]bool{}, captured: map[string]bool{}}
	visited := map[uintptr]bool{}
	var walk func(value reflect.Value, deferred bool)
	walk = func(value reflect.Value, deferred bool) {
		switch value.Kind() {
		case reflect.Interface:
			if !value.IsNil() {
				walk(value.Elem(), deferred)
			}
		case reflect.Pointer:
			if value.IsNil() {
				return
			}
			if visited[value.Pointer()] {
				return
			}
			visited[value.Pointer()] = true
			switch value.Type() {
			case identifierNodeType:
				name := value.Interface().(*ast.Identifier).Value
				use.names[name] = true
				if deferred {
					use.deferred[name] = true
				}
				return
			case memberNodeType:
				// A member name (`inner.count`) is not a use of a local
				// named `count`; only the object is.
				member := value.Interface().(*ast.MemberExpression)
				walk(reflect.ValueOf(member.Object), deferred)
				for _, argument := range member.OwnerGenericArguments {
					walk(reflect.ValueOf(argument), deferred)
				}
				return
			case fieldInitNodeType:
				// Likewise a struct literal field name, unless it is the
				// shorthand that also names the value.
				if field := value.Interface().(*ast.StructLiteralField); field.Value != nil {
					walk(reflect.ValueOf(field.Value), deferred)
					return
				}
			case lambdaNodeType:
				// Inside the body a name captured by value is the closure's own.
				lambda := value.Interface().(*ast.LambdaExpression)
				own := map[string]bool{}
				for _, capture := range lambda.Captures {
					if capture.Name != nil && !capture.IsBorrow() && !use.deferred[capture.Name.Value] {
						own[capture.Name.Value] = true
						use.names[capture.Name.Value], use.captured[capture.Name.Value] = true, true
						if deferred {
							use.deferred[capture.Name.Value] = true
						}
					}
				}
				walk(value.Elem(), true)
				if !deferred {
					for name := range own {
						delete(use.deferred, name)
					}
				}
				return
			case deferNodeType:
				deferred = true
			}
			walk(value.Elem(), deferred)
		case reflect.Struct:
			if value.Type() == lexerTokenType {
				return
			}
			for index := 0; index < value.NumField(); index++ {
				if value.Type().Field(index).IsExported() {
					walk(value.Field(index), deferred)
				}
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				walk(value.Index(index), deferred)
			}
		case reflect.Map:
			for _, key := range value.MapKeys() {
				walk(value.MapIndex(key), deferred)
			}
		}
	}
	walk(reflect.ValueOf(node), false)
	a.identifierUses[node] = use
	return use
}

// holderUsedLater reports whether name may still be used from the statement
// the innermost frame points at (inclusive) onward. A structural function
// exit in that suffix excludes enclosing continuations, after checking all
// operands for dependencies. Loop-control exits remain subject to backedges.
// Rules: rules/memory/borrowing.md — §8.1(7),(9)–(14);
// rules/corrections/applied/md065-path-exact-borrow-end-correction-20261021.md — §§2–4,6(1).
func (a *Analyzer) holderUsedLater(name string, declaredDepth int) bool {
	if len(a.statementFrames) == 0 {
		return true
	}
	if a.identifierUseOf(a.statementFrames[0].block).deferred[name] {
		return true
	}
	innermost := len(a.statementFrames) - 1
	for level := innermost; level >= 0; level-- {
		frame := a.statementFrames[level]
		if frame.index >= len(frame.block.Statements) {
			continue
		}
		from := frame.index + 1
		if level == innermost {
			from = frame.index
		} else {
			// frame.block.Statements[frame.index] encloses the deeper frames.
			// Only statement-level branching constructs separate the paths of
			// their blocks; a block nested inside an expression is followed by
			// the rest of that statement, which therefore counts in full. A
			// loop declared around the holder repeats all of itself.
			switch enclosing := frame.block.Statements[frame.index].(type) {
			case *ast.IfStatement, *ast.MatchStatement, *ast.UnsafeStatement:
			case *ast.SwitchStatement:
				// Clauses are separate paths unless one falls through to the next.
				if switchMayFallThrough(enclosing) && a.identifierUseOf(enclosing).names[name] {
					return true
				}
			case *ast.WhileStatement, *ast.ForStatement:
				// A binding of this for loop is fresh in every iteration
				// (borrowing.md § 18(4)); its next-iteration uses belong
				// to a new holder.
				if declaredDepth <= frame.depth && a.identifierUseOf(enclosing).names[name] && !forStatementBinds(enclosing, name) &&
					!(a.afterBlockQuery && a.loopReassignsFirst(enclosing, name)) {
					return true
				}
			default:
				if a.identifierUseOf(enclosing).names[name] {
					return true
				}
			}
		}
		for _, later := range frame.block.Statements[from:] {
			// A later loop binding the same name introduces a new binding;
			// no shadowing means it cannot refer to this holder.
			if forStatementBinds(later, name) {
				continue
			}
			if a.identifierUseOf(later).names[name] {
				return true
			}
			// The canonical statement-flow owner supplies a conservative preview
			// when a later statement has not been analyzed yet. This query
			// excludes break/continue, whose loop continuation must remain
			// accounted for by the enclosing-frame checks above.
			if a.statementDefinitelyReturns(later) {
				return false
			}
		}
	}
	return false
}

// forStatementBinds reports whether statement is a for loop that binds name.
func forStatementBinds(statement ast.Statement, name string) bool {
	loop, ok := statement.(*ast.ForStatement)
	if !ok {
		return false
	}
	for _, binding := range loop.Bindings {
		if !binding.Discard && binding.Name == name {
			return true
		}
	}
	return false
}

// releaseDeadReferenceHolders ends, before next, the borrows of local holders
// that have no further required use.
// Rules: rules/memory/borrowing.md — § 8.1(7), (9), (14).
func (a *Analyzer) releaseDeadReferenceHolders(next lexer.Token) {
	if a.summaryPass {
		return
	}
	for holder := range a.deadHolders() {
		a.recordReferenceLifetimeEndBefore(holder, a.currentStatementToken, next)
		a.dropBorrowsHeldBy(holder)
	}
}

// deadHolders lists the borrowing locals without a required use from the
// current statement position onward.
// Rules: rules/memory/borrowing.md — § 8.1(7), (9), (11).
func (a *Analyzer) deadHolders() map[string]bool {
	holders, cleanup := map[string]bool{}, map[string]bool{}
	for _, records := range a.borrows {
		for _, record := range records {
			if record.Holder != "" && !record.LoopCarried {
				holders[record.Holder] = true
			}
			cleanup[record.Holder] = cleanup[record.Holder] || record.Cleanup
		}
	}
	dead := map[string]bool{}
	for holder := range holders {
		symbol, ok := a.symbols.lookup(holder)
		if !ok || cleanup[holder] || !endsBorrowAtLastUse(symbol.Type) || !symbol.Local || symbol.ImplicitMember {
			continue
		}
		if a.holderUsedLater(holder, symbol.ScopeDepth) || a.originSharedWithUntrackedHolder(holder, symbol) || a.holderHasLiveChild(holder) {
			continue
		}
		dead[holder] = true
	}
	return dead
}

// checkAssignedMutation runs the borrow check of the target of an assignment.
// The value is complete before it is stored, so a borrow whose last required
// use is that value has ended when the target changes. A compound assignment
// reads the target first and needs an exclusive borrow to have ended before.
// A value that carries references may keep any of them.
// Rules: rules/memory/borrowing.md — §§ 8.1(4), 8.1(9), 9(2), 10(2)-(3).
func (a *Analyzer) checkAssignedMutation(stmt *ast.AssignmentStatement, target Type, check func() bool) bool {
	if len(a.borrows) == 0 || len(a.statementFrames) == 0 || typeContainsReference(target, map[string]bool{}) || typeContainsFunction(target, map[string]bool{}) {
		return check()
	}
	frame := &a.statementFrames[len(a.statementFrames)-1]
	if frame.index >= len(frame.block.Statements) || frame.block.Statements[frame.index] != ast.Statement(stmt) {
		return check()
	}
	ends := map[string]bool{}
	frame.index++
	for holder := range a.deadHolders() {
		ends[holder] = stmt.Operator == "="
	}
	frame.index--
	previous := a.endsBeforeStore
	a.endsBeforeStore = ends
	defer func() { a.endsBeforeStore = previous }()
	return check()
}

// endsBorrowAtLastUse reports a holder whose borrows end after its last
// required use: a reference, slice or view, or an aggregate of values that
// destroys nothing, or a closure. An interface value and every owner with
// cleanup may still use what it holds when its scope ends.
// Rules: rules/memory/borrowing.md — § 8.1(7), (9), § 8.2.
func endsBorrowAtLastUse(typ Type) bool {
	if typeCarriesReferenceOrigin(typ) {
		return true
	}
	return (typeContainsReference(typ, map[string]bool{}) || typeContainsFunction(typ, map[string]bool{})) && !mayRequireDestruction(typ) && plainAggregate(typ, map[string]bool{})
}

// plainAggregate reports a struct, union, Option, Result or fixed array built
// only from such aggregates, references and values without references.
// Rules: rules/memory/borrowing.md — § 8.1(7), (9).
func plainAggregate(typ Type, visiting map[string]bool) bool {
	if typeCarriesReferenceOrigin(typ) {
		return true
	}
	if identity := typeDeclarationIdentity(typ); identity != "" {
		if visiting[identity] {
			return true
		}
		visiting[identity] = true
		defer delete(visiting, identity)
	}
	switch typ.Kind {
	case StructType:
		for _, field := range typ.Fields {
			if !plainAggregate(field.Type, visiting) {
				return false
			}
		}
	case UnionType:
		for _, variant := range typ.UnionVariants {
			if variant.Payload != nil && !plainAggregate(*variant.Payload, visiting) {
				return false
			}
			for _, field := range variant.PayloadFields {
				if !plainAggregate(field.Type, visiting) {
					return false
				}
			}
		}
	case ResultType:
		for _, arg := range typ.TypeArgs {
			if !plainAggregate(arg, visiting) {
				return false
			}
		}
	case ArrayType:
		_, fixed := exactFixedArrayLength(typ)
		return fixed && typ.Element != nil && plainAggregate(*typ.Element, visiting)
	case FunctionType:
		return true
	case InterfaceType:
		return false
	default:
		return !typeContainsReference(typ, map[string]bool{})
	}
	return true
}

// holderHasLiveChild keeps a holder live while a reborrow through it is, on paths
// where the holder itself is not named again: a child never outlives its parent's
// authority (rules/memory/borrowing.md §§ 8.1(9), 11). A child counts while it is
// used or has a live child of its own. An empty range grants access to no
// storage, so it keeps nothing live.
func (a *Analyzer) holderHasLiveChild(holder string) bool {
	return a.hasLiveChildBesides(holder, map[string]bool{holder: true})
}

// hasLiveChildBesides walks the chain of children, each holder once.
// Rules: rules/memory/borrowing.md — §§ 8.1(9), 11.
func (a *Analyzer) hasLiveChildBesides(holder string, seen map[string]bool) bool {
	for _, records := range a.borrows {
		for _, record := range records {
			if record.Place.ReferenceHolder != holder || record.Holder == "" || seen[record.Holder] || placeIsStaticallyEmpty(record.Place) {
				continue
			}
			child, known := a.symbols.lookup(record.Holder)
			if !known {
				continue
			}
			seen[record.Holder] = true
			if a.holderUsedLater(record.Holder, child.ScopeDepth) || a.hasLiveChildBesides(record.Holder, seen) {
				return true
			}
		}
	}
	return false
}

// originSharedWithUntrackedHolder reports another live local that carries the
// same reference origin as holder but has no borrow record of its own, so a
// derived reference would lose its protection if holder's borrow ended. The
// origin is the holder type's origin name or, for a reference returned from
// a call, the roots of its resolved origin Places (the callee's return-origin
// summary); a holder whose origin is unknown stays live.
func (a *Analyzer) originSharedWithUntrackedHolder(holder string, symbol Symbol) bool {
	callable := typeContainsFunction(symbol.Type, map[string]bool{})
	origins := a.holderOriginRoots(holder, symbol)
	if callable {
		// The borrows of a closure name everything it refers to.
		origins = a.borrowedRoots(holder)
	}
	if len(origins) == 0 {
		return true
	}
	captured := a.capturedNames()
	recorded := map[string]bool{}
	for _, records := range a.borrows {
		for _, record := range records {
			recorded[record.Holder] = true
		}
	}
	for name, other := range a.symbols.all() {
		// The origin root itself (a reference parameter the holder borrows
		// through) is the source of the borrow, not a derived copy of it.
		if name == holder || origins[name] || !other.Local || recorded[name] {
			continue
		}
		if (callable || captured[holder]) && mayHoldClosure(other.Type) {
			// It may be the same closure, received in a way that records nothing.
			if a.holderUsedLater(name, other.ScopeDepth) {
				return true
			}
			continue
		}
		if !typeContainsReference(other.Type, map[string]bool{}) {
			continue
		}
		// An aggregate whose contents are unknown may hold any of them.
		_, tracked := a.localRefContainers[name]
		shared := (callable || tracked && !typeCarriesReferenceOrigin(other.Type)) && a.holderOriginRoots(name, other) == nil
		for root := range a.holderOriginRoots(name, other) {
			shared = shared || origins[root]
		}
		if shared && a.holderUsedLater(name, other.ScopeDepth) {
			return true
		}
	}
	return false
}

// capturedNames lists the locals of the function that a closure captures by value.
// Rules: rules/memory/borrowing.md — § 8.1(7); rules/declarations/lambda-functions.md — § 18.
func (a *Analyzer) capturedNames() map[string]bool {
	if len(a.statementFrames) == 0 {
		return nil
	}
	return a.identifierUseOf(a.statementFrames[0].block).captured
}

// borrowedRoots names the storage roots the records of holder borrow.
// Rules: rules/memory/borrowing.md — § 8.1(7).
func (a *Analyzer) borrowedRoots(holder string) map[string]bool {
	roots := map[string]bool{}
	for root, records := range a.borrows {
		for _, record := range records {
			if record.Holder == holder {
				roots[root] = true
			}
		}
	}
	return roots
}

// mayHoldClosure reports a type whose values can keep a closure alive.
// Rules: rules/memory/borrowing.md — § 8.1(7), (9); rules/declarations/lambda-functions.md — § 23.
func mayHoldClosure(typ Type) bool {
	return typ.Kind == InterfaceType || isTaskType(typ) || isThreadType(typ) || typeContainsFunction(typ, map[string]bool{})
}

// holderOriginRoots names the storage roots a reference holder may refer to.
func (a *Analyzer) holderOriginRoots(holder string, symbol Symbol) map[string]bool {
	roots := map[string]bool{}
	if symbol.Type.ReferenceOriginName != "" {
		roots[symbol.Type.ReferenceOriginName] = true
		return roots
	}
	origin, ok := a.localRefContainers[holder]
	// Several known referents are all named; an origin without any is not.
	unnamed := func(origin localReferenceOrigin) bool {
		return origin.Unknown || origin.Ambiguous && len(localOriginPlaces(origin)) == 0
	}
	if !ok || unnamed(origin) && len(origin.Contained) == 0 || origin.Unknown {
		return nil
	}
	for _, child := range origin.Contained {
		if unnamed(child) {
			return nil
		}
	}
	for _, place := range containedOriginPlaces(origin) {
		if place.Root == "" || place.AmbiguousProvenance {
			return nil
		}
		roots[place.Root] = true
		for _, alternative := range place.AlternativeOrigins {
			if alternative.Root == "" {
				return nil
			}
			roots[alternative.Root] = true
		}
	}
	return roots
}

// containedOriginPlaces lists the origin Places of a holder and of every
// reference an aggregate holder contains.
// Rules: rules/memory/borrowing.md — §§ 8.1(7b), 12-14.
func containedOriginPlaces(origin localReferenceOrigin) []Place {
	places := localOriginPlaces(origin)
	for _, child := range origin.Contained {
		places = append(places, containedOriginPlaces(child)...)
	}
	return places
}

// switchMayFallThrough reports an explicit fallthrough in a clause of statement.
func switchMayFallThrough(statement *ast.SwitchStatement) bool {
	found := false
	ast.Visit(statement, func(node any) bool {
		if _, ok := node.(*ast.FallthroughStatement); ok {
			found = true
		}
		return !found
	})
	return found
}
