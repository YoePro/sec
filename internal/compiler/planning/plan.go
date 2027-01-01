package planning

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/buildinfo"
	"sec/internal/platform/cbindingplan"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
	"sec/internal/sema"
)

// Request names one compilation plan: the sources, the platform and what the
// project manifest selects for them.
type Request struct {
	Platform platformtarget.Target
	// Sources are the entry source files. The first one selects the project.
	Sources []string
	// Manifest is the text of the governing project manifest and ManifestPath
	// its path; both are empty without a project. The language server passes
	// unsaved text.
	Manifest, ManifestPath string
	// Target and Variant are the selected project Target and Variant. An empty
	// Target is the owner of the first source where one is needed, and an
	// empty Variant the only one for Platform.
	Target, Variant string
	// BuildProfile is the profile of the invocation; empty selects the one in
	// the manifest.
	BuildProfile string
	// CPU is the processor of the invocation; empty selects the manifest's.
	CPU string
	// Host describes this computer's processor and is asked only when CPU is
	// `native`; nil where that is not offered.
	Host func() (host platformtarget.Target, cpuinfo string)
	// Invocation is the running `sec build`; nil for analysis.
	Invocation *project.BuildInvocation
}

// Problem is a rejected plan selection and the part of the plan it is in.
type Problem struct {
	Category string
	Message  string
	// Cause is what kind of platform problem it is, where it is one.
	Cause diagnostics.PlatformCause
}

// ForSources is a request for sources on disk with their project's manifest.
// Rules: rules/projects/projects.md — §§ 4, 17, 19.
func ForSources(sources []string, platform platformtarget.Target) Request {
	request := Request{Platform: platform, Sources: sources}
	if len(sources) != 0 {
		path := filepath.Join(project.RootOf(sources[0]), ".sec", "sec.toml")
		if text, err := os.ReadFile(path); err == nil {
			request.Manifest, request.ManifestPath = string(text), path
		}
	}
	return request
}

// SelectedVariant is the named Variant, or the only one for the platform.
// Rules: rules/projects/projects.md — §§ 17, 19, 21.
func (request Request) SelectedVariant() string {
	if request.Variant != "" || request.ManifestPath == "" {
		return request.Variant
	}
	return cbindingplan.UniqueVariant(request.Manifest, request.Platform)
}

// Profile resolves the target profile with the manifest's policies.
// Rules: rules/platform/target_profiles.md — §§ 41, 41B; rules/projects/projects.md — §§ 19, 54.
func (request Request) Profile(definition platformtarget.Definition) (platformtarget.ResolvedTargetProfile, []error) {
	selection, problems := request.selection()
	if len(problems) != 0 {
		return platformtarget.ResolvedTargetProfile{}, problems
	}
	return request.profile(definition, selection)
}

// profile resolves the target profile of a selection.
// Rules: rules/platform/target_profiles.md — §§ 41, 41B.
func (request Request) profile(definition platformtarget.Definition, selection project.PlanSelection) (platformtarget.ResolvedTargetProfile, []error) {
	profile, err := selection.ResolveTargetProfile(definition)
	if err != nil {
		return profile, []error{fmt.Errorf("Variant %s: %w", request.SelectedVariant(), err)}
	}
	return profile, nil
}

// selection is what the manifest selects, with the invocation's CPU first.
// Rules: rules/projects/projects.md — §§ 19, 25(2); rules/platform/platform_model.md — § 6.5.
func (request Request) selection() (project.PlanSelection, []error) {
	selection := project.PlanSelection{}
	if request.ManifestPath != "" {
		resolved, errs := project.ResolvePlanSelectionForProfile(request.Manifest, request.Target, request.SelectedVariant(), request.BuildProfile)
		if len(errs) != 0 {
			return selection, errs
		}
		selection = resolved
	}
	if definition, found := platformtarget.Find(request.Platform); found && request.CPU == platformtarget.NativeCPU && request.Host != nil {
		native, err := definition.DiscoverCPU(request.Host())
		if err != nil {
			return selection, []error{err}
		}
		native.Enable = append(native.Enable, selection.CPU.Enable...)
		selection.CPU = native
		return selection, nil
	}
	if request.CPU != "" {
		selection.CPU.CPU, selection.CPU.CPUScope = request.CPU, "--cpu"
	}
	return selection, nil
}

