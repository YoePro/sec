package linking

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ObjectSymbol gives one symbol name in a Sec object its canonical identity,
// role and source. Local marks a name that means something only inside this
// object; the code generator may still give it a hidden global binding.
// Rules: rules/compiler/linking.md — §§ 8–14, 18, 63.
type ObjectSymbol struct {
	Name                string
	Symbol              BinarySymbolIdentity
	Linkage             BinaryLinkageCategory
	Local               bool
	Coalescing          NativeCoalescing
	Description, Source string
}

// ForeignDeclaration is the source declaration behind a foreign symbol name.
// Rules: rules/compiler/linking.md — §§ 11, 63; rules/platform/ffi.md — § 44.
type ForeignDeclaration struct {
	Name, Description, Source string
}

// ObjectDependency says that one symbol of an object needs another. Exactly
// one of To and Foreign is set.
// Rules: rules/compiler/linking.md — § 40.
type ObjectDependency struct {
	From, To BinarySymbolIdentity
	Foreign  string
	Reason   string
}

// SecObject is one object this compilation produced and what the compiler
// knows about its symbols.
// Rules: rules/compiler/linking.md — §§ 5, 7, 15, 18.
type SecObject struct {
	Path         string
	Unit         LinkUnitIdentity
	PlanID       string
	Origin       string
	Symbols      []ObjectSymbol
	Foreign      []ForeignDeclaration
	Dependencies []ObjectDependency
}

// LinkRequirement is a root another plan states: initialization, shutdown,
// static destruction, a runtime facility or the target platform. It names a
// native symbol or an environment facility.
// Rules: rules/compiler/linking.md — §§ 17, 35, 38–39, 43.
type LinkRequirement struct {
	ID       LinkRootIdentity
	Kind     LinkRootKind
	Symbol   BinarySymbolIdentity
	Facility string
	Reason   string
}

// LinkPlanRequest holds the resolved facts of one concrete CompilationPlan.
// Rules: rules/compiler/linking.md — §§ 3, 16.
type LinkPlanRequest struct {
	Environment     LinkEnvironment
	Toolchain       LinkToolchain
	PlanID, Variant string
	Output          string
	Objects         []SecObject
	Requirements    []LinkRequirement
	// Allocator is the plan's binding for the calls that generated code makes
	// to a C allocator. Without it such a call is an error.
	Allocator AllocatorBinding
	Strip     bool
}

// AllocatorBinding is how generated code reaches the allocator of a plan's
// provider: the record, its two symbols and the library that has both, so an
// allocation and its release always use one allocator.
// Rules: rules/platform/target_profiles.md — § 41A(1), (4), (9).
type AllocatorBinding struct {
	Identity, Allocate, Release, Library string
}

// LinkInput is one typed input in link order.
// Rules: rules/compiler/linking.md — §§ 5, 7.
type LinkInput struct {
	Kind, Name, Path, Digest, Origin string
}

// RequiredSymbol is a physical definition the image must keep.
// Rules: rules/compiler/linking.md — §§ 37–39, 51.
type RequiredSymbol struct {
	Name, Description string
	Local             bool
	Count             int
}

// LinkPlan is the complete physical link contract of one image. Only
// BuildLinkPlan issues a usable value.
// Rules: rules/compiler/linking.md — §§ 3, 59, 61–62.
type LinkPlan struct {
	request      LinkPlanRequest
	Inputs       []LinkInput
	Reachability LinkReachability
	Resolution   ArtifactSymbolResolution
	Dependencies []DynamicDependency
	Required     []RequiredSymbol
	Imports      []string
	optional     map[string]bool
	names        map[string]string
	arguments    []string
	fingerprint  string
}

// keptSymbol is a definition found in one object.
type keptSymbol struct {
	unit LinkUnitIdentity
	name string
}

// objectEdge is a reference from a function or data object to a symbol name.
type objectEdge struct{ from, to string }

// planBuilder collects the units, names and edges of one plan.
type planBuilder struct {
	request  LinkPlanRequest
	plan     LinkPlan
	natives  map[string]ObjectSymbol
	declared map[string]ForeignDeclaration
	// providers maps a foreign name to the facility that supplies it.
	providers map[string]string
	units     []ArchiveLinkUnit
	archives  []StaticArchive
	graph     LinkReachabilityGraph
	nodes     map[ArchiveSymbol]bool
	// kept maps every definition the objects really hold to its unit.
	kept      map[keptSymbol]bool
	referrers map[string][]string
}

