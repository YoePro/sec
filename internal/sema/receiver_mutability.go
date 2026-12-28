package sema

import (
	"strings"

	"sec/internal/ast"
)

type implReceiverBody struct {
	Target   Type
	Name     string
	Body     *ast.BlockStatement
	Shadowed map[string]bool
	Accessor *Function
}

// resolveImplMethodReceiverMutability computes receiver mutability after every
// impl method has been registered. Method declarations may be in any source
// order, and a mutating receiver requirement can propagate through calls or
// property reads to a fixed point shared by methods and getters.
// Rules: rules/declarations/impl.md — §8;
// rules/declarations/properties.md — §8; rules/memory/borrowing.md — §7.
func (a *Analyzer) resolveImplMethodReceiverMutability(program *ast.Program) {
	if program == nil {
		return
	}

	methods := []implReceiverBody{}
	for _, stmt := range program.Statements {
		impl, ok := stmt.(*ast.ImplStatement)
		if !ok || impl == nil || !a.validImplStatements[impl] || impl.Target == nil {
			continue
		}
		target, ok := a.types[impl.Target.Name]
		if !ok {
			continue
		}
		for _, member := range impl.Members {
			if declaration, ok := member.(*ast.PropertyDeclaration); ok && declaration != nil && declaration.Name != nil && !declaration.Static {
				if property, found := lookupPropertyByToken(target, declaration.Name.Value, declaration.Name.Token); found && property.GetterCallable != nil {
					methods = append(methods, implReceiverBody{Target: target, Body: declaration.Getter, Shadowed: map[string]bool{}, Accessor: property.GetterCallable})
				}
				continue
			}
			fn, ok := member.(*ast.FunctionDeclaration)
			if !ok || fn == nil || fn.Name == nil {
				continue
			}
			name := target.Name + "." + fn.Name.Value
			if len(a.functions[name]) == 0 {
				continue
			}
			methods = append(methods, implReceiverBody{Target: target, Name: name, Body: fn.Body, Shadowed: functionParameterNames(fn)})
		}
	}

	a.resolvePropertyFootprints(program)
	a.mutableReferenceCallees = nil
	for _, method := range methods {
		if method.Accessor != nil {
			method.Accessor.ReceiverMutable = false
		} else {
			a.setImplMethodReceiverMutable(method.Name, method.Target.Name, false)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, method := range methods {
			if !a.functionBodyWritesTargetMember(method.Body, method.Target, method.Shadowed) {
				continue
			}
			if method.Accessor != nil {
				if !method.Accessor.ReceiverMutable {
					method.Accessor.ReceiverMutable = true
					changed = true
				}
				continue
			}
			if a.implMethodReceiverMutable(method.Name, method.Target.Name) {
				continue
			}
			a.setImplMethodReceiverMutable(method.Name, method.Target.Name, true)
			changed = true
		}
	}
}

// implMethodReceiverMutable reads a registered method receiver requirement.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func (a *Analyzer) implMethodReceiverMutable(name string, targetName string) bool {
	for _, function := range a.functions[name] {
		if function.ImplTarget == targetName && function.ReceiverMutable {
			return true
		}
	}
	return false
}

// setImplMethodReceiverMutable updates method receiver requirements during fixed-point inference.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func (a *Analyzer) setImplMethodReceiverMutable(name string, targetName string, mutable bool) {
	functions := a.functions[name]
	for index := range functions {
		if functions[index].ImplTarget == targetName {
			functions[index].ReceiverMutable = mutable
		}
	}
	a.functions[name] = functions
}

// functionBodyWritesTargetMember derives receiver mutation from body operations.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func (a *Analyzer) functionBodyWritesTargetMember(block *ast.BlockStatement, target Type, shadowed map[string]bool) bool {
	if block == nil {
		return false
	}
	return a.blockWritesTargetMember(block, target, targetAssignableMemberNames(target), shadowed)
}