// ScalarPlan is the part of the plan that decides widths, layout and policies.
// Rules: rules/platform/target_profiles.md — § 41B; rules/platform/platform_model.md — §§ 21, 23.
func (request Request) ScalarPlan(definition platformtarget.Definition) (layout.ResolvedScalarPlan, []Problem) {
	plan, err := definition.ScalarPlan()
	if err != nil {
		return layout.ResolvedScalarPlan{}, []Problem{problemOf("target", err)}
	}
	// MD-139: profile and allocation selections are validated before analysis.
	selection, problems := request.selection()
	if len(problems) != 0 {
		return layout.ResolvedScalarPlan{}, inCategory("manifest", problems)
	}
	profile, problems := request.profile(definition, selection)
	if len(problems) != 0 {
		return layout.ResolvedScalarPlan{}, inCategory("manifest", problems)
	}
	if plan.CPU, err = selection.ResolvePlatform(definition); err != nil {
		return layout.ResolvedScalarPlan{}, []Problem{problemOf("target", err)}
	}
	plan.BoundedMemory, plan.Ownership = profile.BoundedMemory, profile.OwnershipBookkeeping
	// A plan is verified after the last fact is set, and then not changed.
	if err := plan.Validate(); err != nil {
		return layout.ResolvedScalarPlan{}, []Problem{problemOf("target", err)}
	}
	return plan, nil
}

// Configure gives an analyzer of the scalar plan every other fact of the plan
// and adds the C binding sources to program, which may be nil. A part with a
// problem is left out, so names that depend on it are diagnosed.
// Rules: rules/compiler/compiler_pipeline.md — § 26; rules/projects/projects.md —
// §§ 24–25; rules/platform/platform_model.md — §§ 22–23; rules/tooling/testing.md — § 26.
func (request Request) Configure(analyzer *sema.Analyzer, program *ast.Program) []Problem {
	if request.ManifestPath != "" {
		analyzer.SetPlanVariant(request.Target, request.SelectedVariant())
		analyzer.SetDiagnosticRules(diagnostics.ParseRulePolicy(request.Manifest))
		// MD-045: the trust of the plan is fixed before any proof is published.
		// A selection with problems is reported by the caller and trusts nothing.
		if trust, problems := cbindingplan.ResolveContractTrust(request.Root(), request.Manifest, request.BuildProfile, request.Target, request.SelectedVariant(), request.Platform); len(problems) == 0 {
			analyzer.SetContractTrust(trust.Fingerprint())
		}
	}
	// MD-021 § 8.6(5): the Variant's C binding environment is resolved and
	// frozen before declaration collection.
	bindings, unresolved := request.Bindings()
	if len(unresolved) == 0 && program != nil {
		unresolved = bindings.Apply(program, analyzer)
	}
	var problems []Problem
	for _, message := range unresolved {
		problems = append(problems, Problem{Category: "c-bindings", Message: message})
	}
	// MD-143 § 113B: BuildInfo.Current() reads the plan's frozen metadata.
	if snapshot := request.BuildInfo(); snapshot != nil {
		analyzer.SetBuildInfo(*snapshot)
	}
	if program != nil {
		analyzer.SetHardwareModuleContext(request.hardwareModules(program))
	}
	if kind, owned := request.TargetKind(); owned {
		analyzer.SetProgramTargetKind(kind)
	}
	// Requested sources receive optional analysis before imported core bodies.
	// Rules: rules/analysis/pitfall_analysis.md — "Interactive analysis";
	// rules/compiler/compiler_analysis.md — § 15.
	analyzer.SetPitfallSourcePriority(request.Sources)
	// attributes.md § 13: @target and @when select active source from the
	// plan's target identity and the manifest's typed parameters.
	selection, invalid := request.SourceSelection()
	analyzer.SetSourceSelection(selection)
	// One plan has one CPU: `@target(cpu:)` never reads another one.
	if cpu := analyzer.PlanCPU().Name; cpu != "" && selection.Target["cpu"] != cpu && len(invalid) == 0 {
		problems = append(problems, problemOf("target", diagnostics.PlatformErrorf(diagnostics.InvalidConfiguration, "source selection uses CPU %q, but the plan has %q", selection.Target["cpu"], cpu)))
	}
	return append(problems, inCategory("manifest", invalid)...)
}