// BuildLinkPlan resolves inputs, symbols, roots and the concrete invocation of
// one image. The result depends only on the request and the files it names, not
// on their order.
// Rules: rules/compiler/linking.md — §§ 3–9, 17–21, 34–42, 59, 61.
func BuildLinkPlan(request LinkPlanRequest) (LinkPlan, error) {
	if request.Environment.Identity == "" || request.Toolchain.Environment != request.Environment.Identity {
		return LinkPlan{}, fmt.Errorf("a link plan needs a toolchain resolved for its own link environment")
	}
	if request.PlanID == "" || !filepath.IsAbs(request.Output) || len(request.Objects) == 0 {
		return LinkPlan{}, fmt.Errorf("a link plan needs a compilation plan, an absolute output path and at least one Sec object")
	}
	request.Objects = append([]SecObject(nil), request.Objects...)
	sort.SliceStable(request.Objects, func(i, j int) bool { return request.Objects[i].Unit < request.Objects[j].Unit })
	b := &planBuilder{request: request, natives: map[string]ObjectSymbol{}, declared: map[string]ForeignDeclaration{}, providers: map[string]string{},
		nodes: map[ArchiveSymbol]bool{}, kept: map[keptSymbol]bool{}, referrers: map[string][]string{}}
	b.plan = LinkPlan{request: request, optional: map[string]bool{}, names: map[string]string{}}
	b.graph.Scope = request.PlanID
	for _, step := range []func() error{b.nameSymbols, b.readSharedProviders, b.readFacilityObjects, b.readObjects, b.readArchives, b.addRoots, b.resolve} {
		if err := step(); err != nil {
			return LinkPlan{}, err
		}
	}
	b.plan.materialize()
	return b.plan, nil
}

// nameSymbols joins the names of all Sec objects. Two objects that give one
// name different identities disagree about the entity or its ABI.
// Rules: rules/compiler/linking.md — §§ 9, 18–19, 24; rules/platform/abi.md — § 31.
func (b *planBuilder) nameSymbols() error {
	for _, object := range b.request.Objects {
		if object.PlanID != b.request.PlanID {
			return b.artifactFailure(fmt.Sprintf("object %s belongs to compilation plan %q, not %q", object.Unit, object.PlanID, b.request.PlanID))
		}
		for _, symbol := range object.Symbols {
			if symbol.Name == "" || !symbol.Symbol.Valid() || !validBinaryLinkageCategory(symbol.Linkage) {
				return fmt.Errorf("object %s has an unresolved symbol %q", object.Unit, symbol.Name)
			}
			if symbol.Local {
				continue
			}
			if previous, known := b.natives[symbol.Name]; known && previous.Symbol != symbol.Symbol {
				return b.resolutionFailure(fmt.Sprintf("%s has different ABI contracts in the objects that use it (%s and %s)", symbol.Description, previous.Source, symbol.Source))
			}
			b.natives[symbol.Name] = symbol
			b.plan.names[symbol.Name] = describe(symbol.Description, symbol.Source)
		}
		for _, foreign := range object.Foreign {
			if previous, known := b.declared[foreign.Name]; !known || foreign.Source < previous.Source {
				b.declared[foreign.Name] = foreign
				b.plan.names[foreign.Name] = describe(foreign.Description, foreign.Source)
			}
		}
	}
	return nil
}

// describe joins a declaration with its source position.
// Rules: rules/compiler/linking.md — § 63.
func describe(description, source string) string {
	if source == "" {
		return description
	}
	return description + " (" + source + ")"
}

// readSharedProviders records what each shared library of the environment
// exports. An earlier library of the environment's own order wins.
// Rules: rules/compiler/linking.md — §§ 20, 30, 32, 56.
func (b *planBuilder) readSharedProviders() error {
	for _, facility := range b.request.Toolchain.Facilities {
		if facility.Kind != FacilitySharedLibrary {
			continue
		}
		file, err := elf.Open(facility.Path)
		if err != nil {
			return b.artifactFailure(fmt.Sprintf("%s: %v", facility.Path, err))
		}
		exports, _, err := readSharedExports(file)
		file.Close()
		if err != nil {
			return b.artifactFailure(fmt.Sprintf("%s: %v", facility.Path, err))
		}
		for name := range exports {
			if b.providers[name] == "" {
				b.providers[name] = facility.Name
			}
		}
	}
	for _, name := range b.request.Environment.LinkerSymbols {
		delete(b.providers, name)
	}
	return nil
}