// targetAssignableMemberNames collects implicit writable receiver member names.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func targetAssignableMemberNames(target Type) map[string]bool {
	names := map[string]bool{}
	for _, field := range target.Fields {
		names[field.Name] = true
	}
	for _, field := range target.RegisterFields {
		if field.Name != "_" {
			names[field.Name] = true
		}
	}
	for _, property := range target.Properties {
		if property.HasSetter {
			names[property.Name] = true
		}
	}
	return names
}

// statementUsesSelf recognizes receiver uses in a statement.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func statementUsesSelf(stmt ast.Statement) bool {
	switch stmt := stmt.(type) {
	case *ast.LetStatement:
		return expressionUsesSelf(stmt.Value) || expressionUsesSelf(stmt.Address)
	case *ast.LetGroupStatement:
		for _, let := range stmt.Lets {
			if statementUsesSelf(let) {
				return true
			}
		}
	case *ast.AssignmentStatement:
		return expressionUsesSelf(stmt.Target) || expressionUsesSelf(stmt.Value)
	case *ast.TryAssignmentStatement:
		return stmt.Assignment != nil && statementUsesSelf(stmt.Assignment)
	case *ast.ExpressionStatement:
		return expressionUsesSelf(stmt.Expression)
	case *ast.AssertStatement:
		return expressionUsesSelf(stmt.Condition)
	case *ast.DetachStatement:
		return expressionUsesSelf(stmt.Value)
	case *ast.JoinStatement:
		return expressionUsesSelf(stmt.Value)
	case *ast.ReturnStatement:
		return expressionUsesSelf(stmt.Value)
	case *ast.IfStatement:
		return expressionUsesSelf(stmt.Condition) || functionBodyUsesSelf(stmt.Consequence) || functionBodyUsesSelf(stmt.Alternative)
	case *ast.ForStatement:
		return expressionUsesSelf(stmt.Iterable) || expressionUsesSelf(stmt.Step) || functionBodyUsesSelf(stmt.Body)
	case *ast.WhileStatement:
		return expressionUsesSelf(stmt.Condition) || functionBodyUsesSelf(stmt.Body)
	case *ast.DeferStatement:
		return functionBodyUsesSelf(stmt.Body)
	case *ast.UnsafeStatement:
		return functionBodyUsesSelf(stmt.Body)
	case *ast.MatchStatement:
		return expressionUsesSelf(stmt.Match)
	}
	return false
}

// statementWritesSelf recognizes direct receiver writes in a statement.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func statementWritesSelf(stmt ast.Statement) bool {
	switch stmt := stmt.(type) {
	case *ast.AssignmentStatement:
		return assignmentTargetUsesSelf(stmt.Target)
	case *ast.TryAssignmentStatement:
		return stmt.Assignment != nil && statementWritesSelf(stmt.Assignment)
	case *ast.LetGroupStatement:
		return false
	case *ast.IfStatement:
		return functionBodyWritesSelf(stmt.Consequence) || functionBodyWritesSelf(stmt.Alternative)
	case *ast.ForStatement:
		return functionBodyWritesSelf(stmt.Body)
	case *ast.WhileStatement:
		return functionBodyWritesSelf(stmt.Body)
	case *ast.DeferStatement:
		return functionBodyWritesSelf(stmt.Body)
	case *ast.UnsafeStatement:
		return functionBodyWritesSelf(stmt.Body)
	case *ast.MatchStatement:
		if stmt.Match == nil {
			return false
		}
		for _, arm := range stmt.Match.Arms {
			if arm != nil && functionBodyWritesSelf(arm.BlockBody) {
				return true
			}
		}
	}
	return false
}

// blockWritesTargetMember tracks lexical member shadowing across a receiver body.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func (a *Analyzer) blockWritesTargetMember(block *ast.BlockStatement, target Type, memberNames map[string]bool, inheritedShadowed map[string]bool) bool {
	if block == nil {
		return false
	}
	shadowed := copyBoolMap(inheritedShadowed)
	for _, stmt := range block.Statements {
		if a.statementWritesTargetMember(stmt, target, memberNames, shadowed) {
			return true
		}
		addStatementDeclarationsToShadowed(stmt, shadowed)
	}
	return false
}