// BuildInfo is the metadata snapshot of the plan. It is nil when the plan has
// no concrete Target, Variant or build profile.
// Rules: rules/compiler/compiler_known_members.md — § 113B(1)-(4).
func (request Request) BuildInfo() *sema.BuildInfoSnapshot {
	if request.ManifestPath == "" || request.Platform.OS == "" || len(request.Sources) == 0 {
		return nil
	}
	resolved := buildinfo.Request{
		ProjectRoot: request.Root(), SourceFile: request.Sources[0], ManifestText: request.Manifest,
		Target: request.Target, Variant: request.Variant, Platform: request.Platform,
		BuildProfile: request.BuildProfile,
	}
	if request.Target != "" {
		resolved.Invocation = request.Invocation
	}
	return buildinfo.Resolve(resolved)
}

// TargetKind is the declared kind of the project Target that owns the first
// source. It is known before analysis, so a library never acquires a program
// entry.
// Rules: rules/projects/projects.md — §§ 17, 49(1–2); rules/compiler/initialization.md — § 26.
func (request Request) TargetKind() (sema.ProgramTargetKind, bool) {
	owner, found := request.owner()
	return sema.ProgramTargetKind(owner.Kind), found && owner.Kind != ""
}

// SourceSelection is what `@target` and `@when` read: the platform's selectors
// (device and board only when a target definition supplies them) and the
// manifest's typed parameters with the overrides of the Variant, the Target
// and both together.
// Rules: rules/foundations/attributes.md — §§ 13, 17, 27; rules/projects/projects.md — §§ 24, 25(2).
func (request Request) SourceSelection() (sema.SourceSelection, []error) {
	selection := sema.SourceSelection{Target: map[string]string{}, Parameters: map[string]sema.CompileTimeParameter{}, Normalize: normalizeSelector, Impossible: impossibleTarget}
	for selector, value := range map[string]string{"os": request.Platform.OS, "arch": request.Platform.Arch} {
		if value != "" {
			selection.Target[selector] = normalizeSelector(selector, value)
		}
	}
	if definition, found := platformtarget.Find(request.Platform); found {
		if chosen, problems := request.selection(); len(problems) == 0 {
			if cpu, err := chosen.ResolvePlatform(definition); err == nil && cpu.Name != "" {
				selection.Target["cpu"] = cpu.Name
			}
		}
	}
	if request.ManifestPath == "" {
		return selection, nil
	}
	target := request.Target
	if target == "" {
		owner, _ := request.owner()
		target = owner.Name
	}
	parameters, problems := project.ParseManifestParameters(request.Manifest, target, request.SelectedVariant())
	for name, parameter := range parameters {
		selection.Parameters[name] = sema.CompileTimeParameter{Kind: parameter.Kind, Bool: parameter.Bool, Text: parameter.Text}
	}
	return selection, problems
}