// symbol is the canonical identity behind a physical name.
// Rules: rules/compiler/linking.md — §§ 8–11, 18.
func (b *planBuilder) symbol(name string) ArchiveSymbol {
	if native, known := b.natives[name]; known {
		return ArchiveSymbol{Native: native.Symbol}
	}
	provider := b.providers[name]
	if provider == "" {
		provider = unresolvedProvider
	}
	return ArchiveSymbol{ForeignProvider: provider, ForeignName: name}
}

// unresolvedProvider qualifies a foreign symbol nothing provides; the plan is
// never issued while one is required.
const unresolvedProvider = "unresolved"

// node adds a symbol to the graph once.
// Rules: rules/compiler/linking.md — § 34.
func (b *planBuilder) node(symbol ArchiveSymbol) ArchiveSymbol {
	if !b.nodes[symbol] {
		b.nodes[symbol] = true
		b.graph.Nodes = append(b.graph.Nodes, symbol)
	}
	return symbol
}

// linkerDefined reports the symbols every linker of the format synthesizes.
// Rules: rules/compiler/linking.md — § 56.
func (b *planBuilder) linkerDefined(name string) bool {
	for _, known := range b.request.Environment.LinkerSymbols {
		if name == known {
			return true
		}
	}
	return false
}

// readFacilityObjects adds the startup and closing objects as inputs.
// Rules: rules/compiler/linking.md — §§ 17, 37–38, 56.
func (b *planBuilder) readFacilityObjects() error {
	type unit struct {
		facility ResolvedFacility
		symbols  elfSymbols
	}
	var units []unit
	for _, facility := range b.request.Toolchain.Facilities {
		if facility.Kind != FacilityStartupObject && facility.Kind != FacilityClosingObject {
			continue
		}
		symbols, _, err := b.readObject(facility.Path)
		if err != nil {
			return err
		}
		for name := range symbols.Defined {
			b.providers[name] = facility.Name
		}
		for name := range symbols.Weak {
			b.plan.optional[name] = true
		}
		units = append(units, unit{facility, symbols})
	}
	entry := b.request.Environment.Entry
	physical := ArchiveSymbol{ForeignProvider: entry.DefinedBy, ForeignName: entry.Physical}
	b.node(physical)
	for _, unit := range units {
		link := ArchiveLinkUnit{ID: LinkUnitIdentity("facility:" + unit.facility.Name), Linkage: map[ArchiveSymbol]BinaryLinkageCategory{}}
		for _, name := range sortedNames(unit.symbols.Defined) {
			symbol := b.node(b.symbol(name))
			link.Definitions = append(link.Definitions, symbol)
			link.Linkage[symbol] = LinkagePlatformRequired
		}
		for _, name := range sortedNames(unit.symbols.References) {
			if b.linkerDefined(name) {
				continue
			}
			symbol := b.node(b.symbol(name))
			link.References = append(link.References, symbol)
			b.referrers[name] = append(b.referrers[name], "startup object "+unit.facility.File)
			b.graph.Dependencies = append(b.graph.Dependencies, LinkDependency{From: physical, To: symbol, Reason: "startup object " + unit.facility.Name})
		}
		b.units = append(b.units, link)
	}
	return nil
}

// readObject opens a relocatable object and checks its target.
// Rules: rules/compiler/linking.md — §§ 18, 51.
func (b *planBuilder) readObject(path string) (elfSymbols, []objectEdge, error) {
	file, err := elf.Open(path)
	if err != nil {
		return elfSymbols{}, nil, b.artifactFailure(fmt.Sprintf("%s: %v", path, err))
	}
	defer file.Close()
	if err := verifyELFTarget(file, b.request.Environment, elf.ET_REL); err != nil {
		return elfSymbols{}, nil, b.artifactFailure(fmt.Sprintf("%s: %v", path, err))
	}
	symbols, err := readELFSymbols(file)
	if err != nil {
		return elfSymbols{}, nil, b.artifactFailure(fmt.Sprintf("%s: %v", path, err))
	}
	edges, err := readELFReferences(file)
	if err != nil {
		return elfSymbols{}, nil, b.artifactFailure(fmt.Sprintf("%s: %v", path, err))
	}
	return symbols, edges, nil
}