// statementWritesTargetMember combines receiver mutation requirements of statement operations.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func (a *Analyzer) statementWritesTargetMember(stmt ast.Statement, target Type, memberNames map[string]bool, shadowed map[string]bool) bool {
	// A `ref mut` borrow of a receiver member, or a `ref mut` payload
	// binding over a receiver-rooted match subject, needs a mutable receiver
	// as much as an assignment does (borrowing.md § 7).
	if statementMutablyBorrowsReceiver(stmt, memberNames, shadowed) {
		return true
	}
	switch stmt := stmt.(type) {
	case *ast.MatchStatement:
		return stmt.Match != nil && a.matchWritesTargetMember(stmt.Match, target, memberNames, shadowed)
	case *ast.LetStatement:
		return stmt.Ownership == ast.OwnershipMove && isSelfMemberProjection(stmt.Value) || a.expressionCallsMutableTargetMethod(stmt.Value, target, shadowed)
	case *ast.LetGroupStatement:
		for _, let := range stmt.Lets {
			if let != nil && (let.Ownership == ast.OwnershipMove && isSelfMemberProjection(let.Value) || a.expressionCallsMutableTargetMethod(let.Value, target, shadowed)) {
				return true
			}
		}
		return false
	case *ast.AssignmentStatement:
		return assignmentTargetUsesSelf(stmt.Target) || assignmentTargetUsesUnshadowedMember(stmt.Target, memberNames, shadowed) ||
			stmt.Ownership == ast.OwnershipMove && isSelfMemberProjection(stmt.Value) || a.expressionCallsMutableTargetMethod(stmt.Value, target, shadowed)
	case *ast.TryAssignmentStatement:
		return stmt.Assignment != nil && a.statementWritesTargetMember(stmt.Assignment, target, memberNames, shadowed)
	case *ast.ExpressionStatement:
		return a.expressionCallsMutableTargetMethod(stmt.Expression, target, shadowed)
	case *ast.DiscardStatement:
		// Only discarding an owned stored member ends its ownership; an
		// observed property or a trivially destructible field changes nothing.
		member, stored := a.receiverPathType(stmt.Value, target, shadowed)
		return isSelfMemberProjection(stmt.Value) && stored && !TriviallyDestructible(member) || a.expressionCallsMutableTargetMethod(stmt.Value, target, shadowed)
	case *ast.AssertStatement:
		return a.expressionCallsMutableTargetMethod(stmt.Condition, target, shadowed)
	case *ast.ReturnStatement:
		return a.expressionCallsMutableTargetMethod(stmt.Value, target, shadowed)
	case *ast.IfStatement:
		return a.expressionCallsMutableTargetMethod(stmt.Condition, target, shadowed) || a.blockWritesTargetMember(stmt.Consequence, target, memberNames, shadowed) || a.blockWritesTargetMember(stmt.Alternative, target, memberNames, shadowed)
	case *ast.ForStatement:
		loopShadowed := copyBoolMap(shadowed)
		for _, binding := range stmt.Bindings {
			if !binding.Discard {
				loopShadowed[binding.Name] = true
			}
		}
		return a.iteratesReceiverIterator(stmt.Iterable, target, shadowed) || a.expressionCallsMutableTargetMethod(stmt.Iterable, target, shadowed) || a.expressionCallsMutableTargetMethod(stmt.Step, target, shadowed) || a.blockWritesTargetMember(stmt.Body, target, memberNames, loopShadowed)
	case *ast.WhileStatement:
		return a.expressionCallsMutableTargetMethod(stmt.Condition, target, shadowed) || a.blockWritesTargetMember(stmt.Body, target, memberNames, shadowed)
	case *ast.DeferStatement:
		return a.blockWritesTargetMember(stmt.Body, target, memberNames, shadowed)
	case *ast.UnsafeStatement:
		return a.blockWritesTargetMember(stmt.Body, target, memberNames, shadowed)
	case *ast.SwitchStatement:
		// Every case body is part of the method body: a write or a mutating
		// self call in one case makes the receiver mutable (impl.md §8).
		if a.expressionCallsMutableTargetMethod(stmt.Subject, target, shadowed) {
			return true
		}
		cases := stmt.Cases
		if stmt.Default != nil {
			cases = append(append([]*ast.SwitchCase(nil), cases...), stmt.Default)
		}
		for _, clause := range cases {
			if clause != nil && a.blockWritesTargetMember(clause.Body, target, memberNames, shadowed) {
				return true
			}
		}
		return false
	case *ast.SelectStatement:
		for _, branch := range stmt.Branches {
			if branch == nil {
				continue
			}
			if a.expressionCallsMutableTargetMethod(branch.Value, target, shadowed) {
				return true
			}
			branchShadowed := copyBoolMap(shadowed)
			if branch.Binding != nil {
				branchShadowed[branch.Binding.Value] = true
			}
			if a.blockWritesTargetMember(branch.Body, target, memberNames, branchShadowed) {
				return true
			}
		}
	}
	return false
}

