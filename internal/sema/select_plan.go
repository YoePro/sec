package sema

import "sec/internal/ast"

// SelectCandidateKind identifies a Sema-validated primitive, never a method
// inferred to be selectable from its spelling alone.
// Rules: rules/concurrency/select.md — §§11–29,54.
type SelectCandidateKind string

const (
	SelectChannelReceive       SelectCandidateKind = "Receiver.Receive"
	SelectChannelSend          SelectCandidateKind = "Sender.Send"
	SelectChannelSendRevocable SelectCandidateKind = "Sender.SendRevocable"
	SelectProcessObserverWait  SelectCandidateKind = "ProcessObserver.Wait"
	SelectTaskAwait            SelectCandidateKind = "await Task"
	SelectTaskJoin             SelectCandidateKind = "join Task"
	SelectThreadJoin           SelectCandidateKind = "join Thread"
	SelectAfter                SelectCandidateKind = "after"
	SelectDefault              SelectCandidateKind = "default"
)

// SelectPreparedOperand retains an evaluation identity and its Sema-recorded type.
// Expression refers to the analyzed AST snapshot and is a read-only identity;
// it is not an evaluated runtime value or permission to re-evaluate an operand.
// Rules: rules/concurrency/select.md — §§7(2),42,58;
// rules/compiler/semantic_ir.md — §80(11).
type SelectPreparedOperand struct {
	Role       SelectOperandRole
	Expression ast.Expression
	Type       Type
}

type SelectOperandRole string

const (
	SelectOperandReceiver SelectOperandRole = "receiver"
	SelectOperandMessage  SelectOperandRole = "message"
	SelectOperandLifetime SelectOperandRole = "lifetime"
	SelectOperandHandle   SelectOperandRole = "handle"
	SelectOperandDuration SelectOperandRole = "duration"
)

type SelectOwnershipAction string

const (
	SelectOwnershipMove  SelectOwnershipAction = "move"
	SelectOwnershipAwait SelectOwnershipAction = "await"
	SelectOwnershipJoin  SelectOwnershipAction = "join"
)

// SelectPreparedOwnership identifies the primitive's conditional source action.
// Nested ordinary calls/moves are preparation, not conditional commit actions.
// Rules: rules/concurrency/select.md — §§9,15–24,39;
// rules/compiler/semantic_ir.md — §80(11–12).
type SelectPreparedOwnership struct {
	Action SelectOwnershipAction
	Source ast.Expression
	Type   Type
}

// ResolvedSelectCandidate preserves one branch's exact ordinary contract.
// Branch is a read-only identity in the analyzed AST, including binding/body;
// only the semantic type/slice data is detached by ResolvedSelectOf.
// Rules: rules/concurrency/select.md — §§5,10,38,42,58.
type ResolvedSelectCandidate struct {
	Branch    *ast.SelectBranch
	Kind      SelectCandidateKind
	Result    Type
	Operands  []SelectPreparedOperand
	Ownership []SelectPreparedOwnership
	// ZeroDuration proves a pure constant zero timeout, not a dynamic deadline.
	ZeroDuration bool
}

// ResolvedSelectPlan retains source-ordered preparation facts for lowering.
// It supplies no target capability, actual deadline/commit state or
// executable rollback/cancellation proof. ZeroDuration retains a pure constant
// zero proof. MayWait also recognizes exact-zero bounded results without
// authorizing operand erasure. DefaultIndex is -1 when absent.
// Rules: rules/concurrency/select.md — §§5,7–9,30–37,42,58;
// rules/compiler/semantic_ir.md — §80(11–12).
type ResolvedSelectPlan struct {
	Candidates   []ResolvedSelectCandidate
	DefaultIndex int
	MayWait      bool
	HasTimeout   bool
}

// ResolvedSelectOf returns facts only for this successfully analyzed select
// identity, with detached type graphs and slices. AST identities remain owned
// by the analyzed program, like resolved call/pattern expression identities.
// Rules: rules/compiler/semantic_ir.md — §§6,80(11);
// rules/tooling/lsp.md — Snapshots.
func (a *Analyzer) ResolvedSelectOf(stmt *ast.SelectStatement) (ResolvedSelectPlan, bool) {
	if a == nil {
		return ResolvedSelectPlan{}, false
	}
	plan, ok := a.resolvedSelectPlans[stmt]
	if !ok {
		return ResolvedSelectPlan{}, false
	}
	return cloneResolvedSelectPlan(plan), true
}

// cloneResolvedSelectPlan prevents a consumer from changing a later query or
// the canonical analyzed type graphs while retaining the operand identities.
// Rules: rules/tooling/lsp.md — Snapshots; rules/compiler/semantic_ir.md — §80(11).
func cloneResolvedSelectPlan(plan ResolvedSelectPlan) ResolvedSelectPlan {
	plan.Candidates = append([]ResolvedSelectCandidate(nil), plan.Candidates...)
	for i := range plan.Candidates {
		candidate := &plan.Candidates[i]
		candidate.Result = semanticSnapshotType(candidate.Result)
		candidate.Operands = append([]SelectPreparedOperand(nil), candidate.Operands...)
		for j := range candidate.Operands {
			candidate.Operands[j].Type = semanticSnapshotType(candidate.Operands[j].Type)
		}
		candidate.Ownership = append([]SelectPreparedOwnership(nil), candidate.Ownership...)
		for j := range candidate.Ownership {
			candidate.Ownership[j].Type = semanticSnapshotType(candidate.Ownership[j].Type)
		}
	}
	return plan
}