// readObjects adds the program's own objects. Every global name must have an
// identity from the compiler; a name is never interpreted.
// Rules: rules/compiler/linking.md — §§ 9, 15, 18, 40, 51.
func (b *planBuilder) readObjects() error {
	entry := b.natives[b.request.Environment.Entry.Generated]
	seen := map[LinkUnitIdentity]bool{}
	for _, object := range b.request.Objects {
		if object.Unit == "" || seen[object.Unit] {
			return fmt.Errorf("empty or duplicate object unit %q", object.Unit)
		}
		seen[object.Unit] = true
		symbols, edges, err := b.readObject(object.Path)
		if err != nil {
			return err
		}
		digest, err := fileDigest(object.Path)
		if err != nil {
			return err
		}
		b.plan.Inputs = append(b.plan.Inputs, LinkInput{Kind: "SecObject", Name: string(object.Unit), Path: object.Path, Digest: digest, Origin: object.Origin})
		local := map[string]ObjectSymbol{}
		present := map[BinarySymbolIdentity]bool{}
		unit := ArchiveLinkUnit{ID: object.Unit, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{}, Linkage: map[ArchiveSymbol]BinaryLinkageCategory{}}
		for _, symbol := range object.Symbols {
			_, defined := symbols.Defined[symbol.Name]
			switch {
			case !defined && symbols.Local[symbol.Name] == 0 && (symbol.Local || !symbols.References[symbol.Name]):
				continue // the code generator left nothing of it
			case symbol.Local:
				local[symbol.Name] = symbol
				b.kept[keptSymbol{object.Unit, symbol.Name}] = true
				if previous, known := b.natives[symbol.Name]; defined && known && previous.Symbol != symbol.Symbol {
					return b.resolutionFailure(fmt.Sprintf("%s and %s both define %q", describe(previous.Description, previous.Source), describe(symbol.Description, symbol.Source), symbol.Name))
				} else if defined {
					b.natives[symbol.Name] = symbol
					b.plan.names[symbol.Name] = describe(symbol.Description, symbol.Source)
				}
			case defined:
				b.kept[keptSymbol{object.Unit, symbol.Name}] = true
			}
			present[symbol.Symbol] = true
			b.node(ArchiveSymbol{Native: symbol.Symbol})
		}
		for _, name := range sortedNames(symbols.Defined) {
			native, known := b.natives[name]
			if !known {
				return b.artifactFailure(fmt.Sprintf("object %s defines %q, which has no canonical identity", object.Unit, name))
			}
			symbol := ArchiveSymbol{Native: native.Symbol}
			unit.Definitions = append(unit.Definitions, symbol)
			unit.Linkage[symbol] = native.Linkage
			if native.Coalescing != (NativeCoalescing{}) {
				unit.Coalescing[native.Symbol] = native.Coalescing
			}
		}
		for _, name := range sortedNames(symbols.References) {
			if b.linkerDefined(name) {
				continue
			}
			symbol := b.node(b.symbol(name))
			unit.References = append(unit.References, symbol)
			if symbol.ForeignName != "" {
				unit.Linkage[symbol] = LinkageForeignImport
				if _, declared := b.declared[name]; !declared {
					unit.Linkage[symbol] = LinkageGeneratedRuntime
					if err := b.checkAllocator(object, name); err != nil {
						return err
					}
				}
			}
		}
		for _, name := range sortedNames(local) {
			if _, global := symbols.Defined[name]; !global {
				symbol := ArchiveSymbol{Native: local[name].Symbol}
				unit.Definitions = append(unit.Definitions, symbol)
				unit.Linkage[symbol] = local[name].Linkage
			}
		}
		b.units = append(b.units, unit)
		b.addEdges(object, entry, local, present, edges)
	}
	return nil
}

// checkAllocator refuses a generated call to a C allocator that the plan has not
// bound. The linker would otherwise take whatever allocator it finds. Calls that
// the program declares itself are its own.
// Rules: rules/platform/target_profiles.md — § 41A(4), (9); rules/compiler/linking.md — §§ 17, 64.
func (b *planBuilder) checkAllocator(object SecObject, name string) error {
	if !slices.Contains(cAllocatorSymbols, name) {
		return nil
	}
	binding := b.request.Allocator
	if binding.Identity == "" {
		return b.resolutionFailure(fmt.Sprintf("%s allocates memory, but the plan has no qualified allocation provider for %s", object.Origin, b.request.Environment.Triple))
	}
	if name != binding.Allocate && name != binding.Release {
		return b.artifactFailure(fmt.Sprintf("%s calls the allocator function %q, which the provider %s does not bind", object.Origin, name, binding.Identity))
	}
	library, _ := b.request.Environment.facility(b.request.Environment.CLibrary)
	if binding.Library != library.File {
		return b.resolutionFailure(fmt.Sprintf("the provider %s is bound to %s, but the program is linked with %s", binding.Identity, binding.Library, library.File))
	}
	return nil
}