// expressionCallsMutableTargetMethod reports calls that require this impl
// method's implicit self receiver to be writable. Every evaluated expression
// retains that requirement, including returned and discarded call results.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8.
func (a *Analyzer) expressionCallsMutableTargetMethod(expr ast.Expression, target Type, shadowed map[string]bool) bool {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if shadowed[expr.Value] {
			return false
		}
		property, ok := a.lookupResolvedProperty(target, expr.Value)
		return ok && !property.Static && property.GetterCallable != nil && property.GetterCallable.ReceiverMutable
	case nil, *ast.IntegerLiteral, *ast.FloatLiteral, *ast.BooleanLiteral, *ast.CharLiteral, *ast.StringLiteral:
		return false
	case *ast.PrefixExpression:
		if expr.Operator == "<-" && isSelfMemberProjection(expr.Right) {
			return true
		}
		return a.expressionCallsMutableTargetMethod(expr.Right, target, shadowed)
	case *ast.InfixExpression:
		return a.expressionCallsMutableTargetMethod(expr.Left, target, shadowed) || a.expressionCallsMutableTargetMethod(expr.Right, target, shadowed)
	case *ast.RangeExpression:
		return a.expressionCallsMutableTargetMethod(expr.Start, target, shadowed) || a.expressionCallsMutableTargetMethod(expr.End, target, shadowed)
	case *ast.BitExtractionExpression:
		return a.expressionCallsMutableTargetMethod(expr.Value, target, shadowed)
	case *ast.ConversionExpression:
		return a.expressionCallsMutableTargetMethod(expr.Value, target, shadowed)
	case *ast.OkExpression:
		return a.expressionCallsMutableTargetMethod(expr.Value, target, shadowed)
	case *ast.ErrExpression:
		return a.expressionCallsMutableTargetMethod(expr.Value, target, shadowed)
	case *ast.TryExpression:
		if a.expressionCallsMutableTargetMethod(expr.Expression, target, shadowed) {
			return true
		}
		for _, handler := range expr.Handlers {
			if handler != nil && a.tryHandlerWritesTargetMember(handler, target, shadowed) {
				return true
			}
		}
	case *ast.MatchExpression:
		return a.matchWritesTargetMember(expr, target, targetAssignableMemberNames(target), shadowed)
	case *ast.BlockExpression:
		return a.blockWritesTargetMember(expr.Body, target, targetAssignableMemberNames(target), shadowed)
	case *ast.InterpolatedStringLiteral:
		for _, part := range expr.Parts {
			if part.Expression != nil && a.expressionCallsMutableTargetMethod(part.Expression, target, shadowed) {
				return true
			}
		}
	case *ast.MemberExpression:
		if owner, ok := a.receiverPathType(expr.Object, target, shadowed); ok && expr.Property != nil {
			if property, found := a.lookupResolvedProperty(dereferenceType(owner), expr.Property.Value); found && !property.Static && property.GetterCallable != nil && property.GetterCallable.ReceiverMutable {
				return true
			}
		}
		return a.expressionCallsMutableTargetMethod(expr.Object, target, shadowed)
	case *ast.IndexExpression:
		return a.expressionCallsMutableTargetMethod(expr.Left, target, shadowed) || a.expressionCallsMutableTargetMethod(expr.Index, target, shadowed)
	case *ast.SliceExpression:
		return a.expressionCallsMutableTargetMethod(expr.Left, target, shadowed) || a.expressionCallsMutableTargetMethod(expr.Start, target, shadowed) || a.expressionCallsMutableTargetMethod(expr.End, target, shadowed)
	case *ast.RefExpression:
		if expr.Mutable {
			// `ref mut self.lines[i].count` hands out mutable access to the
			// receiver's own storage (borrowing.md § 7).
			if _, stored := a.receiverPathType(expr.Value, target, shadowed); stored {
				return true
			}
		}
		return a.expressionCallsMutableTargetMethod(expr.Value, target, shadowed)
	case *ast.ArrayLiteral:
		for _, element := range expr.Elements {
			if a.expressionCallsMutableTargetMethod(element, target, shadowed) {
				return true
			}
		}
	case *ast.SpreadExpression:
		return a.expressionCallsMutableTargetMethod(expr.Value, target, shadowed)
	case *ast.StructLiteral:
		for _, field := range expr.Fields {
			if field != nil && a.expressionCallsMutableTargetMethod(field.Value, target, shadowed) {
				return true
			}
		}
	case *ast.CallExpression:
		if a.callRequiresMutableTargetReceiver(expr, target, shadowed) {
			return true
		}
		if a.expressionCallsMutableTargetMethod(expr.Callee, target, shadowed) {
			return true
		}
		for _, argument := range expr.Arguments {
			if a.expressionCallsMutableTargetMethod(argument, target, shadowed) {
				return true
			}
		}
	}
	return false
}

