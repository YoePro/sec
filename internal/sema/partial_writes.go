package sema

import (
	"math/big"

	"sec/internal/ast"
)

// ResolvedPartialWrite is the checked-mutation plan of an assignment to a part
// of one or more constrained values: an element, a field, or something below
// one. Every consumer forms the destination Place, evaluates the right side,
// checks the containers in this order against the state the write would leave,
// and only then commits. A failed check leaves the destination as it was.
// Rules: rules/types/contracts.md — §§ 17.1, 17.3.
type ResolvedPartialWrite struct {
	// Containers are the constrained values around the part, innermost first.
	Containers []ResolvedPartialContainer
}

// ResolvedPartialContainer is one constrained value a partial write may break.
// Rules: rules/types/contracts.md — §§ 17.1(2), 17.3(1), 17.3(3).
type ResolvedPartialContainer struct {
	// Container denotes the constrained value, or is nil for the receiver of a
	// field named without `self.`; Part is the step directly below it on the
	// path to the destination.
	Container, Part ast.Expression
	Type            Type
	// Predicates are the contracts the write can break, in their canonical
	// order; the others hold for every value of the part.
	Predicates []ResolvedContractPredicate
	// Unavailable names a check without a runtime plan.
	Unavailable string
}

// ResolvedPartialWriteOf returns the checked-mutation plan of an assignment to
// a part of a constrained value; it never makes one.
// Rules: rules/types/contracts.md — § 17.1.
func (a *Analyzer) ResolvedPartialWriteOf(stmt *ast.AssignmentStatement) (ResolvedPartialWrite, bool) {
	if a == nil || stmt == nil {
		return ResolvedPartialWrite{}, false
	}
	plan, ok := a.partialWrites[stmt]
	if !ok {
		return ResolvedPartialWrite{}, false
	}
	containers := append([]ResolvedPartialContainer(nil), plan.Containers...)
	for index := range containers {
		containers[index].Predicates = cloneContractPredicates(containers[index].Predicates)
	}
	return ResolvedPartialWrite{Containers: containers}, true
}

// recordPartialWrite publishes the checks of an assignment that changes a part
// of a constrained value, with the same failure model as a write of the whole
// value: a ContractFailure panic without try, its error channel with it.
// Rules: rules/types/contracts.md — §§ 12, 17.1(1)-(3), 17.3; rules/errors/panic.md — ContractFailure.
func (a *Analyzer) recordPartialWrite(stmt *ast.AssignmentStatement, allowFallible bool) {
	delete(a.partialWrites, stmt)
	plan := ResolvedPartialWrite{}
	for target := stmt.Target; ; {
		var base ast.Expression
		switch step := target.(type) {
		case *ast.IndexExpression:
			base = step.Left
		case *ast.Identifier:
			// A field named without `self.` is a part of the receiver.
			if use, receiver := a.implicitReceiverUses[step]; receiver && use.Field.OwnerType.Kind == StructType && !a.initializesReceiver(nil) {
				if entry, affected := a.partialContainer(nil, step, use.Field.OwnerType); affected {
					plan.Containers = append(plan.Containers, entry)
				}
			}
		case *ast.MemberExpression:
			if _, known := a.expressionTypes[step.Object]; !known {
				// A type or module name holds no value around the part.
				break
			}
			if !a.storedFieldStep(step) {
				return
			}
			base = step.Object
		}
		if base == nil {
			break
		}
		container, known := a.expressionTypes[base]
		if !known {
			break
		}
		behindReference := container.Kind == ReferenceType && container.Element != nil
		if behindReference {
			container = *container.Element
		}
		if container.Kind == SliceType || container.Kind == StringViewType {
			break
		}
		if entry, affected := a.partialContainer(base, target, container); affected && !a.initializesReceiver(base) {
			plan.Containers = append(plan.Containers, entry)
		}
		if behindReference {
			// What lies outside the reference only holds it.
			break
		}
		target = base
	}
	if len(plan.Containers) == 0 {
		return
	}
	if a.partialWrites == nil {
		a.partialWrites = map[*ast.AssignmentStatement]ResolvedPartialWrite{}
	}
	a.partialWrites[stmt] = plan
	if allowFallible {
		a.markContractedTryTarget(stmt)
		return
	}
	a.recordContractCheckEffect(expressionToken(stmt.Target), "write to "+stmt.Target.String(), plan.Containers[0].Type)
}

// initializesReceiver reports the receiver of an init, or nil for the receiver
// of a field named without `self.`: its parts are still being given their first
// values, and the complete value is checked where the construction ends.
// Rules: rules/types/contracts.md — §§ 5(4)–(5).
func (a *Analyzer) initializesReceiver(container ast.Expression) bool {
	if a.currentInitializer == nil || a.inLambda {
		return false
	}
	if container == nil {
		return true
	}
	identifier, ok := container.(*ast.Identifier)
	return ok && a.implicitReceiverUses[identifier].Self
}

// storedFieldStep reports a member step that names storage of its object; a
// property setter checks what it stores itself.
// Rules: rules/types/contracts.md — §§ 17.1(1), 17.2(4).
func (a *Analyzer) storedFieldStep(member *ast.MemberExpression) bool {
	if _, property := a.lookupPropertyOnMember(member); property {
		return false
	}
	plan, ok := a.ResolvedStructMemberOf(member)
	return !ok || plan.Kind == MemberStoredField
}

// partialContainer plans the checks of one value around a written part. The
// length of a sequence does not change, and a fixed array of one element is
// always unique.
// Rules: rules/types/contracts.md — §§ 9(4), 9(8), 17.1(2), 17.1(6).
func (a *Analyzer) partialContainer(container, part ast.Expression, typ Type) (ResolvedPartialContainer, bool) {
	entry := ResolvedPartialContainer{Container: container, Part: part, Type: typ}
	for index, contract := range typ.Contracts {
		single := typ
		single.Contracts = []Contract{contract}
		if _, affected := contractChangedBy(single, contractChange{Values: true}); !affected {
			continue
		}
		carrier := a.namedRepresentation(typ)
		if length, fixed := FixedArrayLength(carrier); fixed && length.Cmp(big.NewInt(1)) <= 0 {
			if marker, ok := contract.(MarkerContract); ok && marker.Name == "unique" {
				continue
			}
		} else if carrier.Kind == ArrayType && !fixed {
			entry.Unavailable = contractProofKind(contract) + " contract of " + typeDisplayName(typ) + " without a fixed length"
		}
		predicate, unavailable := a.aggregateContractPredicate(typ, index)
		if unavailable != "" {
			entry.Unavailable = unavailable
		}
		entry.Predicates = append(entry.Predicates, predicate)
	}
	return entry, len(entry.Predicates) != 0
}