// cAllocatorSymbols are the C functions that take or give back heap storage.
// Rules: rules/platform/target_profiles.md — § 41A(4), (6).
var cAllocatorSymbols = []string{"malloc", "free", "calloc", "realloc", "aligned_alloc", "posix_memalign", "reallocarray", "memalign", "valloc"}

// addEdges joins the dependencies the compiler states with the references the
// object really holds. Data without a symbol belongs to the program's entry.
// Rules: rules/compiler/linking.md — § 40.
func (b *planBuilder) addEdges(object SecObject, entry ObjectSymbol, local map[string]ObjectSymbol, present map[BinarySymbolIdentity]bool, edges []objectEdge) {
	add := func(from, to ArchiveSymbol, reason string) {
		b.graph.Dependencies = append(b.graph.Dependencies, LinkDependency{From: from, To: to, Reason: reason})
	}
	for _, dependency := range object.Dependencies {
		from := b.node(ArchiveSymbol{Native: dependency.From})
		if dependency.Foreign == "" {
			add(from, b.node(ArchiveSymbol{Native: dependency.To}), dependency.Reason)
		}
	}
	for _, edge := range edges {
		if b.linkerDefined(edge.to) || b.plan.optional[edge.to] {
			continue
		}
		from, name := ArchiveSymbol{Native: entry.Symbol}, "data of "+string(object.Unit)
		if symbol, known := local[edge.from]; known {
			from, name = ArchiveSymbol{Native: symbol.Symbol}, describe(symbol.Description, symbol.Source)
		} else if symbol, known := b.natives[edge.from]; known && present[symbol.Symbol] {
			from, name = ArchiveSymbol{Native: symbol.Symbol}, describe(symbol.Description, symbol.Source)
		}
		target := b.symbol(edge.to)
		if symbol, known := local[edge.to]; known {
			target = ArchiveSymbol{Native: symbol.Symbol}
		}
		if from.Native.Valid() {
			add(b.node(from), b.node(target), "reference in the object code")
		}
		if target.ForeignName != "" {
			b.referrers[edge.to] = append(b.referrers[edge.to], name)
		}
	}
}

// readArchives reads the environment's static libraries when something is left
// that neither an object nor a shared library provides.
// Rules: rules/compiler/linking.md — §§ 26–27, 56.
func (b *planBuilder) readArchives() error {
	missing := false
	for symbol := range b.nodes {
		missing = missing || symbol.ForeignProvider == unresolvedProvider
	}
	if !missing {
		return nil
	}
	type member struct {
		unit    LinkUnitIdentity
		symbols elfSymbols
	}
	members := map[string][]member{}
	for _, facility := range b.request.Toolchain.Facilities {
		if facility.Kind != FacilityStaticLibrary {
			continue
		}
		data, err := os.ReadFile(facility.Path)
		if err != nil {
			return b.artifactFailure(err.Error())
		}
		err = readStaticArchive(data, StaticArchiveIdentity(facility.Name), b.request.Environment, func(name string, symbols elfSymbols) error {
			members[facility.Name] = append(members[facility.Name], member{LinkUnitIdentity(facility.Name + ":" + name), symbols})
			for defined := range symbols.Defined {
				if b.providers[defined] == "" {
					b.providers[defined] = facility.Name
				}
			}
			return nil
		})
		if err != nil {
			return b.artifactFailure(err.Error())
		}
	}
	for _, facility := range b.request.Toolchain.Facilities {
		if len(members[facility.Name]) == 0 {
			continue
		}
		archive := StaticArchive{ID: StaticArchiveIdentity(facility.Name)}
		for _, member := range members[facility.Name] {
			unit := ArchiveLinkUnit{ID: member.unit}
			for _, name := range sortedNames(member.symbols.Defined) {
				// Another provider of the environment comes first.
				if b.providers[name] == facility.Name {
					unit.Definitions = append(unit.Definitions, b.symbol(name))
				}
			}
			for _, name := range sortedNames(member.symbols.References) {
				if !b.linkerDefined(name) {
					unit.References = append(unit.References, b.symbol(name))
				}
			}
			for name := range member.symbols.Weak {
				b.plan.optional[name] = true
			}
			archive.Members = append(archive.Members, unit)
		}
		b.archives = append(b.archives, archive)
	}
	b.requalify()
	return nil
}