// iteratesReceiverIterator reports a loop that advances an iterator stored in
// the receiver: every Next changes it.
// Rules: rules/control-flow/flowcontrol_for.md — §37; rules/declarations/impl.md — §8.
func (a *Analyzer) iteratesReceiverIterator(iterable ast.Expression, target Type, shadowed map[string]bool) bool {
	iterator, stored := a.receiverPathType(iterable, target, shadowed)
	if !stored || iterator.Kind == ReferenceType && !iterator.ReferenceMutable {
		return false
	}
	_, _, _, ok := a.compilerKnownIterator(iterator)
	return ok
}

// matchWritesTargetMember reports a match whose subject, guards or arms need a
// mutable receiver.
// Rules: rules/declarations/impl.md — §8; rules/memory/borrowing.md — §7.
func (a *Analyzer) matchWritesTargetMember(match *ast.MatchExpression, target Type, memberNames map[string]bool, shadowed map[string]bool) bool {
	if a.expressionCallsMutableTargetMethod(match.Subject, target, shadowed) {
		return true
	}
	for _, arm := range match.Arms {
		if arm == nil {
			continue
		}
		armShadowed := shadowed
		if bindings := arm.Pattern.Bindings(); len(bindings) != 0 {
			armShadowed = copyBoolMap(shadowed)
			for _, binding := range bindings {
				armShadowed[binding.Name.Value] = true
			}
		}
		if a.expressionCallsMutableTargetMethod(arm.Guard, target, armShadowed) || a.expressionCallsMutableTargetMethod(arm.Body, target, armShadowed) ||
			arm.ReturnBody != nil && a.expressionCallsMutableTargetMethod(arm.ReturnBody.Value, target, armShadowed) ||
			a.blockWritesTargetMember(arm.BlockBody, target, memberNames, armShadowed) {
			return true
		}
	}
	return false
}

// tryHandlerWritesTargetMember reports a try handler whose guard or body needs
// a mutable receiver.
// Rules: rules/declarations/impl.md — §8; rules/memory/borrowing.md — §7.
func (a *Analyzer) tryHandlerWritesTargetMember(handler *ast.TryHandler, target Type, shadowed map[string]bool) bool {
	inner := copyBoolMap(shadowed)
	for _, binding := range handler.ErrPattern.Bindings() {
		inner[binding.Name.Value] = true
	}
	if pattern, ok := handler.Pattern.(*ast.ErrExpression); ok {
		if name, named := pattern.Value.(*ast.Identifier); named {
			inner[name.Value] = true
		}
	}
	return a.expressionCallsMutableTargetMethod(handler.Guard, target, inner) || a.expressionCallsMutableTargetMethod(handler.Body, target, inner) ||
		handler.ReturnBody != nil && a.expressionCallsMutableTargetMethod(handler.ReturnBody.Value, target, inner) ||
		a.blockWritesTargetMember(handler.BlockBody, target, targetAssignableMemberNames(target), inner)
}

