package sema

import (
	"sort"
)

// staticPlanName is the identity of a static in the program plans.
// Rules: rules/compiler/initialization.md — § 33.
func staticPlanName(static ResolvedStatic) string {
	if static.Function != "" {
		return static.Module + "." + static.Function + "::" + static.Name
	}
	return static.Module + "." + static.Name
}

// StaticInstance is the storage one concrete instance of a generic type or
// function has for a static of it: Static carries the instance's own type,
// Name identifies the instance and Owner is the concrete generic type, if a
// type owns the static.
// Rules: rules/declarations/static.md — § 14.
type StaticInstance struct {
	Static ResolvedStatic
	Name   string
	Owner  Type
}

// planName is the identity of the storage in the destruction order.
// Rules: rules/compiler/initialization.md — § 33; rules/declarations/static.md — § 14.
func (instance StaticInstance) planName() string {
	if instance.Name == "" {
		return staticPlanName(instance.Static)
	}
	return staticPlanName(instance.Static) + "@" + instance.Name
}

// OwnedStatic is one static that program shutdown destroys. RunsCode tells
// whether that can execute a custom free, and not only release storage.
// Place is its whole storage, with the identities every use of it has.
// Instance names the generic instance that owns the storage, if one does.
type OwnedStatic struct {
	Static   ResolvedStatic
	Instance string
	Place    Place
	RunsCode bool
}

// StaticsToDestroy returns the statics whose value needs destruction, in the
// order in which normal shutdown destroys them. A static of a generic type or
// function has storage only in the given instances. A cycle, which ProgramPlans
// also reports for statics without instances, is returned instead of an order.
// Rules: rules/declarations/static.md — §§ 14, 20; rules/compiler/initialization.md — §§ 31-34.
func (a *Analyzer) StaticsToDestroy(instances []StaticInstance) ([]OwnedStatic, []string) {
	storage := []StaticInstance{}
	for _, static := range a.ResolvedStaticDeclarations() {
		if !static.Generic {
			storage = append(storage, StaticInstance{Static: static})
		}
	}
	storage = append(storage, instances...)
	order, cycle := a.orderStaticDestruction(storage)
	if len(cycle) != 0 {
		return nil, cycle
	}
	named := map[string]StaticInstance{}
	for _, instance := range storage {
		named[instance.planName()] = instance
	}
	result := make([]OwnedStatic, 0, len(order))
	for _, name := range order {
		if instance, ok := named[name]; ok {
			static := instance.Static
			token := static.Declaration.Name.Token
			place := Place{Root: static.Name, RootID: a.placeRootID(token), RootKind: PlaceRootStatic, RootToken: token,
				StorageIdentity: a.rootStorageIdentity(Symbol{Token: token, Type: static.Type}), StorageOrigin: StorageOriginStatic,
				AddressSpace: AddressSpaceOrdinary, Type: static.Type, Mutable: true, Addressable: true}
			result = append(result, OwnedStatic{Static: static, Instance: instance.Name, Place: place, RunsCode: len(a.destructionBodies(static.Type)) != 0})
		}
	}
	return result, nil
}

// staticDestructionOrder is the order over the program's declarations, in
// which a generic static stands for all its instances.
// Rules: rules/declarations/static.md — § 20; rules/compiler/initialization.md — §§ 33-34.
func (a *Analyzer) staticDestructionOrder() ([]string, []string) {
	storage := []StaticInstance{}
	for _, static := range a.ResolvedStaticDeclarations() {
		storage = append(storage, StaticInstance{Static: static})
	}
	return a.orderStaticDestruction(storage)
}

// MayDestroyGenericStatics reports whether a static of a generic type or
// function can need destruction in some instance.
// Rules: rules/declarations/static.md — §§ 14, 20.
func (a *Analyzer) MayDestroyGenericStatics() bool {
	for _, static := range a.staticBindings {
		if static.Generic && mayRequireDestruction(static.Type) {
			return true
		}
	}
	return false
}

// staticUse is one source use of a static, with the generic type written at
// it when there is one.
type staticUse struct {
	location sourceTokenKey
	owner    Type
}

// staticUses lists the uses of each static by its declaration.
// Rules: rules/declarations/static.md — §§ 8, 14.
func (a *Analyzer) staticUses(declared map[sourceTokenKey]bool) map[sourceTokenKey][]staticUse {
	owners := map[sourceTokenKey]Type{}
	for member, owner := range a.staticMemberOwners {
		owners[sourceTokenLocation(member.Token)] = owner
	}
	uses := map[sourceTokenKey][]staticUse{}
	for use, declarations := range a.definitionTokens {
		for _, declaration := range declarations {
			if key := sourceTokenLocation(declaration); declared[key] && key != use {
				uses[key] = append(uses[key], staticUse{location: use, owner: owners[use]})
			}
		}
	}
	return uses
}

