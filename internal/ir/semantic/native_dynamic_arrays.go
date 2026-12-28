package semantic

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/sema"
)

// moduleMentionsDynamicArray reports whether the requested module's own
// source spells an owning dynamic array type `T[]` or calls a string
// producer of one. An owner declared, passed or returned there is spelled so; the core and standard library
// sources of the program never decide it, so a module without owners keeps
// the pre-P17 native shape.
// Rules: rules/collections/collections.md — § 3; rules/memory/layout.md — § 21(7).
func moduleMentionsDynamicArray(program *ast.Program, identity string) bool {
	found, module := false, ""
	for _, statement := range program.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok {
			module = declaration.Path
			continue
		}
		if module != identity {
			continue
		}
		_ = walk.Inspect(statement, func(node any) error {
			switch node := node.(type) {
			case *ast.TypeReference:
				found = found || node.Slice && node.ElementType != nil && !node.Ref && !node.MutableRef ||
					node.Name == "list" && len(node.TypeArgs) == 1
			case *ast.MemberExpression:
				// The compiler-known string producers yield an owner no type
				// need spell (compiler_known_members.md §§ 47-49).
				if node.Property != nil {
					switch node.Property.Value {
					case "ToByteArray", "ToCharArray", "ToRuneArray":
						found = true
					case "WithCapacity":
						// `list[T].WithCapacity(n)` (collections.md § 13.12).
						found = found || namesList(node)
					}
				}
			}
			return nil
		})
		if found {
			return true
		}
	}
	return false
}

// namesList reports an associated member of `list[T]`.
// Rules: rules/collections/collections.md — § 13.12.
func namesList(member *ast.MemberExpression) bool {
	owner := member.Object
	if index, indexed := owner.(*ast.IndexExpression); indexed {
		owner = index.Left
	}
	name, ok := owner.(*ast.Identifier)
	return ok && name.Value == "list"
}

// lowersDynamicArrays reports whether this build lowers owning dynamic
// arrays: from package 18, or earlier with BuildOptions.NativeDynamicArrays
// in a module that spells one and whose target provides an allocation
// context for their backing.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 4-7, 52;
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 27.
func (b *builder) lowersDynamicArrays() bool {
	return b.maxPackage >= dynamicArrayLoweringPackage || b.nativeDynamicArrays
}

// nativeDynamicArrayElement reports an element the native build stores in a
// dynamic-array backing: a trivially destructible value, or one whose
// destruction ends in Arena releases through structs, fixed arrays, active
// variants and owning dynamic arrays, or runs a custom free
// (sec-lower-destruction). A reference element keeps a named boundary.
// Rules: rules/memory/layout.md — §§ 21(3), 21(7); rules/memory/destruction.md — §§ 13, 16-17;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 28-31.
func (b *builder) nativeDynamicArrayElement(element sema.Type) bool {
	if element.Kind == sema.ReferenceType {
		return false
	}
	if b.triviallyDestructible(element) {
		return true
	}
	plans := sema.ResolveDestructionPlans(b.concreteType(element))
	for _, id := range plans.IDs() {
		plan, ok := plans.Plan(id)
		if !ok || plan.Unsupported != "" ||
			plan.Kind == sema.DestructionCollection || plan.Kind == sema.DestructionResource && plan.Resource != "Arena" {
			return false
		}
	}
	return true
}