// callRequiresMutableTargetReceiver recognizes a call that changes the
// receiver: a mutable method on self, or a mutating method or compiler-known
// operation on a stored field or element reached from self.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func (a *Analyzer) callRequiresMutableTargetReceiver(call *ast.CallExpression, target Type, shadowed map[string]bool) bool {
	if a.passesReceiverStorageMutably(call, target, shadowed) {
		return true
	}
	if name, bare := call.Callee.(*ast.Identifier); bare {
		// A bare method name calls it on the implicit self (impl.md § 8).
		if shadowed[name.Value] {
			return false
		}
		for _, function := range a.functions[target.Name+"."+name.Value] {
			if function.ImplTarget == target.Name && !function.Static && function.ReceiverMutable {
				return true
			}
		}
		return false
	}
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return false
	}
	receiver, ok := a.receiverPathType(member.Object, target, shadowed)
	if !ok {
		return false
	}
	if receiver.Kind == ReferenceType {
		if !receiver.ReferenceMutable {
			return false
		}
		receiver = dereferenceType(receiver)
	}
	if receiver.Name == "Arena" && isArenaOperation(member.Property.Value) {
		return true
	}
	name, _, _ := strings.Cut(receiver.Name, "[")
	for _, function := range a.functions[name+"."+member.Property.Value] {
		if function.ImplTarget == name && function.ReceiverMutable {
			return true
		}
	}
	known, exists := compilerKnownMember(receiver, member.Property.Value, false)
	if !exists || known.Kind != CompilerKnownMethod {
		return false
	}
	switch known.ID {
	case "CKM-ARENA-NEW", "CKM-ARENA-ALLOC", "CKM-ARENA-RESET", "CKM-ARENA-RELEASE",
		"CKM-ARENA-NEWOWNER", "CKM-ARENA-PREPAREOWNER", "CKM-ARENA-ABANDONPREPARED":
		return true
	}
	return known.MutatesReceiver()
}

// passesReceiverStorageMutably reports a call that lends storage of the
// receiver to a `ref mut` parameter without a marker (`Add(self.count)`).
// Overloads are not resolved yet, so a callee of the same name whose parameter
// takes exactly that type decides.
// Rules: rules/memory/borrowing.md — §§ 7, 15.2; rules/declarations/impl.md — § 8.
func (a *Analyzer) passesReceiverStorageMutably(call *ast.CallExpression, target Type, shadowed map[string]bool) bool {
	name := ""
	switch callee := call.Callee.(type) {
	case *ast.Identifier:
		name = callee.Value
	case *ast.MemberExpression:
		if callee.Property != nil {
			name = callee.Property.Value
		}
	}
	if a.mutableReferenceCallees == nil {
		a.mutableReferenceCallees = map[string][]Function{}
		for _, functions := range a.functions {
			for _, function := range functions {
				for _, parameter := range function.Parameters {
					if parameter.Type.Kind == ReferenceType && parameter.Type.ReferenceMutable {
						short := function.Name[strings.LastIndex(function.Name, ".")+1:]
						a.mutableReferenceCallees[short] = append(a.mutableReferenceCallees[short], function)
						break
					}
				}
			}
		}
	}
	for _, function := range a.mutableReferenceCallees[name] {
		if len(function.Parameters) != len(call.Arguments) {
			continue
		}
		for index, parameter := range function.Parameters {
			if parameter.Type.Kind != ReferenceType || !parameter.Type.ReferenceMutable || parameter.Type.Element == nil {
				continue
			}
			argument, stored := a.receiverPathType(call.Arguments[index], target, shadowed)
			if !stored {
				continue
			}
			argument, wanted := dereferenceType(argument), *parameter.Type.Element
			elements := wanted.Kind == SliceType && argument.Kind == ArrayType && argument.Element != nil && wanted.Element != nil && sameConcreteType(*argument.Element, *wanted.Element)
			if wanted.Kind == GenericType || wanted.Kind == InterfaceType || elements || sameConcreteType(argument, wanted) {
				return true
			}
		}
	}
	return false
}