// mayName reports whether the use can name the storage of instance. A use
// through a concrete type names only that type's own storage.
// Rules: rules/declarations/static.md — § 14.
func (use staticUse) mayName(instance StaticInstance) bool {
	if len(use.owner.TypeArgs) == 0 || len(instance.Owner.TypeArgs) == 0 || typeMentionsGenericParameter(use.owner) {
		return true
	}
	return canonicalTypeIdentity(use.owner) == canonicalTypeIdentity(instance.Owner)
}

// orderStaticDestruction orders the deterministic destruction of the
// storage that needs it from canonical dependency and use relations
// (static.md § 20; initialization.md § 33): when destroying static X runs
// code (the custom free of X's type or of any owned part of it, and every
// callable that free reaches) that uses static Y, Y must still be alive, so
// X is destroyed first. Independent statics use the canonical identity
// order. A cycle is returned instead of an order (initialization.md § 34).
func (a *Analyzer) orderStaticDestruction(storage []StaticInstance) ([]string, []string) {
	owned := []StaticInstance{}
	declared := map[sourceTokenKey]bool{}
	for _, instance := range storage {
		declaration := instance.Static.Declaration
		if !TriviallyDestructible(instance.Static.Type) && declaration != nil && declaration.Name != nil {
			owned = append(owned, instance)
			declared[sourceTokenLocation(declaration.Name.Token)] = true
		}
	}
	if len(owned) == 0 {
		return nil, nil
	}
	uses := a.staticUses(declared)
	dependsOn := map[string]map[string]bool{}
	for _, instance := range owned {
		self := instance.planName()
		dependsOn[self] = map[string]bool{}
		for _, body := range a.destructionBodies(instance.Static.Type) {
			for _, other := range owned {
				if other.planName() == self {
					continue
				}
				for _, use := range uses[sourceTokenLocation(other.Static.Declaration.Name.Token)] {
					if withinCallable(use.location, body) && use.mayName(other) {
						dependsOn[self][other.planName()] = true
					}
				}
			}
		}
	}
	// X before Y when X's destruction uses Y: Y waits for X.
	waits := map[string][]string{}
	for static, dependencies := range dependsOn {
		for dependency := range dependencies {
			waits[dependency] = append(waits[dependency], static)
		}
	}
	graph := map[string][]string{}
	for static := range dependsOn {
		graph[static] = waits[static]
	}
	if cycle := dependencyCycle(graph); len(cycle) > 0 {
		return nil, cycle
	}
	actions := map[string]StartupAction{}
	for static := range dependsOn {
		actions[static] = StartupAction{ID: static, Requires: waits[static]}
	}
	order := []string{}
	for _, action := range topologicalStartup(actions) {
		order = append(order, action.ID)
	}
	return order, nil
}

// destructionBodies returns the callables that destroying a value of typ may
// execute: the custom free of typ and of every owned field or payload type,
// and every callable reachable from them.
// Rules: rules/memory/destruction.md §3; rules/concurrency/threads.md §42(3).
func (a *Analyzer) destructionBodies(typ Type) []CallableNode {
	if a.callGraph == nil {
		return nil
	}
	starts := []CallableID{}
	seen := map[string]bool{}
	var visit func(Type)
	visit = func(typ Type) {
		// T identifies the observed completion type, never retained payload
		// storage. Observer cleanup cannot invoke T's free/effect dependencies.
		// Rules: rules/concurrency/threads.md §§41(4),42(2–3).
		if isThreadObserverType(typ) {
			return
		}
		key := canonicalTypeIdentity(typ)
		if seen[key] {
			return
		}
		seen[key] = true
		if typ.CustomFree {
			for _, function := range a.functions[freeFunctionName(typ.Name)] {
				if function.Module == typ.Module || typ.Module == "" {
					starts = append(starts, callableID(function))
				}
			}
		}
		for _, field := range typ.Fields {
			visit(field.Type)
		}
		for _, argument := range typ.TypeArgs {
			visit(argument)
		}
		for _, variant := range typ.UnionVariants {
			if variant.Payload != nil {
				visit(*variant.Payload)
			}
			for _, field := range variant.PayloadFields {
				visit(field.Type)
			}
		}
	}
	visit(typ)
	reachable := map[CallableID]bool{}
	for _, start := range starts {
		reachable[start] = true
		for id := range a.callGraph.reachableIDsFrom(start) {
			reachable[id] = true
		}
	}
	ids := make([]CallableID, 0, len(reachable))
	for id := range reachable {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	bodies := []CallableNode{}
	for _, id := range ids {
		if node, ok := a.callGraph.Node(id); ok && node.DeclarationEnd.Line > 0 {
			bodies = append(bodies, node)
		}
	}
	return bodies
}

// withinCallable reports whether a use lies inside a callable's source range.
func withinCallable(use sourceTokenKey, node CallableNode) bool {
	start, end := node.Declaration, node.DeclarationEnd
	if use.File != start.File {
		return false
	}
	after := use.Line > start.Line || use.Line == start.Line && use.Column >= start.Column
	before := use.Line < end.Line || use.Line == end.Line && use.Column <= end.Column
	return after && before
}