// requalify gives the symbols the archives turned out to provide their real
// provider everywhere in the plan.
// Rules: rules/compiler/linking.md — §§ 18, 32.
func (b *planBuilder) requalify() {
	fix := func(symbol ArchiveSymbol) ArchiveSymbol {
		if symbol.ForeignProvider != unresolvedProvider {
			return symbol
		}
		return b.symbol(symbol.ForeignName)
	}
	b.nodes = map[ArchiveSymbol]bool{}
	for index, symbol := range b.graph.Nodes {
		b.graph.Nodes[index] = fix(symbol)
		b.nodes[b.graph.Nodes[index]] = true
	}
	for index := range b.graph.Dependencies {
		b.graph.Dependencies[index].To = fix(b.graph.Dependencies[index].To)
	}
	for unit := range b.units {
		for index, symbol := range b.units[unit].References {
			fixed := fix(symbol)
			b.units[unit].References[index] = fixed
			if category, known := b.units[unit].Linkage[symbol]; known && fixed != symbol {
				delete(b.units[unit].Linkage, symbol)
				b.units[unit].Linkage[fixed] = category
			}
		}
	}
}

// addRoots states why the image keeps anything at all: its physical entry and
// what the initialization, shutdown and platform plans require.
// Rules: rules/compiler/linking.md — §§ 17, 35–39, 43.
func (b *planBuilder) addRoots() error {
	entry := b.request.Environment.Entry
	generated, known := b.natives[entry.Generated]
	defined := false
	for _, object := range b.request.Objects {
		defined = defined || b.kept[keptSymbol{object.Unit, entry.Generated}]
	}
	if !known || !defined {
		return b.resolutionFailure(fmt.Sprintf("no object defines the generated program entry %q", entry.Generated))
	}
	b.graph.Roots = append(b.graph.Roots,
		LinkRoot{ID: "entry:physical", Kind: LinkRootExecutable, Symbol: ArchiveSymbol{ForeignProvider: entry.DefinedBy, ForeignName: entry.Physical}, Reason: "the target starts the image here"},
		LinkRoot{ID: "entry:generated", Kind: LinkRootExecutable, Symbol: ArchiveSymbol{Native: generated.Symbol}, Reason: "the startup object calls it"})
	for _, requirement := range b.request.Requirements {
		if requirement.ID == "" || requirement.Reason == "" || (requirement.Facility == "") == !requirement.Symbol.Valid() {
			return fmt.Errorf("link requirement %q needs a reason and exactly one symbol or facility", requirement.ID)
		}
		if requirement.Facility != "" {
			if _, known := b.request.Environment.facility(requirement.Facility); !known {
				return b.resolutionFailure(fmt.Sprintf("%s requires %q, which the target does not provide", requirement.Reason, requirement.Facility))
			}
			continue
		}
		symbol := ArchiveSymbol{Native: requirement.Symbol}
		if !b.nodes[symbol] {
			return b.resolutionFailure(fmt.Sprintf("no object holds what %s requires (%s)", requirement.Reason, requirement.ID))
		}
		b.graph.Roots = append(b.graph.Roots, LinkRoot{ID: requirement.ID, Kind: requirement.Kind, Symbol: symbol, Reason: requirement.Reason})
	}
	return nil
}