// receiverPathType is the declared type of self, an implicit receiver field, or
// a path of stored fields, elements and ranges below them.
// Rules: rules/declarations/impl.md — §8; rules/declarations/names_scopes_visibility.md — §17.
func (a *Analyzer) receiverPathType(expr ast.Expression, target Type, shadowed map[string]bool) (Type, bool) {
	field := func(owner Type, name string) (Type, bool) {
		owner = dereferenceType(owner)
		if declared, ok := a.types[owner.Name]; ok && len(owner.Fields) == 0 {
			owner = declared
		}
		for _, field := range owner.Fields {
			if field.Name == name {
				return field.Type, true
			}
		}
		return Type{}, false
	}
	switch expr := expr.(type) {
	case *ast.Identifier:
		if expr.Value == "self" {
			return target, true
		}
		if shadowed[expr.Value] {
			return Type{}, false
		}
		return field(target, expr.Value)
	case *ast.MemberExpression:
		owner, ok := a.receiverPathType(expr.Object, target, shadowed)
		if !ok || expr.Property == nil {
			return Type{}, false
		}
		return field(owner, expr.Property.Value)
	case *ast.IndexExpression:
		owner, ok := a.receiverPathType(expr.Left, target, shadowed)
		if !ok {
			return Type{}, false
		}
		owner = dereferenceType(owner)
		if (owner.Kind == ArrayType || owner.Kind == SliceType) && owner.Element != nil {
			return *owner.Element, true
		}
		if count := len(owner.TypeArgs); count != 0 && (owner.Name == "list" || owner.Name == "map") {
			return owner.TypeArgs[count-1], true
		}
	case *ast.SliceExpression:
		owner, ok := a.receiverPathType(expr.Left, target, shadowed)
		if owner = dereferenceType(owner); ok && (owner.Kind == ArrayType || owner.Kind == SliceType) && owner.Element != nil {
			return Type{Kind: SliceType, Element: owner.Element}, true
		}
	}
	return Type{}, false
}

// addStatementDeclarationsToShadowed tracks local declarations that hide implicit member names.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func addStatementDeclarationsToShadowed(stmt ast.Statement, shadowed map[string]bool) {
	switch stmt := stmt.(type) {
	case *ast.LetStatement:
		if stmt != nil && stmt.Name != nil {
			shadowed[stmt.Name.Value] = true
		}
	case *ast.LetGroupStatement:
		if stmt == nil {
			return
		}
		for _, let := range stmt.Lets {
			if let != nil && let.Name != nil {
				shadowed[let.Name.Value] = true
			}
		}
	}
}

// assignmentTargetUsesSelf recognizes receiver-rooted assignment targets.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func assignmentTargetUsesSelf(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.MemberExpression:
		return expressionUsesSelf(expr.Object)
	case *ast.IndexExpression:
		return assignmentTargetUsesSelf(expr.Left)
	}
	return false
}

// assignmentTargetUsesUnshadowedMember recognizes unshadowed implicit member assignment targets.
// Rules: rules/declarations/impl.md — §8; rules/declarations/properties.md — §8;
// rules/memory/borrowing.md — §7.
func assignmentTargetUsesUnshadowedMember(expr ast.Expression, memberNames map[string]bool, shadowed map[string]bool) bool {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return memberNames[expr.Value] && !shadowed[expr.Value]
	case *ast.MemberExpression:
		// A nested write through an implicit member (`_single.Value`,
		// `_entries[i].Value`) mutates the receiver like `self._single.Value`
		// (names_scopes_visibility.md § 17 lookup step 4).
		return expressionUsesSelf(expr.Object) || assignmentTargetUsesUnshadowedMember(expr.Object, memberNames, shadowed)
	case *ast.IndexExpression:
		return assignmentTargetUsesUnshadowedMember(expr.Left, memberNames, shadowed)
	}
	return false
}
