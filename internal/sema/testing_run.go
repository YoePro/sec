package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// TestResultTypeName is the compiler-known nominal type of a subtest result.
const TestResultTypeName = "testing.TestResult"

// testResultValues are the TestResult cases in canonical order; their
// ordinals equal the outcome encoding of the test harness (Passed 0,
// Failed 1, Skipped 2).
var testResultValues = []string{"Passed", "Failed", "Skipped"}

// TestResultType is the compiler-known testing.TestResult enum returned by
// testing.Run. It exists only in a TestCompilationPlan.
//
// Rules:
//   - rules/tooling/testing.md — §11.4 "Canonical 0.1 surface", §22.6 "Result"
func TestResultType() Type {
	return Type{
		Name: TestResultTypeName, Module: "testing", Kind: EnumType, Named: true, Declared: true,
		Underlying: "uint8", EnumValues: append([]string(nil), testResultValues...),
		EnumConsts: builtinEnumConsts(testResultValues), EnumDefault: "Passed",
	}
}

// syncTestingTypes makes testing.TestResult visible exactly in a
// TestCompilationPlan; a production plan never sees it.
// Rules: rules/tooling/testing.md — §§3.1, 11.4, 26.1.
func (a *Analyzer) syncTestingTypes() {
	if a.types == nil {
		return
	}
	if a.CompilationMode() == CompilationTest {
		a.types[TestResultTypeName] = TestResultType()
		return
	}
	delete(a.types, TestResultTypeName)
}

// inferTestingRun validates testing.Run(name, body): name is a runtime
// string and body a parameterless void lambda, analyzed as a nested
// invocation of the current test whose terminations, failures and
// propagated errors end the subtest, not the parent. The call returns
// testing.TestResult; ignoring it is legal. A body that is not a lambda
// literal is an implementation limit for now.
//
// Rules:
//   - rules/tooling/testing.md — §§22.2–22.6 "testing.Run", "Runtime name",
//     "Nested invocation context", "Synchronous execution", "Result"
//   - rules/analysis/call_graph.md — "Call-site record" (synchronous closure call)
func (a *Analyzer) inferTestingRun(expr *ast.CallExpression, member *ast.MemberExpression, display expressionValue) (Type, expressionValue, bool) {
	invalid := func() (Type, expressionValue, bool) { return Type{Kind: InvalidType}, display, true }
	if len(expr.Arguments) != 2 {
		for _, argument := range expr.Arguments {
			a.inferExpression(argument)
		}
		a.addErrorAtTokenWithID(member.Property.Token, diagnostics.InvalidTestingRunArguments,
			"testing.Run expects a string name and a subtest body, got %d arguments", len(expr.Arguments))
		return invalid()
	}
	name, body := expr.Arguments[0], expr.Arguments[1]
	stringType := a.types["string"]
	nameType, _ := a.inferExpressionWithExpected(name, stringType)
	valid := nameType.Kind != InvalidType
	if valid && !a.canInitialize(stringType, nameType, name) {
		a.addErrorAtTokenWithID(expressionToken(name), diagnostics.InvalidTestingRunArguments,
			"testing.Run name must be string, got %s", typeDisplayName(nameType))
		valid = false
	}
	lambda, literal := body.(*ast.LambdaExpression)
	if !literal || lambda == nil {
		a.inferExpression(body)
		a.reportCapabilityUnavailable(expressionToken(body),
			"Write the subtest body as a lambda literal: testing.Run(name, fn() void { ... }).",
			"a testing.Run body that is not a lambda literal is not implemented yet")
		return invalid()
	}
	if len(lambda.Parameters) != 0 || lambda.ReturnType != nil && lambda.ReturnType.Name != "void" {
		a.addErrorAtTokenWithID(lambda.Token, diagnostics.InvalidTestingRunArguments,
			"testing.Run body must be a parameterless callable without a result")
		return invalid()
	}
	a.subtestBodies[lambda] = a.currentTest
	bodyType, _ := a.inferExpression(lambda)
	if bodyType.Kind == InvalidType || !valid {
		return invalid()
	}
	if identity, ok := a.resolvedCallableIdentities[lambda]; ok {
		a.noteStaticWriteCall("testing.Run", member.Property.Token)
		a.callGraph.addTargetSetCall(a.currentCallable, exactCallableTargetSet(identity.Body), member.Property.Token, CallDispatchClosure, CallExecutionSynchronous)
	}
	a.resolvedTestingOperations[expr] = ResolvedTestingOperation{Kind: TestingOperationRun, Test: a.currentTest, Name: name, Body: lambda}
	return TestResultType(), display, true
}

// IsSubtestBody reports whether a lambda is the body of a testing.Run.
// Rules: rules/tooling/testing.md — §22.4.
func (a *Analyzer) IsSubtestBody(lambda *ast.LambdaExpression) bool {
	if a == nil || lambda == nil {
		return false
	}
	_, ok := a.subtestBodies[lambda]
	return ok
}