// resolve computes the live set and binds every requirement to one definition
// or permitted import before any linker runs.
// Rules: rules/compiler/linking.md — §§ 19–21, 26–27, 30–34, 41, 63.
func (b *planBuilder) resolve() error {
	reachability, err := AnalyzeLinkReachability(b.graph)
	if err != nil {
		return err
	}
	b.plan.Reachability = reachability
	environment := b.request.Environment
	var permissions []SymbolImportPermission
	var imports []DeclaredSymbolImport
	seen := map[ArchiveSymbol]bool{}
	declare := func(symbols []ArchiveSymbol) {
		for _, symbol := range symbols {
			facility, known := environment.facility(symbol.ForeignProvider)
			if known && facility.Kind == FacilitySharedLibrary && !seen[symbol] {
				seen[symbol] = true
				imports = append(imports, DeclaredSymbolImport{Symbol: symbol, Mode: DynamicImport, Provider: facility.Name})
			}
		}
	}
	for _, unit := range b.units {
		declare(unit.References)
	}
	for _, archive := range b.archives {
		for _, member := range archive.Members {
			declare(member.References)
		}
	}
	for _, facility := range environment.Facilities {
		if facility.Kind == FacilitySharedLibrary {
			permissions = append(permissions, SymbolImportPermission{Mode: DynamicImport, Provider: facility.Name})
		}
	}
	policy, err := NewSymbolResolutionPolicy(environment.Identity, environment.Output, false, permissions)
	if err != nil {
		return err
	}
	request := ArchiveSelectionRequest{Inputs: b.units, Archives: b.archives}
	for _, root := range reachability.Roots {
		request.Roots = append(request.Roots, root.Symbol)
	}
	b.plan.Resolution, err = ResolveArtifactSymbols(policy, request, imports)
	if unresolved, ok := err.(*ArtifactSymbolResolutionError); ok {
		return b.explainMissing(unresolved)
	}
	if err != nil {
		return b.resolutionFailure(b.plan.translate(err.Error()))
	}
	if err := b.addDynamicDependencies(policy); err != nil {
		return err
	}
	b.collectRequired()
	return nil
}

// addDynamicDependencies realizes each shared library that live symbols need.
// Rules: rules/compiler/linking.md — §§ 6, 30–31, 41, 54–55.
func (b *planBuilder) addDynamicDependencies(policy SymbolResolutionPolicy) error {
	live := map[string][]DeclaredSymbolImport{}
	for _, resolved := range b.plan.Resolution.Resolved {
		if resolved.Mode == DynamicImport {
			live[resolved.Provider] = append(live[resolved.Provider], DeclaredSymbolImport{Symbol: resolved.Symbol, Mode: DynamicImport, Provider: resolved.Provider})
			b.plan.Imports = append(b.plan.Imports, resolved.Symbol.ForeignName)
		}
	}
	sort.Strings(b.plan.Imports)
	for _, facility := range b.request.Toolchain.Facilities {
		if facility.Kind != FacilitySharedLibrary || len(live[facility.Name]) == 0 {
			continue
		}
		candidate, provider := NativeDependencyCandidateIdentity(facility.Name+"@"+facility.Loader), NativeProviderIdentity(facility.Name)
		dependency, err := ResolveDynamicDependency(policy,
			NativeDependencySelectionRequest{Dependency: LogicalNativeDependencyIdentity(facility.Name), Environment: b.request.Environment.Identity,
				Candidates: []NativeDependencyCandidate{{ID: candidate, Provider: provider, Origins: []string{facility.Origin, facility.Reason}}}},
			[]DynamicDependencyRealization{{Environment: b.request.Environment.Identity, Candidate: candidate, Provider: provider, Kind: DynamicSharedLibrary, LoaderIdentity: facility.Loader, Path: facility.Path}},
			live[facility.Name])
		if err != nil {
			return err
		}
		b.plan.Dependencies = append(b.plan.Dependencies, dependency)
	}
	return nil
}

// collectRequired lists the live physical definitions of the Sec objects.
// Rules: rules/compiler/linking.md — §§ 37–39, 50–51.
func (b *planBuilder) collectRequired() {
	live := map[BinarySymbolIdentity]bool{}
	for _, symbol := range b.plan.Reachability.Reachable {
		live[symbol.Native] = true
	}
	required := map[string]RequiredSymbol{}
	for _, object := range b.request.Objects {
		for _, symbol := range object.Symbols {
			if !b.kept[keptSymbol{object.Unit, symbol.Name}] || !live[symbol.Symbol] {
				continue
			}
			entry := required[symbol.Name]
			if entry.Name == "" {
				entry = RequiredSymbol{Name: symbol.Name, Description: describe(symbol.Description, symbol.Source), Local: symbol.Local}
			}
			if symbol.Local {
				entry.Count++
			} else {
				entry.Count = 1
			}
			required[symbol.Name] = entry
		}
	}
	for _, name := range sortedNames(required) {
		b.plan.Required = append(b.plan.Required, required[name])
	}
}

