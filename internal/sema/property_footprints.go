package sema

import (
	"reflect"

	"sec/internal/ast"
)

// receiverFootprint names the stored fields of the receiver that an accessor
// or method can read, write or refer to, in its body or through the members it
// calls. A nil footprint is unknown and stands for the whole receiver.
//
// Rules: rules/memory/borrowing.md — § 13.3(2).
type receiverFootprint struct {
	fields map[string]bool
}

// footprintBody is one instance member body while the footprints are solved.
type footprintBody struct {
	accessor *Function
	fields   map[string]bool
	callees  map[string]bool
	whole    bool
}

// resolvePropertyFootprints computes which stored fields every property
// accessor can touch, through the properties and methods of the same type it
// uses. A body that uses self as a value, unsafe code, assembly or a member
// without a known body may touch the whole receiver.
//
// Rules:
//   - rules/memory/borrowing.md — § 13.3(1)-(2)
//   - rules/declarations/properties.md — §§ 4, 8, 14
func (a *Analyzer) resolvePropertyFootprints(program *ast.Program) {
	if program == nil {
		return
	}
	bodies := map[string][]*footprintBody{}
	for _, statement := range program.Statements {
		impl, ok := statement.(*ast.ImplStatement)
		if !ok || impl == nil || !a.validImplStatements[impl] || impl.Target == nil {
			continue
		}
		target, ok := a.types[impl.Target.Name]
		if !ok || target.Kind != StructType {
			continue
		}
		add := func(name string, accessor *Function, block *ast.BlockStatement) {
			body := a.footprintBodyOf(target, block)
			body.accessor = accessor
			key := target.Name + "." + name
			bodies[key] = append(bodies[key], body)
		}
		for _, member := range impl.Members {
			switch member := member.(type) {
			case *ast.PropertyDeclaration:
				if member == nil || member.Name == nil || member.Static {
					continue
				}
				property, found := lookupPropertyByToken(target, member.Name.Value, member.Name.Token)
				if !found {
					continue
				}
				if property.GetterCallable != nil {
					add(property.Name, property.GetterCallable, member.Getter)
				}
				if property.SetterCallable != nil && member.Setter != nil {
					add(property.Name, property.SetterCallable, member.Setter.Body)
				}
			case *ast.FunctionDeclaration:
				if member != nil && member.Name != nil {
					add(member.Name.Value, nil, member.Body)
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, group := range bodies {
			for _, body := range group {
				changed = body.include(bodies) || changed
			}
		}
	}
	for _, group := range bodies {
		for _, body := range group {
			if body.accessor == nil {
				continue
			}
			body.accessor.footprint = nil
			if !body.whole {
				body.accessor.footprint = &receiverFootprint{fields: body.fields}
			}
		}
	}
}

// include adds what the members a body uses can touch, and reports a change.
// Rules: rules/memory/borrowing.md — § 13.3(2).
func (body *footprintBody) include(bodies map[string][]*footprintBody) bool {
	if body.whole {
		return false
	}
	changed := false
	for name := range body.callees {
		group := bodies[name]
		if len(group) == 0 {
			body.whole = true
			return true
		}
		for _, callee := range group {
			if callee.whole {
				body.whole = true
				return true
			}
			for field := range callee.fields {
				if !body.fields[field] {
					body.fields[field], changed = true, true
				}
			}
		}
	}
	return changed
}

// footprintBodyOf collects the members of target that one body names, with or
// without `self.`. A local that shares a member's name only widens the result.
// Rules: rules/memory/borrowing.md — § 13.3(2); rules/declarations/impl.md — § 8.
func (a *Analyzer) footprintBodyOf(target Type, block *ast.BlockStatement) *footprintBody {
	body := &footprintBody{fields: map[string]bool{}, callees: map[string]bool{}}
	if block == nil {
		body.whole = true
		return body
	}
	member := func(name string, explicit bool) {
		key := target.Name + "." + name
		_, property := lookupProperty(target, name)
		if _, stored := lookupStructField(target, name); stored {
			body.fields[name] = true
		} else if property || len(a.functions[key]) != 0 {
			body.callees[key] = true
		} else if explicit {
			body.whole = true
		}
	}
	// The names after a dot, and the self before one, are not bare uses.
	selected := map[*ast.Identifier]bool{}
	walkASTValue(reflect.ValueOf(block), func(node any) {
		switch node := node.(type) {
		case *ast.MemberExpression:
			if node == nil || node.Property == nil {
				return
			}
			selected[node.Property] = true
			if object, ok := node.Object.(*ast.Identifier); ok && object != nil && object.Value == "self" {
				selected[object] = true
				member(node.Property.Value, true)
			}
		case *ast.CallExpression:
			// A member the compiler supplies has no body to read.
			if node == nil {
				return
			}
			if callee, ok := node.Callee.(*ast.Identifier); ok && callee != nil {
				_, known := a.types[callee.Value]
				_, stored := lookupStructField(target, callee.Value)
				if !known && !stored && len(a.functions[callee.Value]) == 0 && len(a.functions[target.Name+"."+callee.Value]) == 0 {
					body.whole = true
				}
			}
		case *ast.UnsafeStatement, *ast.AsmStatement:
			body.whole = true
		}
	})
	walkASTValue(reflect.ValueOf(block), func(node any) {
		identifier, ok := node.(*ast.Identifier)
		if !ok || identifier == nil || selected[identifier] {
			return
		}
		if identifier.Value == "self" {
			body.whole = true
			return
		}
		member(identifier.Value, false)
	})
	return body
}

// touchedFields is what reading or writing a property can touch: the getter
// and the setter together, or nil when either is unknown.
// Rules: rules/memory/borrowing.md — § 13.3(2).
func touchedFields(property Property) *receiverFootprint {
	touched := &receiverFootprint{fields: map[string]bool{}}
	for _, accessor := range []*Function{property.GetterCallable, property.SetterCallable} {
		if accessor == nil {
			continue
		}
		if accessor.footprint == nil {
			return nil
		}
		for field := range accessor.footprint.fields {
			touched.fields[field] = true
		}
	}
	if property.GetterCallable == nil && property.SetterCallable == nil {
		return nil
	}
	return touched
}

// membersAreDisjoint proves that a property and a stored field, or two
// properties, of one receiver touch no field in common.
// Rules: rules/memory/borrowing.md — §§ 13.1(1), 13.3(2).
func membersAreDisjoint(left, right PlaceProjection) bool {
	if left.Overlapping || right.Overlapping {
		return false
	}
	fields := func(projection PlaceProjection) (map[string]bool, bool) {
		switch projection.Kind {
		case PlaceField:
			return map[string]bool{projection.Name: true}, true
		case PlaceProperty:
			if projection.touched != nil {
				return projection.touched.fields, true
			}
		}
		return nil, false
	}
	leftFields, leftKnown := fields(left)
	rightFields, rightKnown := fields(right)
	if !leftKnown || !rightKnown {
		return false
	}
	for field := range leftFields {
		if rightFields[field] {
			return false
		}
	}
	return true
}
