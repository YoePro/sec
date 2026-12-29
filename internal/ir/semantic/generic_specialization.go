package semantic

import (
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// specialization is one demand-driven concrete instantiation of a generic
// template: ordinary generic parameters, a heterogeneous type pack, or both.
// Its identity carries the concrete arguments in order, so a type-pack
// sequence's order and arity select distinct specializations.
type specialization struct {
	id       FunctionID
	function sema.Function
	// substitution maps every template parameter to its concrete type and is
	// applied while the typed template body is built.
	substitution map[string]sema.Type
	generic      *SpecializationFacts
	facts        *TypePackFacts
	origin       *SpecializationOrigin
	binding      sema.BindingID
	token        lexer.Token
	// hardware marks the `T.M[hardware]` variant of an impl T member, whose
	// self is a hardware-instance authority (hardware_operations.go).
	hardware bool
}

// specializationState collects the module's templates and demanded
// specializations.
type specializationState struct {
	limit int
	// count is the number of canonical generic specializations. Accessors and
	// hardware variants are demanded too, but specialize no template.
	// Rules: rules/compiler/monomorphization.md — § 18.8.
	count     int
	templates map[string]*ast.FunctionDeclaration
	// functions holds each template's resolved declaration, the identity of
	// its template analysis facts such as the cleanup plan.
	functions map[string]sema.Function
	demanded  map[FunctionID]*specialization
	pending   []*specialization
	// accessors are the registered accessors of non-generic owners, by
	// template key; an exported unit defines them all.
	accessors map[string]sema.Function
}

// maxSpecializations is the default compiler work budget, not a source-language
// maximum or evidence of an infinite instantiation graph.
// Rules: rules/compiler/monomorphization.md — §§18.1,18.7.
const maxSpecializations = 4096

func genericTemplateKey(function sema.Function) string {
	return fmt.Sprintf("%s:%d:%d:%s", function.Token.File, function.Token.Line, function.Token.Column, function.Name)
}

func (b *builder) registerGenericTemplate(decl *ast.FunctionDeclaration, resolved sema.Function) {
	if b.specializations.templates == nil {
		b.specializations.templates = map[string]*ast.FunctionDeclaration{}
	}
	b.specializations.templates[genericTemplateKey(resolved)] = decl
	if b.specializations.functions == nil {
		b.specializations.functions = map[string]sema.Function{}
	}
	b.specializations.functions[genericTemplateKey(resolved)] = resolved
}

// templateFunction is the resolved template declaration of the function being
// built: the specialization's template, or the function itself.
func (fb *functionBuilder) templateFunction() sema.Function {
	if fb.specialization != nil {
		if template, ok := fb.owner.specializations.functions[genericTemplateKey(fb.specialization.function)]; ok {
			return template
		}
	}
	return *fb.resolved
}

// isGenericInstance reports a call target that Sema instantiated from a
// generic template.
func isGenericInstance(function sema.Function) bool {
	return len(function.GenericSubstitution) != 0
}

// substituteTemplateType applies a substitution to a resolved type, first
// turning a generic declaration's own template type (the receiver `Box` of a
// method of `impl Box[T]`, which names no arguments) into the instance the
// substitution selects.
func (b *builder) substituteTemplateType(typ sema.Type, substitution map[string]sema.Type) sema.Type {
	parameters := typ.GenericParameters
	if len(parameters) == 0 && len(typ.TypeArgs) == 0 && (typ.Kind == sema.StructType || typ.Kind == sema.UnionType || typ.Kind == sema.EnumType || typ.Named) {
		parameters = b.analyzer.GenericTypeParameters(typ.Name)
	}
	if len(parameters) != 0 && len(typ.TypeArgs) == 0 {
		arguments := make([]sema.Type, len(parameters))
		for index, name := range parameters {
			argument, ok := substitution[name]
			if !ok {
				return typ
			}
			arguments[index] = argument
		}
		typ.TypeArgs = arguments
		typ.GenericParameters = nil
	}
	return sema.SubstituteGenericType(typ, substitution)
}

// concreteSemaType requires resolved parameters and storage metadata, including
// nested fields and variant payloads; InvalidType is never concrete. This is
// the generic-closure condition of monomorphization.md § 13.3.
func concreteSemaType(typ sema.Type) bool {
	return unresolvedConcreteStorage(typ, "type") == ""
}

// demandSpecialization resolves one selected call of a generic template to its
// concrete specialization and records it for construction once all templates
// are known. Inside a specialization, forwarded arguments such as Id[T] are
// first made concrete through the enclosing substitution.
//
// Rules:
//   - rules/compiler/monomorphization.md — §§ 4, 6.1–6.2, 8.1–8.3, 9.1, 13.3, 18.7
//   - rules/compiler/semantic_ir.md — § 27A
//   - rules/declarations/functions.md — § 38A(2)–(4), (9)
func (b *builder) demandSpecialization(call *ast.CallExpression, target sema.Function) (*specialization, error) {
	unsupported := func(what string) error {
		return &UnsupportedFeatureError{Feature: what + " for " + target.Name, Package: b.maxPackage, Location: location(call.Token)}
	}
	outer := b.substitution
	concrete := func(typ sema.Type) sema.Type {
		if len(outer) == 0 {
			return typ
		}
		return sema.SubstituteGenericType(typ, outer)
	}
	substitution := make(map[string]sema.Type, len(target.GenericSubstitution))
	names := make([]string, 0, len(target.GenericSubstitution))
	for name, typ := range target.GenericSubstitution {
		substitution[name] = concrete(typ)
		if name != target.GenericTypePack {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	generic := &SpecializationFacts{Template: target.Name}
	arguments := make([]string, 0, len(names)+1)
	for _, name := range names {
		typ := substitution[name]
		if !concreteSemaType(typ) {
			return nil, unsupported("generic specialization with an unresolved argument " + name)
		}
		// The template's ownership, cleanup and transfer facts are symbolic
		// for an unknown parameter; the specialization resolves them against
		// this concrete argument while its body is built (generic_cleanup.go;
		// monomorphization.md §§ 11.2, 11.4).
		typeID, err := b.internType(typ)
		if err != nil {
			return nil, locateUnsupportedType(err, call.Token)
		}
		generic.Arguments = append(generic.Arguments, SpecializationArgument{Name: name, Type: typeID})
		arguments = append(arguments, name+"="+canonicalSemaType(typ))
	}
	if len(generic.Arguments) == 0 {
		generic = nil
	}
	parameters := make([]sema.FunctionParameter, 0, len(target.Parameters))
	var facts *TypePackFacts
	if target.GenericTypePack != "" {
		fact, ok := sema.TypePackCallOfInstance(target)
		if !ok {
			return nil, unsupported("heterogeneous type-pack callable expansion without a resolved sequence")
		}
		facts = &TypePackFacts{Parameter: fact.Name, FixedCount: fact.FixedCount}
		sequence := make([]string, len(fact.Types))
		for index, element := range fact.Types {
			element = concrete(element)
			if !concreteSemaType(element) {
				return nil, unsupported("type-pack specialization with an unresolved element")
			}
			// A reference element of an owned pack is a by-value generic argument
			// holding a reference, the boundary of ordinary T = ref int too.
			if element.Kind == sema.ReferenceType {
				return nil, unsupported("type-pack specialization with the reference-holder element " + canonicalSemaType(element))
			}
			typeID, err := b.internType(element)
			if err != nil {
				return nil, locateUnsupportedType(err, call.Token)
			}
			facts.Types = append(facts.Types, typeID)
			sequence[index] = canonicalSemaType(element)
		}
		arguments = append(arguments, "..."+fact.Name+"<"+strings.Join(sequence, ",")+">")
		for index, parameter := range fact.Parameters {
			parameter.Type = concrete(parameter.Type)
			if index >= fact.FixedCount {
				mode, prefix := TypePackShared, "ref "
				if parameter.Type.Kind != sema.ReferenceType {
					// A position whose destruction is no concrete no-op is
					// registered for cleanup on entry (pack_ownership.go).
					if !b.lowersOwnership() && (!sema.TriviallyCopyable(parameter.Type) || !sema.TriviallyDestructible(parameter.Type)) {
						return nil, unsupported("ownership-sensitive owned type-pack position")
					}
					mode, prefix = TypePackOwned, ""
				} else if parameter.Type.ReferenceMutable {
					mode, prefix = TypePackMutable, "ref mut "
				}
				// Each expanded position is one ordinary parameter.
				parameter.Variadic = false
				facts.Positions = append(facts.Positions, TypePackPosition{Mode: mode, Location: location(parameter.Token)})
				parameter.Name = fmt.Sprintf("%s[%d]", parameter.Name, index-fact.FixedCount)
				// Preserve concrete type spelling and shared/exclusive authority.
				if mode != TypePackOwned {
					parameter.Type.Name = prefix + sequence[index-fact.FixedCount]
				}
			}
			parameters = append(parameters, parameter)
		}
	} else {
		for _, parameter := range target.Parameters {
			parameter.Type = concrete(parameter.Type)
			parameters = append(parameters, parameter)
		}
	}
	signature := make([]string, len(parameters))
	for index, parameter := range parameters {
		if !concreteSemaType(parameter.Type) {
			return nil, unsupported("generic specialization with an unresolved parameter type")
		}
		signature[index] = canonicalSemaType(parameter.Type)
	}
	id := FunctionID(fmt.Sprintf("%s::%s[%s](%s)", target.Module, qualifiedCallableName(target), strings.Join(arguments, ","), strings.Join(signature, ",")))
	methodID, identity, err := b.methodSpecializationIdentity(target, substitution)
	if err != nil {
		return nil, err
	}
	if methodID != "" {
		id = methodID
		generic.Identity = identity
	}
	if existing, seen := b.specializations.demanded[id]; seen {
		existing.origin.request(b.building, call.Token)
		return existing, nil
	}
	if b.specializations.count >= b.specializations.limit {
		// A resource limit, not proof of non-convergence (monomorphization.md
		// §§ 18.1, 18.7).
		return nil, &SpecializationLimitError{Limit: b.specializations.limit, Requested: b.specializations.count + 1, Template: target.Name, Location: location(call.Token)}
	}
	function := target
	function.Parameters = parameters
	function.ReturnType = concrete(target.ReturnType)
	function.GenericTypePack = ""
	function.GenericSubstitution = nil
	// A forwarded call (Id[T] inside a template) names this instance only
	// once the enclosing substitution applied; the call graph knows it by
	// that identity (monomorphization.md §§ 6.4, 12.4).
	composed := target
	composed.GenericSubstitution = substitution
	if canonical, known := b.analyzer.InstantiationIdentityOf(composed); known {
		function.InstantiationIdentity = canonical.Key
	}
	if !concreteSemaType(function.ReturnType) {
		return nil, unsupported("generic specialization with an unresolved return type")
	}
	origin := &SpecializationOrigin{Name: b.analyzer.SpecializationName(target, substitution), Declaration: location(target.Token)}
	for _, constraint := range target.GenericConstraints {
		origin.Constraints = append(origin.Constraints, SpecializationConstraint{Parameter: constraint.Parameter, Interface: canonicalSemaType(concrete(constraint.Interface))})
	}
	origin.request(b.building, call.Token)
	spec := &specialization{id: id, function: function, substitution: substitution, generic: generic, facts: facts, origin: origin, token: call.Token}
	if b.specializations.demanded == nil {
		b.specializations.demanded = map[FunctionID]*specialization{}
	}
	b.specializations.demanded[id] = spec
	b.specializations.count++
	b.specializations.pending = append(b.specializations.pending, spec)
	return spec, nil
}

// buildSpecializations builds demanded specializations in first-demand order.
// Building a body may demand more of them. Pack methods use ordinary explicit
// receiver parameters where needed, followed by their concrete pack positions.
// Rules: rules/compiler/semantic_ir.md §27A(2),(4);
// rules/declarations/functions.md §38A(9); rules/declarations/impl.md §§8,11,13;
// rules/declarations/generics.md §9; rules/compiler/monomorphization.md §§6.4,9.3.
func (b *builder) buildSpecializations() error {
	for len(b.specializations.pending) > 0 {
		spec := b.specializations.pending[0]
		b.specializations.pending = b.specializations.pending[1:]
		decl := b.specializations.templates[genericTemplateKey(spec.function)]
		if decl != nil && decl.MLIRBody != nil {
			return b.unsupportedMLIRBody(decl)
		}
		if decl == nil || decl.Body == nil {
			return &UnsupportedFeatureError{Feature: "generic specialization of a template outside this module for " + spec.function.Name, Package: b.maxPackage, Location: location(spec.token)}
		}
		// Pack methods reuse the concrete pack and ordinary receiver producers
		// (rules/compiler/semantic_ir.md §§27A(4),60(3),61(4)).

		if spec.facts != nil && len(decl.Parameters) != 0 {
			if name := decl.Parameters[len(decl.Parameters)-1].Name; name != nil {
				if fact, ok := b.analyzer.ResolvedBindingOf(name); ok {
					spec.binding = fact.ID
				}
			}
		}
		b.substitution = spec.substitution
		// Every constant index `values[k]` of the template names `Types[k]`.
		if spec.facts != nil {
			if pack, ok := spec.substitution[spec.facts.Parameter]; ok {
				for position, element := range pack.TypeArgs {
					b.substitution[sema.TypePackElementName(spec.facts.Parameter, strconv.Itoa(position))] = element
				}
			}
		}
		err := b.buildConcreteFunction(decl, spec.function, spec)
		b.substitution = nil
		if err != nil && spec.origin != nil {
			return &SpecializationTraceError{Trace: b.instantiationTrace(spec), Err: err}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// concreteTriviallyCopyable classifies a Sema plan type after the active
// specialization's substitution; a template plan computed for an unknown
// parameter is conservative and would otherwise reject a trivial instance.
func (b *builder) concreteTriviallyCopyable(typ sema.Type) bool {
	if len(b.substitution) != 0 {
		typ = b.substituteTemplateType(typ, b.substitution)
	}
	return concreteSemaType(typ) && sema.TriviallyCopyable(typ)
}

// concreteTriviallyDestructible is concreteTriviallyCopyable's destruction
// counterpart.
func (b *builder) concreteTriviallyDestructible(typ sema.Type) bool {
	if len(b.substitution) != 0 {
		typ = b.substituteTemplateType(typ, b.substitution)
	}
	return concreteSemaType(typ) && sema.TriviallyDestructible(typ)
}

// request adds one demanding source operation; repeated identical requests are
// one cause.
// Rules: rules/compiler/monomorphization.md — §§ 6.2, 7.2.
func (origin *SpecializationOrigin) request(requester FunctionID, token lexer.Token) {
	if origin == nil {
		return // an accessor or hardware variant of no template
	}
	added := SpecializationRequest{Requester: requester, Location: location(token)}
	for _, request := range origin.Requests {
		if request == added {
			return
		}
	}
	origin.Requests = append(origin.Requests, added)
}

// instantiationTrace follows the first request of each specialization back to
// a non-generic caller. First requests come from already built bodies in
// source order, so the trace is finite and the same in every run.
// Rules: rules/compiler/monomorphization.md — §§ 20.4, 20.5, 21.
func (b *builder) instantiationTrace(spec *specialization) []string {
	var trace []string
	seen := map[FunctionID]bool{}
	for spec != nil && spec.origin != nil && !seen[spec.id] {
		seen[spec.id] = true
		first := spec.origin.Requests[0]
		trace = append([]string{fmt.Sprintf("%s (%s:%d:%d)", spec.origin.Name, first.Location.File, first.Location.Line, first.Location.Column)}, trace...)
		spec = b.specializations.demanded[first.Requester]
	}
	return trace
}

// SpecializationTraceError adds the demanding chain to a failure inside one
// specialization's body; the failure keeps its own class and location.
// Rules: rules/compiler/generics_lowering.md — § 8;
// rules/compiler/monomorphization.md — § 20.4.
type SpecializationTraceError struct {
	Trace []string
	Err   error
}

// Error names the instantiation steps before the failure itself.
// Rules: rules/compiler/monomorphization.md — § 20.4.
func (e *SpecializationTraceError) Error() string {
	return "while instantiating " + strings.Join(e.Trace, " -> ") + ": " + e.Err.Error()
}

// Unwrap keeps the original failure and its location reachable.
// Rules: rules/compiler/monomorphization.md — § 20.4.
func (e *SpecializationTraceError) Unwrap() error { return e.Err }

// formatSpecializationOrigin prints the source provenance of a specialization.
// Rules: rules/compiler/monomorphization.md — § 20.4.
func formatSpecializationOrigin(origin *SpecializationOrigin) string {
	var out strings.Builder
	fmt.Fprintf(&out, " instance-of(%q declared %s", origin.Name, formatLocation(origin.Declaration))
	for _, constraint := range origin.Constraints {
		fmt.Fprintf(&out, " %s:%s", constraint.Parameter, constraint.Interface)
	}
	for _, request := range origin.Requests {
		fmt.Fprintf(&out, " by %q %s", request.Requester, formatLocation(request.Location))
	}
	out.WriteString(")")
	return out.String()
}

// verifySpecializationOrigin checks that every specialization, and nothing
// else, says what it comes from and who asked for it.
// Rules: rules/compiler/generics_lowering.md — § 7.
func verifySpecializationOrigin(fn *Function) error {
	origin := fn.SpecializationOrigin
	if (origin != nil) != (fn.Specialization != nil || fn.TypePack != nil) {
		return fmt.Errorf("function %s has specialization facts and origin that disagree", fn.ID)
	}
	if origin == nil {
		return nil
	}
	if origin.Name == "" || len(origin.Requests) == 0 {
		return fmt.Errorf("function %s has an incomplete specialization origin", fn.ID)
	}
	for _, constraint := range origin.Constraints {
		if constraint.Parameter == "" || constraint.Interface == "" {
			return fmt.Errorf("function %s has an incomplete specialization constraint", fn.ID)
		}
	}
	return nil
}

func formatSpecializationFacts(facts *SpecializationFacts) string {
	arguments := make([]string, len(facts.Arguments))
	for index, argument := range facts.Arguments {
		arguments[index] = fmt.Sprintf("%s=!%d", argument.Name, argument.Type)
	}
	return fmt.Sprintf(" specialization(%s: %s)", facts.Template, strings.Join(arguments, ", "))
}

// verifySpecializationFacts checks that a specialization names its template and
// each concrete argument once with a valid type.
func verifySpecializationFacts(module *Module, fn *Function) error {
	facts := fn.Specialization
	if facts == nil {
		return nil
	}
	if facts.Template == "" || len(facts.Arguments) == 0 {
		return fmt.Errorf("function %s has incomplete specialization facts", fn.ID)
	}
	// Method-local specializations carry the same canonical Sema identity in
	// their facts and their physical callable key (semantic_ir.md §75(2–5)).
	if facts.Identity != "" || strings.Contains(string(fn.ID), "[instance=") {
		if facts.Identity == "" || !strings.HasSuffix(string(fn.ID), "[instance="+facts.Identity+"]") {
			return fmt.Errorf("function %s has inconsistent method specialization identity", fn.ID)
		}
	}
	seen := map[string]bool{}
	for _, argument := range facts.Arguments {
		if _, ok := module.Types.Lookup(argument.Type); argument.Name == "" || seen[argument.Name] || !ok {
			return fmt.Errorf("function %s has an invalid specialization argument %q", fn.ID, argument.Name)
		}
		seen[argument.Name] = true
	}
	return nil
}

// buildTypePackLength lowers `values.Len` of the pack being specialized to the
// exact length of this specialization (functions.md § 38A(5)(1–2)); the shared
// template AST holds no per-specialization value.
func (fb *functionBuilder) buildTypePackLength(member *ast.MemberExpression) (builtValue, bool, error) {
	if fb.specialization == nil || fb.specialization.facts == nil || member.Property == nil || member.Property.Value != "Len" {
		return builtValue{}, false, nil
	}
	receiver, ok := member.Object.(*ast.Identifier)
	if !ok {
		return builtValue{}, false, nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(receiver)
	if !ok || fact.ID != fb.specialization.binding {
		return builtValue{}, false, nil
	}
	typeID, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, true, err
	}
	length := new(big.Int).SetUint64(uint64(len(fb.specialization.facts.Types)))
	return fb.result(Operation{Kind: OpConstInt, Integer: length, Location: location(member.Token)}, typeID), true, nil
}

func formatTypePackFacts(facts *TypePackFacts) string {
	types := make([]string, len(facts.Types))
	for index, typ := range facts.Types {
		types[index] = fmt.Sprintf("!%d", typ)
	}
	return fmt.Sprintf(" type-pack(%s=[%s] len=%d fixed=%d)", facts.Parameter, strings.Join(types, ", "), len(facts.Types), facts.FixedCount)
}

// verifyTypePackFacts checks the § 27A facts against the concrete signature:
// each position receives exactly its element type in its recorded mode, and
// the sequence, positions and source parameters agree in length and
// authority. A leading compiler-hidden allocation context is not a source
// parameter (P19 §§ 51-64).
// Rules: rules/compiler/semantic_ir.md §27A(1–2);
// rules/declarations/functions.md §38A(3)(2–5),(9).
func verifyTypePackFacts(module *Module, fn *Function) error {
	facts := fn.TypePack
	if facts == nil {
		return nil
	}
	hidden := hiddenParameterCount(fn)
	if facts.Parameter == "" || facts.FixedCount < 0 || len(facts.Positions) != len(facts.Types) || hidden+facts.FixedCount+len(facts.Types) != len(fn.Parameters) {
		return fmt.Errorf("function %s has inconsistent type-pack facts", fn.ID)
	}
	for index, element := range facts.Types {
		if _, ok := module.Types.Lookup(element); !ok {
			return fmt.Errorf("function %s type-pack position %d has an invalid type", fn.ID, index)
		}
		value := fn.Parameters[hidden+facts.FixedCount+index].Value
		received, ok := module.Types.Lookup(value.Type)
		mode := facts.Positions[index].Mode
		if mode == TypePackOwned {
			if !ok || value.Type != element || value.Ownership == OwnershipSharedReference || value.Ownership == OwnershipMutableReference || isBorrowValueType(module, element) || fn.Parameters[hidden+facts.FixedCount+index].Reference != nil {
				return fmt.Errorf("function %s type-pack position %d does not receive an owned value", fn.ID, index)
			}
			continue
		}
		ownership := OwnershipSharedReference
		if mode == TypePackMutable {
			ownership = OwnershipMutableReference
		}
		if (mode != TypePackShared && mode != TypePackMutable) || !ok || received.Kind != TypeReference || received.Element != element || received.Mutable != (mode == TypePackMutable) || value.Ownership != ownership {
			return fmt.Errorf("function %s type-pack position %d does not receive a %s reference to its element type", fn.ID, index, mode)
		}
	}
	return nil
}

// hiddenParameterCount is the number of leading compiler-hidden parameters
// (the allocation context) before a function's source parameters.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 51-64.
func hiddenParameterCount(fn *Function) int {
	hidden := 0
	for hidden < len(fn.Parameters) && fn.Parameters[hidden].HiddenAllocationContext {
		hidden++
	}
	return hidden
}

// qualifiedCallableName is a callable's name qualified by its owner: methods
// carry it already (`Box.Get`), a property accessor (`Count.get`) gets its
// owner prefixed, so equal property names of different owners stay distinct.
func qualifiedCallableName(function sema.Function) string {
	name := function.Name
	if function.ImplTarget != "" && !strings.HasPrefix(function.Name, function.ImplTarget+".") {
		name = function.ImplTarget + "." + function.Name
	}
	return declarationName(function.Module, name)
}