// explainMissing names what the program requires, who declared it and who uses
// it, instead of leaving that to the linker.
// Rules: rules/compiler/linking.md — §§ 21, 63–64.
func (b *planBuilder) explainMissing(unresolved *ArtifactSymbolResolutionError) error {
	var lines []string
	for _, requirement := range unresolved.Missing {
		symbol := requirement.Symbol
		if symbol.Native.Valid() {
			line := "no object defines a native symbol"
			for _, object := range b.request.Objects {
				for _, native := range object.Symbols {
					if native.Symbol == symbol.Native {
						line = "no object defines " + describe(native.Description, native.Source)
					}
				}
			}
			lines = append(lines, line)
			continue
		}
		line := fmt.Sprintf("no library of the target provides the symbol %q", symbol.ForeignName)
		if declaration, known := b.declared[symbol.ForeignName]; known {
			line += ", declared as " + describe(declaration.Description, declaration.Source)
		}
		if users := uniqueSorted(b.referrers[symbol.ForeignName]); len(users) != 0 {
			line += "; it is used by " + strings.Join(users, ", ")
		}
		lines = append(lines, line)
	}
	sort.Strings(lines)
	return b.resolutionFailure(strings.Join(lines, "\n"))
}

// resolutionFailure and artifactFailure classify a planning error.
// Rules: rules/compiler/linking.md — § 64.
func (b *planBuilder) resolutionFailure(detail string) error {
	return &Failure{Class: LinkResolutionFailure, Tool: "link plan", Target: b.request.Environment.Triple, Output: b.request.Output, Detail: detail}
}

// Rules: rules/compiler/linking.md — § 64.
func (b *planBuilder) artifactFailure(detail string) error {
	return &Failure{Class: ArtifactVerificationFailure, Tool: "link plan", Target: b.request.Environment.Triple, Output: b.request.Output, Detail: detail}
}

// sortedNames lists the keys of a name set.
// Rules: rules/compiler/linking.md — § 59.
func sortedNames[T any](set map[string]T) []string {
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// uniqueSorted orders names and drops repeats.
// Rules: rules/compiler/linking.md — § 59.
func uniqueSorted(names []string) []string {
	set := map[string]bool{}
	for _, name := range names {
		set[name] = true
	}
	return sortedNames(set)
}

// materialize orders the inputs and writes the driver's arguments. Every file
// is named by its path, so the linker searches for nothing, and the driver adds
// neither startup objects nor libraries of its own.
// Rules: rules/compiler/linking.md — §§ 5, 37, 44–45, 54, 56, 59, 61–62.
func (plan *LinkPlan) materialize() {
	environment, toolchain := plan.request.Environment, plan.request.Toolchain
	var before, libraries, after []LinkInput
	for _, facility := range toolchain.Facilities {
		input := LinkInput{Kind: string(facility.Kind), Name: facility.Name, Path: facility.Path, Digest: facility.Digest, Origin: facility.Origin + "; " + facility.Reason}
		switch facility.Kind {
		case FacilityStartupObject:
			before = append(before, input)
		case FacilityClosingObject:
			after = append(after, input)
		default:
			libraries = append(libraries, input)
		}
	}
	paths := func(inputs []LinkInput) []string {
		var result []string
		for _, input := range inputs {
			result = append(result, input.Path)
		}
		return result
	}
	arguments := []string{"--no-default-config", "-target", environment.Triple, "--ld-path=" + toolchain.Linker, "-nostdlib", "-pie",
		"-Wl,--dynamic-linker=" + environment.DynamicLoader, "-Wl,--undefined=" + environment.Entry.Physical, "-Wl,--undefined=" + environment.Entry.Generated}
	if plan.request.Strip {
		arguments = append(arguments, "-Wl,--strip-all")
	}
	arguments = append(arguments, paths(before)...)
	arguments = append(arguments, paths(plan.Inputs)...)
	arguments = append(arguments, "-Wl,--as-needed", "-Wl,--start-group")
	arguments = append(arguments, paths(libraries)...)
	arguments = append(arguments, "-Wl,--end-group")
	plan.arguments = append(arguments, paths(after)...)
	plan.Inputs = append(append(before, plan.Inputs...), append(libraries, after...)...)
	encoded, _ := json.Marshal(plan.identity())
	digest := sha256.Sum256(encoded)
	plan.fingerprint = "sec-link-plan-v1:" + hex.EncodeToString(digest[:])
}