// owner is the project Target whose source tree holds the first source. An
// invalid manifest still names its Targets, but no other resolved facts.
// Rules: rules/projects/projects.md — §§ 17, 48.
func (request Request) owner() (project.Target, bool) {
	if request.ManifestPath == "" || len(request.Sources) == 0 {
		return project.Target{}, false
	}
	root, targets := request.Root(), []project.Target(nil)
	if resolved, problems := project.ParseManifest(request.ManifestPath, request.Manifest); len(problems) == 0 {
		root, targets = resolved.Facts().ProjectRoot, resolved.Targets()
	} else {
		targets = project.ParseManifestTargets(request.Manifest)
	}
	return project.TargetForSource(targets, root, absolutePath(request.Sources[0]))
}

// Root is the project root of the manifest.
// Rules: rules/projects/projects.md — § 4.
func (request Request) Root() string {
	return filepath.Dir(filepath.Dir(request.ManifestPath))
}

// hardwareModules gives Sema the resolver-owned identity of every assembled
// source file and the modules its imports select, using the same import
// resolution that loaded the sources. The entry directory is the anonymous
// root of sources outside a Project.
// Rules: MD-111 §§ 2, 12; rules/projects/modules.md — §§ 2.2, 8–9; rules/projects/projects.md — § 13(9).
func (request Request) hardwareModules(program *ast.Program) sema.HardwareModuleContext {
	entry := "."
	if len(request.Sources) != 0 {
		entry = filepath.Dir(request.Sources[0])
	}
	resolver := project.NewSourceModuleResolver(project.CompilerSourceRootFor(request.Sources...), entry)
	return sema.HardwareModuleContextFor(program, resolver.ModuleIdentity, func(file, path string) []string {
		paths, _ := project.ImportSources(path, file)
		return paths
	})
}

// Bindings is the frozen C binding part of one plan: the resolved environment
// and the parsed sources of its selected modules. Plan is nil when the
// project selects no environment; Surface then says why.
type Bindings struct {
	Plan     *cbindingplan.Plan
	Surface  sema.CBindingSurface
	Programs []*ast.Program
}

// Bindings resolves the Variant's C binding environment and parses its module
// sources; see cbindingplan.Resolve for the selection rules.
// Rules: rules/platform/ffi.md — § 56; MD-021 correction §§ 8.3(3)-(5), 8.5-8.7.
func (request Request) Bindings() (*Bindings, []string) {
	if request.Platform.OS == "" || len(request.Sources) == 0 && request.ManifestPath == "" {
		return nil, nil
	}
	root := request.Root()
	if len(request.Sources) != 0 {
		root = project.RootOf(request.Sources[0])
	}
	plan, problems := cbindingplan.Resolve(root, request.Variant, request.Platform)
	if plan == nil {
		if len(problems) == 0 {
			if reason := cbindingplan.Unresolved(root, request.Variant, request.Platform); reason != "" {
				return &Bindings{Surface: sema.CBindingSurface{Unresolved: reason}}, nil
			}
		}
		return nil, problems
	}
	bindings := &Bindings{Plan: plan, Surface: BindingSurface(plan)}
	for _, file := range plan.Files {
		text, err := os.ReadFile(file.Path)
		if err != nil {
			problems = append(problems, fmt.Sprintf("c-bindings.missing-module: %v", err))
			continue
		}
		source := parser.New(lexer.NewWithFile(string(text), file.Path))
		program := source.Parse().Program
		if program == nil || len(source.Errors()) != 0 {
			problems = append(problems, fmt.Sprintf("c-bindings.malformed-package: %s does not parse: %s", file.Path, strings.Join(source.Errors(), "; ")))
			continue
		}
		bindings.Programs = append(bindings.Programs, program)
	}
	if len(problems) != 0 {
		return nil, problems
	}
	return bindings, nil
}

// BindingSurface converts a binding plan into what Sema reads.
// Rules: MD-021 correction § 8.6(2), (5).
func BindingSurface(plan *cbindingplan.Plan) sema.CBindingSurface {
	surface := sema.CBindingSurface{Identity: plan.Identity(), Fingerprint: plan.Resolution.Fingerprint, Files: map[string]sema.CBindingLayer{}}
	for _, file := range plan.Files {
		layer := sema.CBindingEnvironment
		if file.Layer == cbindingplan.Common {
			layer = sema.CBindingCommon
		}
		surface.Files[file.Path] = layer
	}
	return surface
}

