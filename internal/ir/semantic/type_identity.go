package semantic

import (
	"errors"
	"fmt"
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// semanticIdentity retains declaration provenance and complete concrete source
// arguments. It never infers source identity from fields or physical layout.
// Rules: rules/types/types.md — Type identity, Generic and parameterized types;
// rules/compiler/semantic_ir.md — nominal and generic type identity.
func (b *builder) semanticIdentity(t sema.Type) (string, string) {
	module := t.Module
	if module == "" {
		if t.Intrinsic {
			module = "core"
		} else {
			module = b.module.Identity
		}
	}
	identity := module + "::" + declarationName(module, t.Name)
	if len(t.TypeArgs) != 0 && !t.FixedNamedArguments {
		parts := make([]string, len(t.TypeArgs))
		for index, argument := range t.TypeArgs {
			parts[index] = canonicalSemaType(argument)
		}
		identity += "<" + strings.Join(parts, ",") + ">"
	}
	return module, identity
}

// canonicalSemaType recursively retains nominal argument identities, including
// nested specializations, callable contracts, sequence authority and constant
// shape parameters. Fixed carrier arguments on a nongeneric named declaration
// do not create source generic parameters.
// Rules: rules/types/types.md — Type identity, Named types, Generic and
// parameterized types, Arrays, References, Function types.
func canonicalSemaType(t sema.Type) string {
	// A function type's display spelling is not its identity: nested nominal
	// modules, capability and variadic shape must survive independently of it.
	if !t.Named && t.Kind == sema.ForeignFunctionType {
		parameters := make([]string, 0, len(t.FunctionParameterTypes)+1)
		for _, parameter := range t.FunctionParameterTypes {
			parameters = append(parameters, canonicalSemaType(parameter))
		}
		if t.FunctionCVariadic {
			parameters = append(parameters, "...")
		}
		result := "<unresolved>"
		if t.FunctionReturnType != nil {
			result = canonicalSemaType(*t.FunctionReturnType)
		}
		return "c::fn(" + strings.Join(parameters, ",") + ") " + result
	}
	if !t.Named && t.Kind == sema.FunctionType {
		parameters := make([]string, len(t.FunctionParameterTypes))
		for index, parameter := range t.FunctionParameterTypes {
			parameters[index] = canonicalSemaType(parameter)
			if sema.FunctionParameterIsConsuming(t, index) {
				parameters[index] = "->" + parameters[index]
			}
		}
		if t.FunctionVariadic && len(parameters) > 0 {
			parameters[len(parameters)-1] = "..." + parameters[len(parameters)-1]
		}
		capability := ""
		switch t.FunctionCapability {
		case sema.CallableMutable:
			capability = "mut "
		case sema.CallableConsuming:
			capability = "-> "
		}
		result := "<unresolved>"
		if t.FunctionReturnType != nil {
			result = canonicalSemaType(*t.FunctionReturnType)
		}
		return capability + "fn(" + strings.Join(parameters, ",") + ") " + result
	}
	// Structural carriers must recurse into semantic elements: their display
	// names omit the declaring module of a nested nominal type.
	if !t.Named && t.Element != nil {
		switch t.Kind {
		case sema.ReferenceType:
			prefix := "ref "
			if t.ReferenceMutable {
				prefix = "ref mut "
			}
			return prefix + canonicalSemaType(*t.Element)
		case sema.ArrayType:
			if length, fixed := sema.FixedArrayLength(t); fixed {
				return canonicalSemaType(*t.Element) + "[" + length.String() + "]"
			}
			return "own " + canonicalSemaType(*t.Element) + "[]"
		case sema.SliceType:
			if t.ReferenceMutable {
				return "mut " + canonicalSemaType(*t.Element) + "[]"
			}
			return canonicalSemaType(*t.Element) + "[]"
		case sema.VariadicPackType:
			return "pack(" + canonicalSemaType(*t.Element) + ")"
		}
	}
	name := t.Name
	if t.Module != "" && (t.Named || t.Declared) {
		name = t.Module + "::" + declarationName(t.Module, name)
	}
	if t.FixedNamedArguments {
		return name
	}
	if len(t.TypeArgs) > 0 || len(t.ConstArgs) > 0 {
		args := make([]string, 0, len(t.TypeArgs)+len(t.ConstArgs))
		for _, arg := range t.TypeArgs {
			args = append(args, canonicalSemaType(arg))
		}
		for _, arg := range t.ConstArgs {
			args = append(args, fmt.Sprint(arg))
		}
		return name + "<" + strings.Join(args, ",") + ">"
	}
	return name
}

// locateUnsupportedType retains the signature's source location when a type
// family has no Semantic IR representation, without changing source validity.
// Rules: rules/compiler/semantic_ir.md — §90 Source locations;
// rules/compiler/compiler_pipeline.md — unsupported lowering diagnostics.
func locateUnsupportedType(err error, token lexer.Token) error {
	var unsupported *UnsupportedFeatureError
	if errors.As(err, &unsupported) && unsupported.Location.Line == 0 {
		copy := *unsupported
		copy.Location = location(token)
		return &copy
	}
	return err
}

// functionID projects a Sema-selected declaration's complete parameter types
// into the same key used at its definition and calls. Sema's qualified Name
// already includes the impl owner. Return type and consuming parameter mode do
// not distinguish source overloads; concrete generic arguments are supplied by
// the specialization producer instead of re-running overload resolution. Native
// variadic shape is an input signature dimension, independently of ABI lowering.
// Rules: rules/declarations/functions.md — §§11,19–20,28,36;
// rules/compiler/semantic_ir.md — §61(1–4).
func functionID(f sema.Function, types *TypeTable) FunctionID {
	declared := sema.DeclaredParameters(f)
	parts := make([]string, len(declared), len(declared)+1)
	for i, p := range declared {
		parts[i] = canonicalSemaType(p.Type)
		if p.Variadic {
			parts[i] = "..." + parts[i]
		}
	}
	if f.CVariadic {
		parts = append(parts, "...")
	}
	// Imported module sources are assembled with module-qualified
	// declaration names (`util.Twice`); the canonical identity is the same
	// one the declaring module's own Semantic IR uses (`util::Twice(int)`).
	// Rules: rules/compiler/semantic_ir.md — §§ 5(1), 6.
	return FunctionID(f.Module + "::" + callableName(f.Module, f.Name) + "(" + strings.Join(parts, ",") + ")")
}

// declarationName is a declaration's own name within its module. Imported
// module sources are assembled with module-qualified names (`util.Twice`,
// `util.Counter`); the canonical identity is the one the declaring module's
// own Semantic IR uses (`util::Twice`, `util::Counter`), never a doubled
// qualifier.
// Rules: rules/compiler/semantic_ir.md — §§ 5(1), 6.
func declarationName(module, name string) string {
	if module == "" {
		return name
	}
	return strings.TrimPrefix(name, module+".")
}

// callableName is the declaration's own name of a function within its module.
// The conversion function of a unit is called `<U>(value)` but is one function
// with `<U>.U`, so both spellings have one identity.
// Rules: rules/types/units.md — § 31(2); rules/compiler/semantic_ir.md — §§ 5(1), 6.
func callableName(module, name string) string {
	if !strings.HasPrefix(name, "<") {
		return declarationName(module, name)
	}
	name = "<" + declarationName(module, name[1:])
	if unit, conversion := strings.CutSuffix(name[1:], ">"); conversion {
		return name + "." + unit
	}
	return name
}