// resolveSelectPreparation records validated preparation before selected bodies
// can change the flow state. No operand is inferred or executed by this query.
// Rules: rules/concurrency/select.md — §§5,7–10,18–26,30–34,42;
// rules/compiler/semantic_ir.md — §80(11).
func (a *Analyzer) resolveSelectPreparation(prepared []*preparedSelectBranch) (ResolvedSelectPlan, bool) {
	plan := ResolvedSelectPlan{DefaultIndex: -1, MayWait: true}
	for _, item := range prepared {
		if !item.selectable || item.result.Kind == InvalidType {
			return ResolvedSelectPlan{}, false
		}
		candidate := ResolvedSelectCandidate{Branch: item.branch, Result: item.result}
		appendOperand := func(role SelectOperandRole, expr ast.Expression) bool {
			typ, ok := a.ResolvedTypeOf(expr)
			if !ok || typ.Kind == InvalidType {
				return false
			}
			candidate.Operands = append(candidate.Operands, SelectPreparedOperand{Role: role, Expression: expr, Type: typ})
			return true
		}
		switch item.branch.Kind {
		case ast.SelectDefaultBranch:
			candidate.Kind = SelectDefault
			plan.DefaultIndex, plan.MayWait = len(plan.Candidates), false
		case ast.SelectTimeoutBranch:
			candidate.Kind, plan.HasTimeout = SelectAfter, true
			if !appendOperand(SelectOperandDuration, item.branch.Value) {
				return ResolvedSelectPlan{}, false
			}
			// Use the canonical conversion proof, never the spelling or a second
			// inference/evaluation of the source operand. Dynamic durations keep
			// their ordinary runtime boundary.
			if conversion, ok := a.DurationConversionPlanOf(item.branch.Value); ok {
				candidate.Operands[0].Type, _ = a.CoreDurationType()
				candidate.ZeroDuration = conversion.Proof == DurationConversionConstant && conversion.Nanoseconds != nil && conversion.Nanoseconds.Sign() == 0
				// A bounded result can be known zero without pure evaluation.
				// Only readiness changes; ZeroDuration still guards erasure.
				if sign, proven := selectTimeoutSign(conversion); proven && sign == 0 {
					plan.MayWait = false
				}
			}
		case ast.SelectJoinBranch:
			if !appendOperand(SelectOperandHandle, item.branch.Value) {
				return ResolvedSelectPlan{}, false
			}
			if isTaskType(candidate.Operands[0].Type) {
				candidate.Kind = SelectTaskJoin
			} else if isThreadType(candidate.Operands[0].Type) {
				candidate.Kind = SelectThreadJoin
			} else {
				return ResolvedSelectPlan{}, false
			}
		case ast.SelectOperationBranch:
			if await, ok := item.branch.Value.(*ast.AwaitExpression); ok {
				candidate.Kind = SelectTaskAwait
				if !appendOperand(SelectOperandHandle, await.Value) {
					return ResolvedSelectPlan{}, false
				}
			} else {
				call, ok := item.branch.Value.(*ast.CallExpression)
				if !ok {
					return ResolvedSelectPlan{}, false
				}
				member, ok := call.Callee.(*ast.MemberExpression)
				if !ok || member.Property == nil {
					return ResolvedSelectPlan{}, false
				}
				receiver, ok := a.compilerKnownReceiverType(member.Object)
				if !ok || !IsSelectableMember(receiver, member.Property.Value) {
					return ResolvedSelectPlan{}, false
				}
				candidate.Operands = append(candidate.Operands, SelectPreparedOperand{Role: SelectOperandReceiver, Expression: member.Object, Type: receiver})
				switch {
				case isReceiverType(dereferenceType(receiver)):
					candidate.Kind = SelectChannelReceive
				case isProcessObserverType(dereferenceType(receiver)):
					candidate.Kind = SelectProcessObserverWait
				case isSenderType(dereferenceType(receiver)) && member.Property.Value == "SendRevocable":
					candidate.Kind = SelectChannelSendRevocable
				case isSenderType(dereferenceType(receiver)) && member.Property.Value == "Send":
					candidate.Kind = SelectChannelSend
				default:
					return ResolvedSelectPlan{}, false
				}
				for i, argument := range call.Arguments {
					role := SelectOperandMessage
					if i == 1 {
						role = SelectOperandLifetime
					}
					if !appendOperand(role, argument) {
						return ResolvedSelectPlan{}, false
					}
				}
			}
		default:
			return ResolvedSelectPlan{}, false
		}
		for _, commit := range item.commits {
			value := explicitMoveSource(commit.value)
			typ, ok := a.ResolvedTypeOf(value)
			if !ok || typ.Kind == InvalidType {
				return ResolvedSelectPlan{}, false
			}
			if commit.kind == selectCommitMove && !requiresOwnershipTransfer(typ) {
				continue
			}
			action := SelectOwnershipMove
			if commit.kind == selectCommitAwait {
				action = SelectOwnershipAwait
			}
			if commit.kind == selectCommitJoin {
				action = SelectOwnershipJoin
			}
			candidate.Ownership = append(candidate.Ownership, SelectPreparedOwnership{Action: action, Source: value, Type: typ})
		}
		plan.Candidates = append(plan.Candidates, candidate)
	}
	return cloneResolvedSelectPlan(plan), true
}