// Apply checks binding module identities against the program, then adds the
// binding sources to it and hands the frozen surface to Sema. On a collision
// nothing is added and the problems are returned.
// Rules: MD-021 correction §§ 8.6(1), 8.6(5).
func (bindings *Bindings) Apply(program *ast.Program, analyzer *sema.Analyzer) []string {
	if bindings == nil {
		return nil
	}
	if bindings.Plan == nil {
		analyzer.SetCBindingSurface(bindings.Surface)
		return nil
	}
	modules := map[string]string{}
	for index, source := range bindings.Programs {
		modules[bindings.Plan.Files[index].Path] = cbindingplan.ModuleName(source)
	}
	if problems := cbindingplan.ModuleIdentityProblems(bindings.Plan, modules, program); len(problems) != 0 {
		return problems
	}
	missing := map[string]bool{}
	for _, file := range cbindingplan.MissingFiles(program, bindings.Plan) {
		missing[file.Path] = true
	}
	for index, source := range bindings.Programs {
		if missing[bindings.Plan.Files[index].Path] {
			program.Statements = append(program.Statements, source.Statements...)
		}
	}
	analyzer.SetCBindingSurface(bindings.Surface)
	return nil
}

// normalizeSelector gives os and arch selectors their registry spelling; other
// selectors compare exactly.
// Rules: rules/foundations/attributes.md — § 20(3).
func normalizeSelector(selector, value string) string {
	switch selector {
	case "os":
		return platformtarget.NormalizeOS(value)
	case "arch":
		return platformtarget.NormalizeArch(value)
	}
	return value
}

// impossibleTarget finds a selector that no registered platform can satisfy.
// The compiler has no device or board definitions yet, so those selectors are
// never judged.
// Rules: rules/foundations/attributes.md — § 20(4); rules/platform/platform_model.md — §§ 6.2, 16.
func impossibleTarget(selectors []ast.TargetSelector) (ast.TargetSelector, error) {
	operatingSystems, architectures := project.PlatformNames()
	arch := ""
	for _, selector := range selectors {
		if selector.Name == "arch" {
			arch = platformtarget.NormalizeArch(selector.Value)
		}
	}
	for _, selector := range selectors {
		value := normalizeSelector(selector.Name, selector.Value)
		switch selector.Name {
		case "os":
			if !operatingSystems[value] {
				return selector, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "%q is not an operating system the compiler knows", selector.Value)
			}
		case "arch":
			if !architectures[value] {
				return selector, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "%q is not an architecture the compiler knows", selector.Value)
			}
		case "cpu":
			owners := platformtarget.CPUArchitectures(value)
			if len(owners) == 0 {
				return selector, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "%q is not a CPU the compiler knows", selector.Value)
			}
			// `arm32` names a family whose cores are registered one by one.
			if definition := (platformtarget.Definition{Arch: arch}); len(definition.CPUs()) != 0 && !slices.Contains(owners, arch) {
				return selector, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "CPU %q belongs to %s, not to arch %q", selector.Value, strings.Join(owners, ", "), arch)
			}
		}
	}
	return ast.TargetSelector{}, nil
}

// inCategory names the part of the plan that every error is about.
// Rules: rules/tooling/diagnostics.md — § 18.
func inCategory(category string, errs []error) []Problem {
	var problems []Problem
	for _, err := range errs {
		problems = append(problems, problemOf(category, err))
	}
	return problems
}

// problemOf is one error with the cause that its producer gave it.
// Rules: rules/platform/platform_model.md — § 24.
func problemOf(category string, err error) Problem {
	return Problem{Category: category, Message: err.Error(), Cause: diagnostics.PlatformCauseOf(err)}
}