// ResolvedSubtestCleanupPlanOf returns the cleanup plan of a subtest body's
// invocation: its terminations, bare returns and propagated errors are
// cleanup-running exits of the subtest (testing.md §§ 21, 22.4–22.5).
func (a *Analyzer) ResolvedSubtestCleanupPlanOf(lambda *ast.LambdaExpression) (ResolvedCleanupPlan, bool) {
	if !a.IsSubtestBody(lambda) {
		return ResolvedCleanupPlan{}, false
	}
	identity, ok := a.resolvedCallableIdentities[lambda]
	if !ok {
		return ResolvedCleanupPlan{}, false
	}
	return a.resolvedCleanupPlanOfInvocation(CallableID(identity.Body))
}

// recordSubtestOwnedCaptures registers, when the root scope of a subtest
// body opens, each owned move capture whose type needs destruction. The
// subtest is synchronous and its environment never escapes testing.Run, so
// the environment field is owned by the subtest invocation like an owned
// by-value parameter: activated at entry and destroyed at every subtest exit
// after the body's own cleanup unless the body moved it out.
// Rules: rules/tooling/testing.md — § 22.4; rules/declarations/lambda-functions.md — §§ 17–18, 23;
// rules/memory/destruction.md — §§ 6.1, 9.2.
func (a *Analyzer) recordSubtestOwnedCaptures(block *ast.BlockStatement, root CleanupScopeID) {
	if root == 0 || a.summaryPass {
		return
	}
	for lambda := range a.subtestBodies {
		if lambda.Body != block {
			continue
		}
		var owned []ownedCleanupParameter
		for _, capture := range lambda.Captures {
			if capture.Name == nil || capture.Mode != ast.LambdaCaptureMove {
				continue
			}
			symbol, ok := a.symbols.lookup(capture.Name.Value)
			if !ok || symbol.Type.Kind == InvalidType || !mayRequireDestruction(symbol.Type) {
				continue
			}
			binding := a.bindingIDs[sourceTokenLocation(symbol.Token)]
			place, ok := a.rootPlace(capture.Name.Value)
			if binding == 0 || !ok {
				continue
			}
			owned = append(owned, ownedCleanupParameter{registration: ResolvedOwnedCleanupRegistration{
				Action: a.cleanupIdentities.owned(binding, capture.Name.Token),
				Scope:  root, Invocation: a.currentCallable,
				Binding: binding, Place: cloneSlicePlanPlace(place),
				Activation:  CleanupAtFunctionEntry,
				Destruction: ResolveDestructionPlans(symbol.Type),
			}, source: capture.Name.Token})
		}
		a.subtestOwnedCaptures[lambda] = owned
		return
	}
}

// ResolvedSubtestOwnedCapturesOf returns the entry registrations of a
// subtest body's owned move captures, in capture order, detached from
// analysis state.
// Rules: rules/tooling/testing.md — § 22.4; rules/memory/destruction.md — § 6.1.
func (a *Analyzer) ResolvedSubtestOwnedCapturesOf(lambda *ast.LambdaExpression) []ResolvedOwnedCleanupRegistration {
	if a == nil {
		return nil
	}
	var registrations []ResolvedOwnedCleanupRegistration
	for _, capture := range a.subtestOwnedCaptures[lambda] {
		registrations = append(registrations, cloneOwnedCleanupRegistration(capture.registration))
	}
	return registrations
}

// recordSubtestBorrowCaptureFacts publishes, for a ref or ref mut capture of
// a lambda, the facts of the capture holder as the body sees it: a
// caller-owned borrow received as a reference parameter, like
// recordReferenceParameterFacts. A closure cannot outlive its borrows, and a
// subtest's end when testing.Run returns (lambda-functions.md §§ 19–20, 23).
// Rules: rules/tooling/testing.md — § 22.4;
// rules/mlir/packages/sec-mlir-dialect_package15.md — § 59 "Reference parameters".
func (a *Analyzer) recordSubtestBorrowCaptureFacts(lambda *ast.LambdaExpression, capture ast.LambdaCapture, holder Symbol) {
	if a.summaryPass || lambda == nil || capture.Name == nil || holder.Type.Kind != ReferenceType || holder.Type.Element == nil {
		return
	}
	place, ok := a.resolvePlace(&ast.Identifier{Token: capture.Name.Token, Value: capture.Name.Value})
	if !ok {
		return
	}
	place.RootKind = PlaceRootParameter
	place.Type = *holder.Type.Element
	a.subtestBorrowCaptureFacts[sourceTokenLocation(capture.Name.Token)] = a.referenceFactsForPlace(place, holder.Type.ReferenceMutable, capture.Name.Token)
}

// ResolvedSubtestBorrowCaptureFactsOf returns the callee-side reference
// facts of one borrow capture of a lambda.
// Rules: rules/tooling/testing.md — § 22.4; rules/declarations/lambda-functions.md — §§ 19–20.
func (a *Analyzer) ResolvedSubtestBorrowCaptureFactsOf(capture *ast.Identifier) (ReferenceFacts, bool) {
	if a == nil || capture == nil {
		return ReferenceFacts{}, false
	}
	facts, ok := a.subtestBorrowCaptureFacts[sourceTokenLocation(capture.Token)]
	return cloneReferenceFacts(facts), ok
}
